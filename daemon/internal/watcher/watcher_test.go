package watcher

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"deskpilot/daemon/internal/db"
)

func TestCountEligibleScreenshots(t *testing.T) {
	tmpDir := t.TempDir()

	// Create dummy files
	os.WriteFile(filepath.Join(tmpDir, "shot1.png"), []byte("png"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "shot2.JPG"), []byte("jpg"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "shot3.webp"), []byte("webp"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "shot4.bmp"), []byte("bmp"), 0644)
	os.WriteFile(filepath.Join(tmpDir, ".hidden.png"), []byte("hidden"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "~temp.png"), []byte("temp"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "doc.pdf"), []byte("pdf"), 0644)
	os.Mkdir(filepath.Join(tmpDir, "subfolder"), 0755)

	files, err := CountEligibleScreenshots(tmpDir)
	if err != nil {
		t.Fatalf("CountEligibleScreenshots returned error: %v", err)
	}

	if len(files) != 4 {
		t.Fatalf("Expected 4 screenshots, got %d (%v)", len(files), files)
	}
}

func TestShouldTriggerScreenshotAlert(t *testing.T) {
	store, err := db.OpenStore(filepath.Join(t.TempDir(), "shots.db"))
	if err != nil {
		t.Fatalf("OpenStore error: %v", err)
	}
	defer store.Close()

	// Fresh store: should trigger
	trig, err := ShouldTriggerScreenshotAlert(store, 3600)
	if err != nil || !trig {
		t.Fatalf("Expected true for fresh store, got trig=%v err=%v", trig, err)
	}

	// Immediately after recording: should not trigger
	_ = store.RecordTimestamp(db.ScreenshotsLastAlertKey)
	trig, err = ShouldTriggerScreenshotAlert(store, 3600)
	if err != nil || trig {
		t.Fatalf("Expected false within cooldown, got trig=%v err=%v", trig, err)
	}

	// After cooldown elapses: should trigger
	oldTs := float64(time.Now().Add(-2 * time.Hour).Unix())
	_ = store.PutItem(db.DaemonNamespace, db.ScreenshotsLastAlertKey, map[string]any{"timestamp": oldTs})
	trig, err = ShouldTriggerScreenshotAlert(store, 3600)
	if err != nil || !trig {
		t.Fatalf("Expected true after cooldown, got trig=%v err=%v", trig, err)
	}
}

func TestShouldTriggerMemoryCleanup_HighLoadCooldown(t *testing.T) {
	store, err := db.OpenStore(filepath.Join(t.TempDir(), "mem.db"))
	if err != nil {
		t.Fatalf("OpenStore error: %v", err)
	}
	defer store.Close()

	origFn := getMemoryLoadPercentFunc
	defer func() { getMemoryLoadPercentFunc = origFn }()
	getMemoryLoadPercentFunc = func() int { return 90 }

	// Fresh store: should trigger
	trig, err := ShouldTriggerMemoryCleanup(store, 30, 75)
	if err != nil || !trig {
		t.Fatalf("Expected true on fresh store, got trig=%v err=%v", trig, err)
	}

	// Immediately after recording: suppressed by high-memory cooldown
	_ = store.RecordTimestamp(db.MemoryCleanupLastTriggerKey)
	trig, err = ShouldTriggerMemoryCleanup(store, 30, 75)
	if err != nil || trig {
		t.Fatalf("Expected false within high-memory cooldown, got trig=%v err=%v", trig, err)
	}

	// After 6 minutes (> 5-minute high-memory cooldown): should trigger
	sixMinAgo := float64(time.Now().Add(-6 * time.Minute).Unix())
	_ = store.PutItem(db.DaemonNamespace, db.MemoryCleanupLastTriggerKey, map[string]any{"timestamp": sixMinAgo})
	trig, err = ShouldTriggerMemoryCleanup(store, 30, 75)
	if err != nil || !trig {
		t.Fatalf("Expected true after high-memory cooldown elapsed, got trig=%v err=%v", trig, err)
	}
}

func TestShouldTriggerDownloads(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	store, err := db.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore error: %v", err)
	}
	defer store.Close()

	// Fresh store: should trigger
	trig, err := ShouldTriggerDownloads(store, 5)
	if err != nil || !trig {
		t.Fatalf("Expected true for empty store, got trig=%v err=%v", trig, err)
	}

	// Record timestamp now: should not trigger
	store.RecordTimestamp(db.DownloadsLastTriggerKey)
	trig, err = ShouldTriggerDownloads(store, 5)
	if err != nil || trig {
		t.Fatalf("Expected false immediately after recording, got trig=%v err=%v", trig, err)
	}

	// Manually inject 6-day old timestamp
	oldTs := float64(time.Now().Add(-6 * 24 * time.Hour).Unix())
	store.PutItem(db.DaemonNamespace, db.DownloadsLastTriggerKey, map[string]any{"timestamp": oldTs})
	trig, err = ShouldTriggerDownloads(store, 5)
	if err != nil || !trig {
		t.Fatalf("Expected true after 6 days, got trig=%v err=%v", trig, err)
	}
}

