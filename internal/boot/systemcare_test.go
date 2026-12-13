package boot

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSystemCare_GlobCutoffsExtsAndEmptyDirPruning(t *testing.T) {
	root := t.TempDir()
	localApp := filepath.Join(root, "LocalAppData")
	appData := filepath.Join(root, "AppData")
	userHome := filepath.Join(root, "Home")
	progX86 := filepath.Join(root, "ProgX86")

	old10d := time.Now().Add(-10 * 24 * time.Hour)
	old14d := time.Now().Add(-14 * 24 * time.Hour)
	old35d := time.Now().Add(-35 * 24 * time.Hour)
	recent := time.Now().Add(-2 * time.Hour)

	writeAged := func(path string, content string, ts time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(path, ts, ts)
	}

	// 1. Gradle cache (7d) -> 10d file removed
	gradleFile := filepath.Join(userHome, ".gradle", "caches", "old.jar")
	writeAged(gradleFile, "gradle", old10d)

	// 2. Discord cache (7d) -> 10d file removed, 2h file kept
	discordOld := filepath.Join(appData, "discord", "Cache", "f_0001")
	discordNew := filepath.Join(appData, "discord", "Cache", "f_0002")
	writeAged(discordOld, "discold", old10d)
	writeAged(discordNew, "discnew", recent)

	// 3. Chrome multi-profile glob (7d) -> Profile 1 cache removed
	chromeProf := filepath.Join(localApp, "Google", "Chrome", "User Data", "Profile 1", "Cache", "data_0")
	writeAged(chromeProf, "chrome", old10d)

	// 4. VS Code dated log folder (7d) -> file removed AND dated subdir pruned
	vscodeLogDir := filepath.Join(appData, "Code", "logs", "20261101T000000")
	vscodeLog := filepath.Join(vscodeLogDir, "renderer.log")
	writeAged(vscodeLog, "logdata", old10d)
	_ = os.Chtimes(vscodeLogDir, old10d, old10d)

	// 5. Gradle daemon ExtsOnly .log (7d) -> .log removed, .lock kept
	daemonLog := filepath.Join(userHome, ".gradle", "daemon", "8.5", "daemon.log")
	daemonLock := filepath.Join(userHome, ".gradle", "daemon", "8.5", "registry.bin.lock")
	writeAged(daemonLog, "dlog", old10d)
	writeAged(daemonLock, "lock", old10d)

	// 6. NVIDIA DXCache (30d) -> 14d file KEPT, 35d file REMOVED
	nv14d := filepath.Join(localApp, "NVIDIA", "DXCache", "active.bin")
	nv35d := filepath.Join(localApp, "NVIDIA", "DXCache", "stale.bin")
	writeAged(nv14d, "keep14", old14d)
	writeAged(nv35d, "drop35", old35d)

	targets := defaultSystemCareTargets(localApp, appData, userHome, progX86)

	// Dry-run check
	dryRes := runSystemCareWithTargets(context.Background(), targets, true)
	if dryRes.FilesCleaned != 6 {
		t.Fatalf("dry-run: got %d files, want 6", dryRes.FilesCleaned)
	}
	if _, err := os.Stat(gradleFile); err != nil {
		t.Fatalf("dry-run should not delete %s", gradleFile)
	}

	// Live run
	res := runSystemCareWithTargets(context.Background(), targets, false)
	if res.FilesCleaned != 6 {
		t.Fatalf("live: got %d files, want 6", res.FilesCleaned)
	}

	for _, gone := range []string{gradleFile, discordOld, chromeProf, vscodeLog, vscodeLogDir, daemonLog, nv35d} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", gone)
		}
	}
	for _, kept := range []string{discordNew, daemonLock, nv14d} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected %s to be preserved: %v", kept, err)
		}
	}

	if res.Categories["Dev Caches"] == 0 || res.Categories["Browser Caches"] == 0 ||
		res.Categories["App & Chat Caches"] == 0 || res.Categories["Gaming & Shaders"] == 0 ||
		res.Categories["App & Crash Logs"] == 0 {
		t.Errorf("expected all populated categories to be recorded, got: %+v", res.Categories)
	}
}

func TestMonthlySystemCareCadenceAndNotification(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "storage.db")
	notifyCount := 0
	var lastTitle, lastBody string

	fakeCleanWithFiles := func(ctx context.Context, dryRun bool) SystemCareResult {
		return SystemCareResult{FilesCleaned: 4, BytesFreed: 2048, DryRun: dryRun}
	}
	fakeCleanEmpty := func(ctx context.Context, dryRun bool) SystemCareResult {
		return SystemCareResult{FilesCleaned: 0, BytesFreed: 0, DryRun: dryRun}
	}
	fakeNotify := func(title, body string) error {
		notifyCount++
		lastTitle = title
		lastBody = body
		return nil
	}

	// 1. First run (no timestamp yet) -> should run AND notify
	res, ran, err := runMonthlySystemCareIfDue(context.Background(), dbPath, 30, false, fakeCleanWithFiles, fakeNotify)
	if err != nil || !ran || res.FilesCleaned != 4 {
		t.Fatalf("first run: ran=%v res=%+v err=%v", ran, res, err)
	}
	if notifyCount != 1 || lastTitle == "" || lastBody == "" {
		t.Fatalf("expected 1 toast notification, got count=%d title=%q body=%q", notifyCount, lastTitle, lastBody)
	}

	// 2. Immediate second run -> should NOT run (cadence not elapsed)
	_, ran, err = runMonthlySystemCareIfDue(context.Background(), dbPath, 30, false, fakeCleanWithFiles, fakeNotify)
	if err != nil || ran {
		t.Fatalf("expected second run to be skipped by cadence, got ran=%v err=%v", ran, err)
	}
	if notifyCount != 1 {
		t.Fatalf("expected no extra notification, got count=%d", notifyCount)
	}

	// 3. Fresh DB with 0 files cleaned -> should run & advance timestamp, but NOT notify
	dbPathEmpty := filepath.Join(t.TempDir(), "storage_empty.db")
	_, ran, err = runMonthlySystemCareIfDue(context.Background(), dbPathEmpty, 30, false, fakeCleanEmpty, fakeNotify)
	if err != nil || !ran {
		t.Fatalf("expected empty run to execute, got ran=%v err=%v", ran, err)
	}
	if notifyCount != 1 {
		t.Fatalf("expected no notification when 0 files cleaned, got count=%d", notifyCount)
	}
}
