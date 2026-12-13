package boot

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"deskpilot/internal/config"
)

func TestRunTempCleaner_RecursiveAndEmptyDirPruning(t *testing.T) {
	tmpRoot := t.TempDir()
	oldTime := time.Now().Add(-48 * time.Hour)
	newTime := time.Now().Add(-1 * time.Hour)

	// 1. Old top-level file -> deleted
	oldTopFile := filepath.Join(tmpRoot, "old_top.tmp")
	if err := os.WriteFile(oldTopFile, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(oldTopFile, oldTime, oldTime)

	// 2. Recent top-level file -> kept
	newTopFile := filepath.Join(tmpRoot, "new_top.tmp")
	if err := os.WriteFile(newTopFile, []byte("abc"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(newTopFile, newTime, newTime)

	// 3. Old nested dir with only old file -> file deleted AND both nested dirs pruned
	oldNestedDir := filepath.Join(tmpRoot, "installer_old", "sub")
	if err := os.MkdirAll(oldNestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldNestedFile := filepath.Join(oldNestedDir, "payload.bin")
	if err := os.WriteFile(oldNestedFile, []byte("1234567890"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(oldNestedFile, oldTime, oldTime)
	_ = os.Chtimes(oldNestedDir, oldTime, oldTime)
	_ = os.Chtimes(filepath.Join(tmpRoot, "installer_old"), oldTime, oldTime)

	// 4. Old nested dir containing a recent file -> file kept AND dir kept
	mixedDir := filepath.Join(tmpRoot, "mixed_dir")
	if err := os.MkdirAll(mixedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldInMixed := filepath.Join(mixedDir, "stale.log")
	newInMixed := filepath.Join(mixedDir, "active.log")
	_ = os.WriteFile(oldInMixed, []byte("old"), 0o644)
	_ = os.WriteFile(newInMixed, []byte("new"), 0o644)
	_ = os.Chtimes(oldInMixed, oldTime, oldTime)
	_ = os.Chtimes(newInMixed, newTime, newTime)
	_ = os.Chtimes(mixedDir, oldTime, oldTime)

	// 5. Recent empty dir -> kept (not older than MaxAgeHours)
	recentEmptyDir := filepath.Join(tmpRoot, "fresh_empty")
	if err := os.MkdirAll(recentEmptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(recentEmptyDir, newTime, newTime)

	cfg := config.TempCleanerConfig{
		Enabled:     true,
		MaxAgeHours: 24,
		TempPath:    tmpRoot,
	}

	// Dry-run first
	dryRes := RunTempCleaner(cfg, true)
	if dryRes.FilesRemoved != 3 || dryRes.BytesFreed != 18 {
		t.Fatalf("dry-run mismatch: got files=%d bytes=%d, want files=3 bytes=18", dryRes.FilesRemoved, dryRes.BytesFreed)
	}
	if _, err := os.Stat(oldNestedFile); err != nil {
		t.Fatalf("dry-run should not delete %s", oldNestedFile)
	}

	// Live run
	res := RunTempCleaner(cfg, false)
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if res.FilesRemoved != 3 || res.BytesFreed != 18 {
		t.Fatalf("live mismatch: got files=%d bytes=%d, want files=3 bytes=18", res.FilesRemoved, res.BytesFreed)
	}

	// Verify deletions
	for _, gone := range []string{oldTopFile, oldNestedFile, oldNestedDir, filepath.Join(tmpRoot, "installer_old"), oldInMixed} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Errorf("expected %s to be deleted", gone)
		}
	}

	// Verify preservations
	for _, kept := range []string{tmpRoot, newTopFile, newInMixed, mixedDir, recentEmptyDir} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("expected %s to be preserved: %v", kept, err)
		}
	}
}
