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

// RunTempCleaner recursively removes files in %TEMP% older than cfg.MaxAgeHours
// and prunes empty subdirectories that are also older than cfg.MaxAgeHours.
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

	if _, err := os.Stat(target); err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	cutoff := time.Now().Add(-time.Duration(cfg.MaxAgeHours * float64(time.Hour)))
	type subdirEntry struct {
		path    string
		modTime time.Time
	}
	var subdirs []subdirEntry

	_ = filepath.WalkDir(target, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			res.Skipped++
			return nil
		}
		if d.IsDir() {
			if path != target {
				if info, err := d.Info(); err == nil {
					subdirs = append(subdirs, subdirEntry{path: path, modTime: info.ModTime()})
				}
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			res.Skipped++
			return nil
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		if dryRun {
			res.FilesRemoved++
			res.BytesFreed += info.Size()
			return nil
		}
		if err := os.Remove(path); err != nil {
			res.Skipped++
			return nil
		}
		res.FilesRemoved++
		res.BytesFreed += info.Size()
		return nil
	})

	if !dryRun {
		// Remove empty subdirectories bottom-up if their pre-cleanup ModTime was older than cutoff.
		for i := len(subdirs) - 1; i >= 0; i-- {
			dir := subdirs[i]
			if dir.modTime.After(cutoff) {
				continue
			}
			// os.Remove only removes empty directories; non-empty or locked dirs are safely skipped.
			_ = os.Remove(dir.path)
		}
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
