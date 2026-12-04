package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"deskpilot/daemon/internal/db"
	"deskpilot/daemon/internal/notify"
	"deskpilot/daemon/internal/power"
	"deskpilot/daemon/internal/runner"
	"deskpilot/daemon/internal/tray"
	"deskpilot/daemon/internal/watcher"
)

var (
	projectRoot string
	cfg         *Config
	store       *db.Store
)

func findProjectRoot() string {
	cwd, err := os.Getwd()
	if err == nil {
		if _, err := os.Stat(filepath.Join(cwd, "config.yaml")); err == nil {
			return cwd
		}
	}

	exePath, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exePath)
		if _, err := os.Stat(filepath.Join(exeDir, "config.yaml")); err == nil {
			return exeDir
		}
		parent := filepath.Dir(exeDir)
		if _, err := os.Stat(filepath.Join(parent, "config.yaml")); err == nil {
			return parent
		}
	}
	return "."
}

func toPowerConfig(c *Config) power.Config {
	if c == nil {
		return power.Config{}
	}
	return power.Config{
		Enabled:             c.Power.Enabled,
		NormalPlan:          c.Power.NormalPlan,
		GamingPlan:          c.Power.GamingPlan,
		BrightnessEnabled:   c.Power.BrightnessEnabled,
		BrightnessACDefault: c.Power.BrightnessACDefault,
		BrightnessDCDefault: c.Power.BrightnessDCDefault,
		BrightnessGamingAC:  c.Power.BrightnessGamingAC,
		BrightnessGamingDC:  c.Power.BrightnessGamingDC,
		GameProcesses:       c.Memory.GameProcesses,
	}
}

func main() {
	syncPowerFlag := flag.Bool("sync-power", false, "Run one-shot power plan and brightness sync and exit")
	clearRAMFlag := flag.Bool("clear-ram", false, "Purge the Windows Standby List and exit")
	dryRunFlag := flag.Bool("dry-run", false, "Do not mutate power plan, brightness, or SQLite state")
	jsonFlag := flag.Bool("json", false, "Output --sync-power result as JSON")
	flag.Parse()

	if *clearRAMFlag {
		if err := watcher.ClearRAM(); err != nil {
			os.Exit(1)
		}
		return
	}

	projectRoot = findProjectRoot()

	loadedCfg, err := LoadConfig(projectRoot)
	if err != nil {
		log.Printf("Warning: failed to load config.yaml: %v", err)
		loadedCfg = DefaultConfig(projectRoot)
	}
	cfg = loadedCfg

	s, err := db.OpenStore(cfg.Storage.DbPath)
	if err != nil {
		log.Printf("Warning: could not open storage store at %s: %v", cfg.Storage.DbPath, err)
	} else {
		store = s
		defer store.Close()
	}

	if *syncPowerFlag {
		res := power.Sync(toPowerConfig(cfg), store, power.SyncOptions{DryRun: *dryRunFlag})
		if *jsonFlag {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(res)
		} else {
			fmt.Printf("mode=%s source=%s game=%q plan=%q brightness=%d\n",
				res.TargetMode, res.PowerSource, res.ActiveGame, res.TargetPlan, res.TargetBrightness)
		}
		return
	}

	// Start instant AC/DC power-change listener
	startPowerEventListener(context.Background(), func() {
		if cfg.Power.Enabled {
			power.Sync(toPowerConfig(cfg), store, power.SyncOptions{})
		}
	})

	// Fast 10s ticker for responsive game launch/exit power & brightness sync
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if cfg.Power.Enabled {
				power.Sync(toPowerConfig(cfg), store, power.SyncOptions{})
			}
		}
	}()

	// Start background watcher loop in goroutine
	go runWatcherLoop()

	// Launch native Win32 system tray
	callbacks := tray.TrayCallbacks{
		OnOpenDashboard: func() {
			tuiExe := filepath.Join(projectRoot, "deskpilot-tui.exe")
			cmd := exec.Command("cmd", "/c", "start", "", tuiExe)
			cmd.Dir = projectRoot
			_ = cmd.Start()
		},
		OnClearRAM: func() {
			go func() {
				alreadyAdmin, err := runner.EnsureElevatedForSelf("--clear-ram", true, projectRoot, "--clear-ram")
				if err != nil {
					_ = notify.ShowBentoNotification("Memory Optimization Failed", err.Error(), "")
					return
				}
				if !alreadyAdmin {
					// Elevated child was launched to run --clear-ram.
					_ = notify.ShowBentoNotification("Memory Optimization", "Standby list purged and process working sets trimmed.", "")
					return
				}
				if err := watcher.ClearRAM(); err != nil {
					_ = notify.ShowBentoNotification("Memory Optimization Failed", err.Error(), "")
					return
				}
				_ = notify.ShowBentoNotification("Memory Optimization", "Standby list purged and process working sets trimmed.", "")
			}()
		},
		OnTriageShots: func() {
			_ = runner.RunDeskPilotInteractive(projectRoot, "--tui")
		},
		OnExit: func() {
			os.Exit(0)
		},
	}

	if err := tray.RunTray("DeskPilot Daemon", callbacks); err != nil {
		log.Printf("Tray failed: %v", err)
		// Fallback: stay alive in background loop if tray fails
		select {}
	}
}

