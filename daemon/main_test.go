package main

import (
	"testing"
	"time"

	"deskpilot/daemon/internal/db"
	"deskpilot/daemon/internal/power"
	"deskpilot/daemon/internal/watcher"
)

func TestDaemonCheckThresholds_WithMocks(t *testing.T) {
	cfg := DefaultConfig(".")
	cfg.Screenshots.Directory = "C:\\fake\\screenshots"
	cfg.Daemon.ScreenshotThreshold = 2
	cfg.Downloads.Directory = "C:\\fake\\downloads"
	cfg.Daemon.DownloadsCadenceDays = 3
	cfg.Daemon.AutoSortOnCadence = false
	cfg.Memory.Enabled = true
	cfg.Memory.PeriodicCleanupEnabled = true
	cfg.Power.Enabled = true

	var alerts []string
	var recordedKeys []string
	var purged bool
	var powerSynced bool

	d := NewDaemon(".", cfg, &db.Store{})
	d.countScreenshots = func(dir string) ([]string, error) {
		return []string{"a.png", "b.png"}, nil
	}
	d.shouldTriggerShot = func(s watcher.TimestampStore, cooldownSeconds int) (bool, error) {
		return true, nil
	}
	d.shouldTriggerDLs = func(s watcher.TimestampStore, cadenceDays int) (bool, error) {
		return true, nil
	}
	d.countDownloads = func(dir string, minAge time.Duration) (int, error) {
		return 0, nil // clean folder: should advance timestamp without alerting
	}
	d.detectActiveGame = func(gameProcesses []string) string {
		return "" // no game active
	}
	d.shouldTriggerMemClean = func(s watcher.TimestampStore, intervalMin int, highLoadPct int) (bool, error) {
		return true, nil
	}
	d.purgeStandbyList = func(includeWorkingSets bool) error {
		purged = true
		return nil
	}
	d.recordTimestamp = func(key string) error {
		recordedKeys = append(recordedKeys, key)
		return nil
	}
	d.notify = func(title, body, actionCommand string) {
		alerts = append(alerts, title)
	}
	d.syncPower = func(c power.Config, s *db.Store, opts power.SyncOptions) power.SyncResult {
		powerSynced = true
		return power.SyncResult{}
	}

	d.checkThresholds()

	if len(alerts) != 1 || alerts[0] != "Screenshot Triage Alert" {
		t.Fatalf("expected 1 screenshot alert, got %v", alerts)
	}
	if !purged {
		t.Fatalf("expected standby list purge to be called")
	}
	if !powerSynced {
		t.Fatalf("expected power sync to be called")
	}
	if len(recordedKeys) != 3 {
		t.Fatalf("expected 3 recorded timestamp keys, got %v", recordedKeys)
	}
}

func TestDaemonCheckThresholds_SkipsMemoryCleanupWhileGaming(t *testing.T) {
	cfg := DefaultConfig(".")
	cfg.Screenshots.Directory = ""
	cfg.Memory.Enabled = true
	cfg.Memory.PeriodicCleanupEnabled = true
	cfg.Power.Enabled = false

	var purged bool
	d := NewDaemon(".", cfg, &db.Store{})
	d.shouldTriggerDLs = func(s watcher.TimestampStore, cadenceDays int) (bool, error) {
		return false, nil
	}
	d.detectActiveGame = func(gameProcesses []string) string {
		return "eldenring.exe"
	}
	d.purgeStandbyList = func(includeWorkingSets bool) error {
		purged = true
		return nil
	}

	d.checkThresholds()

	if purged {
		t.Fatalf("expected memory cleanup to be skipped while gaming")
	}
}