func TestCountEligibleDownloads(t *testing.T) {
	tmpDir := t.TempDir()

	count, err := CountEligibleDownloads(tmpDir, DownloadsMinFileAge)
	if err != nil || count != 0 {
		t.Fatalf("Expected 0 files in empty directory, got %d, err: %v", count, err)
	}

	os.WriteFile(filepath.Join(tmpDir, "file1.zip"), []byte("zip"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "installer.exe"), []byte("exe"), 0644)
	os.WriteFile(filepath.Join(tmpDir, ".hidden"), []byte("hidden"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "movie.mp4.crdownload"), []byte("partial"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "fresh.pdf"), []byte("fresh"), 0644)
	os.WriteFile(filepath.Join(tmpDir, "desktop.ini"), []byte("shell"), 0644)
	os.Mkdir(filepath.Join(tmpDir, "Archives"), 0755)

	old := time.Now().Add(-1 * time.Hour)
	for _, name := range []string{"file1.zip", "installer.exe", ".hidden", "movie.mp4.crdownload", "desktop.ini"} {
		os.Chtimes(filepath.Join(tmpDir, name), old, old)
	}

	// fresh.pdf (just written) and the partial download must be skipped
	count, err = CountEligibleDownloads(tmpDir, DownloadsMinFileAge)
	if err != nil || count != 2 {
		t.Fatalf("Expected 2 eligible files, got %d, err: %v", count, err)
	}

	// With no minimum age, the fresh file counts too (partial still skipped)
	count, err = CountEligibleDownloads(tmpDir, 0)
	if err != nil || count != 3 {
		t.Fatalf("Expected 3 eligible files with minAge=0, got %d, err: %v", count, err)
	}
}

func TestAutoSortDownloads(t *testing.T) {
	tmpDir := t.TempDir()
	old := time.Now().Add(-1 * time.Hour)
	for _, name := range []string{"pic.png", "archive.zip", "movie.mp4.crdownload"} {
		p := filepath.Join(tmpDir, name)
		os.WriteFile(p, []byte("x"), 0644)
		os.Chtimes(p, old, old)
	}
	os.WriteFile(filepath.Join(tmpDir, "fresh.pdf"), []byte("fresh"), 0644)

	moved, err := AutoSortDownloads(tmpDir, DownloadsMinFileAge)
	if err != nil {
		t.Fatalf("AutoSortDownloads error: %v", err)
	}
	if moved != 2 {
		t.Fatalf("Expected 2 moved files, got %d", moved)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "Images", "pic.png")); err != nil {
		t.Fatalf("Expected pic.png in Images: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "Archives", "archive.zip")); err != nil {
		t.Fatalf("Expected archive.zip in Archives: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "fresh.pdf")); err != nil {
		t.Fatalf("Expected fresh.pdf to remain in place: %v", err)
	}
}

func TestCategoryFolderFor(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"setup.exe", "Installers"},
		{"app.msi", "Installers"},
		{"bundle.tar.gz", "Archives"},
		{"backup.tar.bz2", "Archives"},
		{"src.tar.xz", "Archives"},
		{"archive.7z", "Archives"},
		{"report.pdf", "Documents"},
		{"notes.md", "Documents"},
		{"photo.JPG", "Images"},
		{"clip.mp4", "Videos"},
		{"track.flac", "Audio"},
		{"main.go", "Code"},
		{"script.ps1", "Code"},
		{"unknown.xyz", "Other"},
	}
	for _, tc := range cases {
		if got := categoryFolderFor(tc.name); got != tc.want {
			t.Errorf("categoryFolderFor(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestAutoSortDownloads_CollisionsAndSystemExts(t *testing.T) {
	tmpDir := t.TempDir()
	old := time.Now().Add(-1 * time.Hour)

	// Pre-populate destination with report.pdf to test collision suffixing
	docsDir := filepath.Join(tmpDir, "Documents")
	if err := os.MkdirAll(docsDir, 0755); err != nil {
		t.Fatalf("MkdirAll error: %v", err)
	}
	os.WriteFile(filepath.Join(docsDir, "report.pdf"), []byte("existing"), 0644)

	for _, name := range []string{"report.pdf", "driver.sys", "lib.dll", "dev.drv", "archive.tar.gz"} {
		p := filepath.Join(tmpDir, name)
		os.WriteFile(p, []byte("x"), 0644)
		os.Chtimes(p, old, old)
	}

	moved, err := AutoSortDownloads(tmpDir, DownloadsMinFileAge)
	if err != nil {
		t.Fatalf("AutoSortDownloads error: %v", err)
	}
	if moved != 2 {
		t.Fatalf("Expected 2 moved files (report.pdf + archive.tar.gz), got %d", moved)
	}
	if _, err := os.Stat(filepath.Join(docsDir, "report_1.pdf")); err != nil {
		t.Fatalf("Expected collision-safe report_1.pdf in Documents: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "Archives", "archive.tar.gz")); err != nil {
		t.Fatalf("Expected archive.tar.gz in Archives: %v", err)
	}
	for _, skipped := range []string{"driver.sys", "lib.dll", "dev.drv"} {
		if _, err := os.Stat(filepath.Join(tmpDir, skipped)); err != nil {
			t.Fatalf("Expected %s to remain in place: %v", skipped, err)
		}
	}
}
