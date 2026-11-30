package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"deskpilot/internal/boot"
	"deskpilot/internal/config"
	"deskpilot/internal/telemetry"
	"deskpilot/internal/tui"
)

func main() {
	configPath := flag.String("config", "", "Path to config.yaml")
	dryRun := flag.Bool("dry-run", false, "Scan without deleting/moving files")
	headless := flag.Bool("headless", false, "Run boot tasks and print summary without starting TUI")
	flag.Parse()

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
		wingetRes boot.WingetResult
		newsRes   boot.NewsResult
	)

	wg.Add(3)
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
	wg.Wait()

	fmt.Printf("[TEMP]   %d files (%s) in %dms\n", tempRes.FilesRemoved, boot.FormatBytes(tempRes.BytesFreed), tempRes.Duration.Milliseconds())
	if wingetRes.Err != nil {
		fmt.Printf("[WINGET] error: %v\n", wingetRes.Err)
	} else {
		fmt.Printf("[WINGET] %d upgrades available in %dms\n", len(wingetRes.Updates), wingetRes.Duration.Milliseconds())
	}
	fmt.Printf("[NEWS]   %d headlines fetched in %dms\n", len(newsRes.Items), newsRes.Duration.Milliseconds())

	if !dryRun {
		toastBody := fmt.Sprintf("Temp: %d files (%s) | Winget: %d updates | News: %d headlines",
			tempRes.FilesRemoved, boot.FormatBytes(tempRes.BytesFreed), len(wingetRes.Updates), len(newsRes.Items))
		if err := boot.SendBootToast("DeskPilot", toastBody); err != nil {
			fmt.Fprintf(os.Stderr, "[TOAST] error: %v\n", err)
		}
	}
}
