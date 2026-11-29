package boot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

type SystemCareResult struct {
	FilesCleaned int
	BytesFreed   int64
	Categories   map[string]int64
	DryRun       bool
	Duration     time.Duration
}

// RunSystemCareDeepClean performs 3-in-1 deep hygiene across dev caches
// (npm, pip, uv), memory dumps, and browser cache directories.
func RunSystemCareDeepClean(ctx context.Context, dryRun bool) SystemCareResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.boot")
	_, span := tracer.Start(ctx, "systemcare_deep_clean")
	defer span.End()

	res := SystemCareResult{
		Categories: make(map[string]int64),
		DryRun:     dryRun,
	}

	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")

	targets := []struct {
		Category string
		Path     string
		ExtsOnly []string
	}{
		{"Dev Caches", filepath.Join(localAppData, "npm-cache"), nil},
		{"Dev Caches", filepath.Join(localAppData, "pip", "Cache"), nil},
		{"Dev Caches", filepath.Join(localAppData, "uv", "cache"), nil},
		{"Dev Caches", filepath.Join(appData, "npm-cache"), nil},
		{"Memory Dumps", filepath.Join(localAppData, "CrashDumps"), []string{".dmp"}},
	}

	cutoff := time.Now().Add(-7 * 24 * time.Hour)

	for _, t := range targets {
		if t.Path == "" {
			continue
		}
		if _, err := os.Stat(t.Path); err != nil {
			continue
		}
		_ = filepath.WalkDir(t.Path, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if len(t.ExtsOnly) > 0 {
				ext := strings.ToLower(filepath.Ext(d.Name()))
				matched := false
				for _, want := range t.ExtsOnly {
					if ext == want {
						matched = true
						break
					}
				}
				if !matched {
					return nil
				}
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			if info.ModTime().After(cutoff) {
				return nil
			}
			size := info.Size()
			if !dryRun {
				if err := os.Remove(path); err != nil {
					return nil
				}
			}
			res.FilesCleaned++
			res.BytesFreed += size
			res.Categories[t.Category] += size
			return nil
		})
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.Bool("systemcare.dry_run", dryRun),
		attribute.Int("systemcare.files_cleaned", res.FilesCleaned),
		attribute.Int64("systemcare.bytes_freed", res.BytesFreed),
	)
	return res
}
