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

type Daemon struct {
	projectRoot string
	cfg         *Config
	store       *db.Store

	countScreenshots      func(dir string) ([]string, error)
	shouldTriggerShot     func(s watcher.TimestampStore, cooldownSeconds int) (bool, error)
	shouldTriggerDLs      func(s watcher.TimestampStore, cadenceDays int) (bool, error)
	countDownloads        func(dir string, minAge time.Duration) (int, error)
	autoSortDownloads     func(dir string, minAge time.Duration) (int, error)
	detectActiveGame      func(gameProcesses []string) string
	shouldTriggerMemClean func(s watcher.TimestampStore, intervalMin int, highLoadPct int) (bool, error)
	purgeStandbyList      func(includeWorkingSets bool) error
	recordTimestamp       func(key string) error
	notify                func(title, body, actionCommand string)
	syncPower             func(cfg power.Config, s *db.Store, opts power.SyncOptions) power.SyncResult
}

func NewDaemon(projectRoot string, cfg *Config, store *db.Store) *Daemon {
	d := &Daemon{
		projectRoot:           projectRoot,
		cfg:                   cfg,
		store:                 store,
		countScreenshots:      watcher.CountEligibleScreenshots,
		shouldTriggerShot:     watcher.ShouldTriggerScreenshotAlert,
		shouldTriggerDLs:      watcher.ShouldTriggerDownloads,
		countDownloads:        watcher.CountEligibleDownloads,
		autoSortDownloads:     watcher.AutoSortDownloads,
		detectActiveGame:      power.DetectActiveGame,
		shouldTriggerMemClean: watcher.ShouldTriggerMemoryCleanup,
		purgeStandbyList:      watcher.PurgeStandbyList,
		syncPower:             power.Sync,
	}
	d.recordTimestamp = func(key string) error {
		if d.store == nil {
			return nil
		}
		return d.store.RecordTimestamp(key)
	}
	d.notify = d.dispatchAlert
	return d
}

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

	projectRoot := findProjectRoot()

	loadedCfg, err := LoadConfig(projectRoot)
	if err != nil {
		log.Printf("Warning: failed to load config.yaml: %v", err)
		loadedCfg = DefaultConfig(projectRoot)
	}

	var store *db.Store
	s, err := db.OpenStore(loadedCfg.Storage.DbPath)
	if err != nil {
		log.Printf("Warning: could not open storage store at %s: %v", loadedCfg.Storage.DbPath, err)
	} else {
		store = s
		defer store.Close()
	}

	d := NewDaemon(projectRoot, loadedCfg, store)

	if *syncPowerFlag {
		res := d.syncPower(toPowerConfig(d.cfg), d.store, power.SyncOptions{DryRun: *dryRunFlag})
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
		if d.cfg.Power.Enabled {
			d.syncPower(toPowerConfig(d.cfg), d.store, power.SyncOptions{})
		}
	})

	// Fast 10s ticker for responsive game launch/exit power & brightness sync
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if d.cfg.Power.Enabled {
				d.syncPower(toPowerConfig(d.cfg), d.store, power.SyncOptions{})
			}
		}
	}()

	// Start background watcher loop in goroutine
	go d.runWatcherLoop()

	// Launch native Win32 system tray
	callbacks := tray.TrayCallbacks{
		OnOpenDashboard: func() {
			tuiExe := filepath.Join(projectRoot, "deskpilot-tui.exe")
			var cmd *exec.Cmd
			if wtPath := runner.LocateWindowsTerminal(); wtPath != "" {
				cmd = exec.Command(wtPath, "-w", "0", "nt", "-d", projectRoot, tuiExe)
			} else {
				cmd = exec.Command("cmd", "/c", "start", "", tuiExe)
			}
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

func (d *Daemon) runWatcherLoop() {
	interval := time.Duration(d.cfg.Daemon.PollIntervalSeconds) * time.Second
	if interval < 5*time.Second {
		interval = 60 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// Initial check on boot
	d.checkThresholds()

	for range ticker.C {
		d.checkThresholds()
	}
}

func (d *Daemon) dispatchAlert(title, body, actionCommand string) {
	if d.cfg != nil && d.cfg.Daemon.NotificationStyle == "toast" {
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

func (d *Daemon) checkThresholds() {
	if d.cfg == nil {
		return
	}

	// 1. Screenshot threshold check
	if d.cfg.Screenshots.Directory != "" {
		shots, err := d.countScreenshots(d.cfg.Screenshots.Directory)
		if err != nil {
			log.Printf("watcher error on %s: %v", d.cfg.Screenshots.Directory, err)
		} else if len(shots) >= d.cfg.Daemon.ScreenshotThreshold {
			shouldAlert, errAlert := d.shouldTriggerShot(d.store, watcher.DefaultScreenshotAlertCooldownSeconds)
			if errAlert == nil && shouldAlert {
				title := "Screenshot Triage Alert"
				body := fmt.Sprintf("%d screenshots accumulated in buffer. Ready to classify and archive to Notion.", len(shots))
				d.notify(title, body, "deskpilot://open")
				_ = d.recordTimestamp(db.ScreenshotsLastAlertKey)
			}
		}
	}

	// 2. Downloads cadence check
	if d.store != nil {
		trig, err := d.shouldTriggerDLs(d.store, d.cfg.Daemon.DownloadsCadenceDays)
		if err == nil && trig {
			eligibleCount, errCount := d.countDownloads(d.cfg.Downloads.Directory, watcher.DownloadsMinFileAge)
			if errCount != nil {
				log.Printf("downloads watcher error on %s: %v", d.cfg.Downloads.Directory, errCount)
			} else if eligibleCount == 0 {
				// Downloads folder is clean; auto-advance timestamp without nagging
				_ = d.recordTimestamp(db.DownloadsLastTriggerKey)
			} else if d.cfg.Daemon.AutoSortOnCadence {
				moved, sortErr := d.autoSortDownloads(d.cfg.Downloads.Directory, watcher.DownloadsMinFileAge)
				if sortErr != nil {
					log.Printf("downloads auto-sort error on %s: %v", d.cfg.Downloads.Directory, sortErr)
				} else if moved > 0 {
					d.notify(
						"Downloads Auto-Sorted",
						fmt.Sprintf("Sorted %d files into category folders.", moved),
						"deskpilot://open",
					)
				}
				_ = d.recordTimestamp(db.DownloadsLastTriggerKey)
			} else {
				title := "Downloads Hygiene Alert"
				body := fmt.Sprintf("%d-day downloads hygiene cadence reached (%d items found). Ready to organize files.", d.cfg.Daemon.DownloadsCadenceDays, eligibleCount)
				d.notify(title, body, "deskpilot://open")
				// Advance cadence timestamp so it won't repeatedly alert until the next period
				_ = d.recordTimestamp(db.DownloadsLastTriggerKey)
			}
		}
	}

	// 3. Periodic memory optimization check (skip while gaming)
	if d.store != nil && d.cfg.Memory.Enabled && d.cfg.Memory.PeriodicCleanupEnabled {
		if activeGame := d.detectActiveGame(d.cfg.Memory.GameProcesses); activeGame != "" {
			log.Printf("[memory] skipping periodic cleanup while game active: %s", activeGame)
		} else {
			trig, err := d.shouldTriggerMemClean(
				d.store,
				d.cfg.Memory.PeriodicIntervalMinutes,
				d.cfg.Memory.HighMemoryLoadThresholdPercent,
			)
			if err == nil && trig {
				if err := d.purgeStandbyList(true); err != nil {
					log.Printf("[memory] periodic standby purge error: %v", err)
				} else {
					_ = d.recordTimestamp(db.MemoryCleanupLastTriggerKey)
				}
			}
		}
	}

	// 4. Dynamic power plan sync
	if d.cfg.Power.Enabled {
		d.syncPower(toPowerConfig(d.cfg), d.store, power.SyncOptions{})
	}
}
