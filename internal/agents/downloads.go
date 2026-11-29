package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"deskpilot/internal/config"
)

type DownloadsMove struct {
	FileName string
	Category string
	Size     int64
	Stale    bool
}

type DownloadsResult struct {
	Directory   string
	TotalFound  int
	TotalMoved  int
	StaleCount  int
	TotalBytes  int64
	Moves       []DownloadsMove
	DryRun      bool
	Duration    time.Duration
	Err         error
}

var categoryExtMap = map[string]string{
	".pdf": "Documents", ".doc": "Documents", ".docx": "Documents", ".txt": "Documents",
	".md": "Documents", ".xlsx": "Documents", ".csv": "Documents", ".pptx": "Documents",
	".exe": "Installers", ".msi": "Installers", ".msix": "Installers",
	".zip": "Archives", ".rar": "Archives", ".7z": "Archives", ".tar": "Archives", ".gz": "Archives",
	".png": "Images", ".jpg": "Images", ".jpeg": "Images", ".webp": "Images", ".gif": "Images", ".svg": "Images",
	".mp4": "Media", ".mkv": "Media", ".mp3": "Media", ".wav": "Media", ".mov": "Media",
	".go": "Code", ".py": "Code", ".js": "Code", ".ts": "Code", ".json": "Code", ".yaml": "Code", ".yml": "Code",
}

func resolveDir(raw string) string {
	if raw == "" {
		raw = "~/Downloads"
	}
	if strings.HasPrefix(raw, "~/") || strings.HasPrefix(raw, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, raw[2:])
		}
	}
	return raw
}

// RunDownloadsHygiene scans top-level files in Downloads, categorizes them,
// and moves them into category folders unless dryRun is true.
// Instrumented with OpenTelemetry spans for LangSmith observability.
func RunDownloadsHygiene(ctx context.Context, cfg config.DownloadsConfig, dryRun bool) DownloadsResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	ctx, span := tracer.Start(ctx, "downloads_hygiene_agent")
	defer span.End()

	dir := resolveDir(cfg.Directory)
	res := DownloadsResult{
		Directory: dir,
		DryRun:    dryRun,
	}

	staleDays := cfg.StaleDays
	if staleDays <= 0 {
		staleDays = 30
	}
	staleCutoff := time.Now().Add(-time.Duration(staleDays) * 24 * time.Hour)

	entries, err := os.ReadDir(dir)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		span.RecordError(err)
		return res
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}

		ext := strings.ToLower(filepath.Ext(name))
		cat, ok := categoryExtMap[ext]
		if !ok {
			cat = "Other"
		}
		isStale := info.ModTime().Before(staleCutoff)
		if isStale {
			res.StaleCount++
		}

		res.TotalFound++
		res.TotalBytes += info.Size()
		res.Moves = append(res.Moves, DownloadsMove{
			FileName: name,
			Category: cat,
			Size:     info.Size(),
			Stale:    isStale,
		})

		if !dryRun {
			destDir := filepath.Join(dir, cat)
			if err := os.MkdirAll(destDir, 0o755); err == nil {
				srcPath := filepath.Join(dir, name)
				dstPath := filepath.Join(destDir, name)
				if err := os.Rename(srcPath, dstPath); err == nil {
					res.TotalMoved++
				}
			}
		}
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.String("downloads.directory", dir),
		attribute.Bool("downloads.dry_run", dryRun),
		attribute.Int("downloads.total_found", res.TotalFound),
		attribute.Int("downloads.total_moved", res.TotalMoved),
		attribute.Int("downloads.stale_count", res.StaleCount),
		attribute.Int64("downloads.total_bytes", res.TotalBytes),
	)
	return res
}
