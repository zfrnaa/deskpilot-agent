package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"deskpilot/internal/config"
)

type TempCleanResult struct {
	TargetDir    string
	FilesRemoved int
	BytesFreed   int64
	Skipped      int
	DryRun       bool
	Duration     time.Duration
	Err          error
}

// RunTempCleaner removes files in %TEMP% older than cfg.MaxAgeHours.
// If dryRun is true, it only counts eligible files without deleting them.
func RunTempCleaner(cfg config.TempCleanerConfig, dryRun bool) TempCleanResult {
	start := time.Now()
	res := TempCleanResult{DryRun: dryRun}

	if !cfg.Enabled {
		res.Duration = time.Since(start)
		return res
	}

	target := cfg.TempPath
	if target == "" {
		target = os.TempDir()
	}
	res.TargetDir = target

	entries, err := os.ReadDir(target)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	cutoff := time.Now().Add(-time.Duration(cfg.MaxAgeHours * float64(time.Hour)))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			res.Skipped++
			continue
		}
		if info.ModTime().After(cutoff) {
			continue
		}
		fullPath := filepath.Join(target, entry.Name())
		if dryRun {
			res.FilesRemoved++
			res.BytesFreed += info.Size()
			continue
		}
		if err := os.Remove(fullPath); err != nil {
			res.Skipped++
			continue
		}
		res.FilesRemoved++
		res.BytesFreed += info.Size()
	}

	res.Duration = time.Since(start)
	return res
}

func FormatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}
