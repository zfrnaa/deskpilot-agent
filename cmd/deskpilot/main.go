package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deskpilot/internal/boot"
	"deskpilot/internal/config"
	"deskpilot/internal/telemetry"
	"deskpilot/internal/tui"
	"deskpilot/internal/voice"
)

func main() {
	configPath := flag.String("config", "", "Path to config.yaml")
	dryRun := flag.Bool("dry-run", false, "Scan without deleting/moving files")
	headless := flag.Bool("headless", false, "Run boot tasks and print summary without starting TUI")
	flag.Parse()

	// Ensure relative paths (config.yaml, .env, credentials.json, token.json) resolve
	// even when launched from a protocol handler (deskpilot://open) in System32.
	if _, err := os.Stat("config.yaml"); err != nil {
		if exe, err := os.Executable(); err == nil {
			_ = os.Chdir(filepath.Dir(exe))
		}
	}

	// Load .env (NOTION_TOKEN, GEMINI_API_KEY, LANGSMITH_API_KEY, etc.) before telemetry & config.
	config.LoadDotEnv()

	ctx := context.Background()
	shutdownTelemetry, langsmithActive, _ := telemetry.InitLangSmith(ctx)
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = shutdownTelemetry(shutCtx)
	}()

	cfg, loadedPath, err := config.Load(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to parse %s: %v (using defaults)\n", loadedPath, err)
	}

	if *headless {
		runHeadless(cfg, loadedPath, *dryRun, langsmithActive)
		return
	}

	p := tea.NewProgram(tui.NewModel(cfg, loadedPath, *dryRun, langsmithActive), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "DeskPilot TUI error: %v\n", err)
		os.Exit(1)
	}
}

func runHeadless(cfg *config.Config, loadedPath string, dryRun, langsmithActive bool) {
	fmt.Printf("DeskPilot (Headless) | DryRun: %v | LangSmith OTel: %v\n", dryRun, langsmithActive)
	var (
		wg        sync.WaitGroup
		tempRes   boot.TempCleanResult
		careRes   boot.SystemCareResult
		careRan   bool
		wingetRes boot.WingetResult
		newsRes   boot.NewsResult
		calRes    boot.CalendarResult
	)

	wg.Add(4)
	if cfg.Storage.Enabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			careRes, careRan, _ = boot.RunMonthlySystemCareIfDue(
				context.Background(),
				cfg.Storage.DbPath,
				boot.MonthlySystemCareCadenceDays,
				dryRun,
			)
		}()
	}
	go func() {
		defer wg.Done()
		tempRes = boot.RunTempCleaner(cfg.TempCleaner, dryRun)
	}()
	go func() {
		defer wg.Done()
		wingetRes = boot.RunWingetCheck(cfg.Winget)
	}()
	go func() {
		defer wg.Done()
		newsRes = boot.RunNewsDigest(cfg.News)
	}()
	go func() {
		defer wg.Done()
		calRes = boot.RunCalendarAgenda(cfg.Calendar)
	}()
	wg.Wait()

	fmt.Printf("[TEMP]   %d files (%s) in %dms\n", tempRes.FilesRemoved, boot.FormatBytes(tempRes.BytesFreed), tempRes.Duration.Milliseconds())
	if careRan {
		fmt.Printf("[CARE]   %d files (%s) in %dms\n", careRes.FilesCleaned, boot.FormatBytes(careRes.BytesFreed), careRes.Duration.Milliseconds())
	}
	if wingetRes.Err != nil {
		fmt.Printf("[WINGET] error: %v\n", wingetRes.Err)
	} else {
		fmt.Printf("[WINGET] %d upgrades available in %dms\n", len(wingetRes.Updates), wingetRes.Duration.Milliseconds())
	}
	fmt.Printf("[NEWS]   %d headlines fetched in %dms\n", len(newsRes.Items), newsRes.Duration.Milliseconds())

	if !dryRun {
		calLine := "Calendar: No events today"
		if len(calRes.Events) > 0 {
			calLine = fmt.Sprintf("Next: %s", calRes.Events[0].Summary)
		}
		toastBody := fmt.Sprintf("Temp: %d files (%s)\nWinget: %d updates\n%s",
			tempRes.FilesRemoved, boot.FormatBytes(tempRes.BytesFreed), len(wingetRes.Updates), calLine)
		if err := boot.SendBootToast("DeskPilot Daily Briefing", toastBody); err != nil {
			fmt.Fprintf(os.Stderr, "[TOAST] error: %v\n", err)
		}
		if cfg.Voice.Enabled {
			summary := fmt.Sprintf("DeskPilot daily briefing. Temp cleanup removed %d files. %d winget updates available.",
				tempRes.FilesRemoved, len(wingetRes.Updates))
			if len(calRes.Events) > 0 {
				summary += fmt.Sprintf(" %d calendar events today, starting with %s.", len(calRes.Events), calRes.Events[0].Summary)
			} else if cfg.Calendar.Enabled {
				summary += " No calendar events today."
			}
			if len(newsRes.Items) > 0 {
				summary += " News briefing:"
				for _, item := range newsRes.Items {
					summary += fmt.Sprintf(" %s: %s.", item.Topic, item.Title)
				}
			}
			if _, err := voice.Speak(cfg.Voice, summary); err != nil {
				fmt.Fprintf(os.Stderr, "[VOICE] error: %v\n", err)
			}
		}
	}
}