func runWatcherLoop() {
	interval := time.Duration(cfg.Daemon.PollIntervalSeconds) * time.Second
	if interval < 5*time.Second {
		interval = 60 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Initial check on boot
	checkThresholds()

	for range ticker.C {
		checkThresholds()
	}
}

func dispatchAlert(title, body, actionCommand string) {
	if cfg != nil && cfg.Daemon.NotificationStyle == "toast" {
		if err := notify.SendWindowsToast(title, body, actionCommand); err != nil {
			log.Printf("SendWindowsToast error: %v", err)
		}
	} else {
		if err := notify.ShowBentoNotification(title, body, actionCommand); err != nil {
			log.Printf("ShowBentoNotification error: %v", err)
			_ = notify.SendWindowsToast(title, body, actionCommand)
		}
	}
}

func checkThresholds() {
	if cfg == nil {
		return
	}

	// 1. Screenshot threshold check
	if cfg.Screenshots.Directory != "" {
		shots, err := watcher.CountEligibleScreenshots(cfg.Screenshots.Directory)
		if err != nil {
			log.Printf("watcher error on %s: %v", cfg.Screenshots.Directory, err)
		} else if len(shots) >= cfg.Daemon.ScreenshotThreshold {
			shouldAlert, errAlert := watcher.ShouldTriggerScreenshotAlert(store, watcher.DefaultScreenshotAlertCooldownSeconds)
			if errAlert == nil && shouldAlert {
				title := "Screenshot Triage Alert"
				body := fmt.Sprintf("%d screenshots accumulated in buffer. Ready to classify and archive to Notion.", len(shots))
				dispatchAlert(title, body, "deskpilot://open")
				if store != nil {
					_ = store.RecordTimestamp(db.ScreenshotsLastAlertKey)
				}
			}
		}
	}

	// 2. Downloads cadence check
	if store != nil {
		trig, err := watcher.ShouldTriggerDownloads(store, cfg.Daemon.DownloadsCadenceDays)
		if err == nil && trig {
			eligibleCount, errCount := watcher.CountEligibleDownloads(cfg.Downloads.Directory, watcher.DownloadsMinFileAge)
			if errCount != nil {
				log.Printf("downloads watcher error on %s: %v", cfg.Downloads.Directory, errCount)
			} else if eligibleCount == 0 {
				// Downloads folder is clean; auto-advance timestamp without nagging
				_ = store.RecordTimestamp(db.DownloadsLastTriggerKey)
			} else if cfg.Daemon.AutoSortOnCadence {
				moved, sortErr := watcher.AutoSortDownloads(cfg.Downloads.Directory, watcher.DownloadsMinFileAge)
				if sortErr != nil {
					log.Printf("downloads auto-sort error on %s: %v", cfg.Downloads.Directory, sortErr)
				} else if moved > 0 {
					dispatchAlert(
						"Downloads Auto-Sorted",
						fmt.Sprintf("Sorted %d files into category folders.", moved),
						"deskpilot://open",
					)
				}
				_ = store.RecordTimestamp(db.DownloadsLastTriggerKey)
			} else {
				title := "Downloads Hygiene Alert"
				body := fmt.Sprintf("%d-day downloads hygiene cadence reached (%d items found). Ready to organize files.", cfg.Daemon.DownloadsCadenceDays, eligibleCount)
				dispatchAlert(title, body, "deskpilot://open")
				// Advance cadence timestamp so it won't repeatedly alert until the next period
				_ = store.RecordTimestamp(db.DownloadsLastTriggerKey)
			}
		}
	}

	// 3. Periodic memory optimization check (skip while gaming)
	if store != nil && cfg.Memory.Enabled && cfg.Memory.PeriodicCleanupEnabled {
		if activeGame := power.DetectActiveGame(cfg.Memory.GameProcesses); activeGame != "" {
			log.Printf("[memory] skipping periodic cleanup while game active: %s", activeGame)
		} else {
			trig, err := watcher.ShouldTriggerMemoryCleanup(
				store,
				cfg.Memory.PeriodicIntervalMinutes,
				cfg.Memory.HighMemoryLoadThresholdPercent,
			)
			if err == nil && trig {
				if err := watcher.PurgeStandbyList(true); err != nil {
					log.Printf("[memory] periodic standby purge error: %v", err)
				} else {
					_ = store.RecordTimestamp(db.MemoryCleanupLastTriggerKey)
				}
			}
		}
	}

	// 4. Dynamic power plan sync
	if cfg.Power.Enabled {
		power.Sync(toPowerConfig(cfg), store, power.SyncOptions{})
	}
}
