package boot

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deskpilot/internal/notify"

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

type systemCareTarget struct {
	Category    string
	PathPattern string
	ExtsOnly    []string
	MaxAge      time.Duration
}

// RunSystemCareDeepClean performs deep hygiene across dev caches, browsers,
// chat/media apps, gaming launchers/shaders, safe logs, and memory dumps.
func RunSystemCareDeepClean(ctx context.Context, dryRun bool) SystemCareResult {
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")
	userProfile, _ := os.UserHomeDir()
	programFilesX86 := os.Getenv("ProgramFiles(x86)")

	targets := defaultSystemCareTargets(localAppData, appData, userProfile, programFilesX86)
	return runSystemCareWithTargets(ctx, targets, dryRun)
}

func defaultSystemCareTargets(localAppData, appData, userProfile, programFilesX86 string) []systemCareTarget {
	const (
		defaultAge = 7 * 24 * time.Hour
		shaderAge  = 30 * 24 * time.Hour
	)

	var targets []systemCareTarget
	add := func(cat, base string, rel string, exts []string, maxAge time.Duration) {
		if base == "" {
			return
		}
		targets = append(targets, systemCareTarget{
			Category:    cat,
			PathPattern: filepath.Join(base, rel),
			ExtsOnly:    exts,
			MaxAge:      maxAge,
		})
	}

	// Dev Caches (7d)
	add("Dev Caches", localAppData, "npm-cache", nil, defaultAge)
	add("Dev Caches", appData, "npm-cache", nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("pip", "Cache"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("uv", "cache"), nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join(".gradle", "caches"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("Yarn", "Cache"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("pnpm", "store"), nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join(".cargo", "registry", "cache"), nil, defaultAge)
	add("Dev Caches", localAppData, "go-build", nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join(".nuget", "http-cache"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("JetBrains", "*", "caches"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("Android", "Sdk", ".temp"), nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join(".android", "cache"), nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join("scoop", "cache"), nil, defaultAge)
	add("Dev Caches", userProfile, filepath.Join(".bun", "install", "cache"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("pypoetry", "Cache"), nil, defaultAge)
	add("Dev Caches", localAppData, filepath.Join("ruff", "cache"), nil, defaultAge)

	// Browser Caches (7d)
	for _, chromiumRoot := range []string{
		filepath.Join("Google", "Chrome", "User Data"),
		filepath.Join("Microsoft", "Edge", "User Data"),
		filepath.Join("BraveSoftware", "Brave-Browser", "User Data"),
	} {
		add("Browser Caches", localAppData, filepath.Join(chromiumRoot, "*", "Cache"), nil, defaultAge)
		add("Browser Caches", localAppData, filepath.Join(chromiumRoot, "*", "Code Cache"), nil, defaultAge)
	}
	add("Browser Caches", localAppData, filepath.Join("Mozilla", "Firefox", "Profiles", "*", "cache2"), nil, defaultAge)
	add("Browser Caches", localAppData, filepath.Join("Floorp", "Profiles", "*", "cache2"), nil, defaultAge)

	// App & Chat Caches (7d)
	electronApps := []string{"discord", "Slack", "Notion", "obsidian", "Figma", "Postman"}
	for _, app := range electronApps {
		add("App & Chat Caches", appData, filepath.Join(app, "Cache"), nil, defaultAge)
		add("App & Chat Caches", appData, filepath.Join(app, "Code Cache"), nil, defaultAge)
		add("App & Chat Caches", appData, filepath.Join(app, "GPUCache"), nil, defaultAge)
	}
	add("App & Chat Caches", localAppData, filepath.Join("Packages", "MSTeams_8wekyb3d8bbwe", "LocalCache"), nil, defaultAge)
	add("App & Chat Caches", localAppData, filepath.Join("Spotify", "Storage"), nil, defaultAge)
	add("App & Chat Caches", appData, filepath.Join("Code", "Cache"), nil, defaultAge)
	add("App & Chat Caches", appData, filepath.Join("Code", "CachedData"), nil, defaultAge)
	add("App & Chat Caches", appData, filepath.Join("Code", "CachedExtensionVSIXs"), nil, defaultAge)
	add("App & Chat Caches", appData, filepath.Join("Adobe", "Common", "Media Cache"), nil, defaultAge)
	add("App & Chat Caches", appData, filepath.Join("Adobe", "Common", "Media Cache Files"), nil, defaultAge)

	// Gaming Launchers (7d)
	add("Gaming & Shaders", localAppData, filepath.Join("Steam", "htmlcache"), nil, defaultAge)
	add("Gaming & Shaders", programFilesX86, filepath.Join("Steam", "logs"), nil, defaultAge)
	add("Gaming & Shaders", programFilesX86, filepath.Join("Steam", "dumps"), nil, defaultAge)
	add("Gaming & Shaders", localAppData, filepath.Join("EpicGamesLauncher", "Saved", "webcache*"), nil, defaultAge)
	add("Gaming & Shaders", localAppData, filepath.Join("EpicGamesLauncher", "Saved", "Logs"), nil, defaultAge)
	add("Gaming & Shaders", localAppData, filepath.Join("EpicGamesLauncher", "Saved", "Crashes"), nil, defaultAge)

	// GPU Shader Caches (30d so active games keep compiled shaders)
	add("Gaming & Shaders", localAppData, filepath.Join("NVIDIA", "DXCache"), nil, shaderAge)
	add("Gaming & Shaders", localAppData, filepath.Join("NVIDIA", "GLCache"), nil, shaderAge)
	add("Gaming & Shaders", localAppData, filepath.Join("AMD", "DxCache"), nil, shaderAge)
	add("Gaming & Shaders", localAppData, filepath.Join("AMD", "GLCache"), nil, shaderAge)
	add("Gaming & Shaders", localAppData, "D3DSCache", nil, shaderAge)

	// App & Crash Logs (7d)
	add("App & Crash Logs", appData, filepath.Join("Code", "logs"), nil, defaultAge)
	for _, app := range electronApps {
		add("App & Crash Logs", appData, filepath.Join(app, "logs"), nil, defaultAge)
		add("App & Crash Logs", appData, filepath.Join(app, "Crashpad", "reports"), nil, defaultAge)
	}
	add("App & Crash Logs", localAppData, filepath.Join("Microsoft", "Windows", "WER", "ReportArchive"), nil, defaultAge)
	add("App & Crash Logs", localAppData, filepath.Join("Microsoft", "Windows", "WER", "ReportQueue"), nil, defaultAge)
	add("App & Crash Logs", localAppData, filepath.Join("Microsoft", "Windows", "WER", "Temp"), nil, defaultAge)
	add("App & Crash Logs", localAppData, filepath.Join("Packages", "Microsoft.DesktopAppInstaller_*", "LocalState", "DiagOutputDir"), nil, defaultAge)
	add("App & Crash Logs", userProfile, filepath.Join(".gradle", "daemon"), []string{".log"}, defaultAge)
	add("App & Crash Logs", localAppData, filepath.Join("JetBrains", "*", "log"), nil, defaultAge)

	// Memory Dumps (7d)
	add("Memory Dumps", localAppData, "CrashDumps", []string{".dmp"}, defaultAge)

	return targets
}

func runSystemCareWithTargets(ctx context.Context, targets []systemCareTarget, dryRun bool) SystemCareResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.boot")
	_, span := tracer.Start(ctx, "systemcare_deep_clean")
	defer span.End()

	res := SystemCareResult{
		Categories: make(map[string]int64),
		DryRun:     dryRun,
	}

	now := time.Now()
	for _, t := range targets {
		if t.PathPattern == "" {
			continue
		}
		var roots []string
		if strings.ContainsAny(t.PathPattern, "*?[") {
			matched, err := filepath.Glob(t.PathPattern)
			if err != nil {
				continue
			}
			roots = matched
		} else {
			roots = []string{t.PathPattern}
		}

		maxAge := t.MaxAge
		if maxAge <= 0 {
			maxAge = 7 * 24 * time.Hour
		}
		cutoff := now.Add(-maxAge)

		for _, root := range roots {
			info, err := os.Stat(root)
			if err != nil || !info.IsDir() {
				continue
			}

			type subdirEntry struct {
				path    string
				modTime time.Time
			}
			var subdirs []subdirEntry

			_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if path != root {
						if dirInfo, err := d.Info(); err == nil {
							subdirs = append(subdirs, subdirEntry{path: path, modTime: dirInfo.ModTime()})
						}
					}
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
				fInfo, err := d.Info()
				if err != nil {
					return nil
				}
				if fInfo.ModTime().After(cutoff) {
					return nil
				}
				size := fInfo.Size()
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

			if !dryRun {
				for i := len(subdirs) - 1; i >= 0; i-- {
					dir := subdirs[i]
					if dir.modTime.After(cutoff) {
						continue
					}
					_ = os.Remove(dir.path)
				}
			}
		}
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.Bool("systemcare.dry_run", dryRun),
		attribute.Int("systemcare.files_cleaned", res.FilesCleaned),
		attribute.Int64("systemcare.bytes_freed", res.BytesFreed),
	)
	return res
}

// MonthlySystemCareCadenceDays is the default interval between automatic SystemCare runs.
const MonthlySystemCareCadenceDays = 30

// ShouldTriggerMonthlySystemCare returns true if cadenceDays have elapsed since the last recorded run.
func ShouldTriggerMonthlySystemCare(db *sql.DB, cadenceDays int) (bool, error) {
	if db == nil {
		return false, nil
	}
	if cadenceDays <= 0 {
		cadenceDays = MonthlySystemCareCadenceDays
	}
	lastTs, err := getMonthlySystemCareTimestamp(db)
	if err != nil {
		return false, err
	}
	if lastTs == 0 {
		return true, nil
	}
	elapsed := time.Since(time.Unix(int64(lastTs), 0))
	return elapsed >= time.Duration(cadenceDays)*24*time.Hour, nil
}

// RecordMonthlySystemCareRunAtPath opens the SQLite store at dbPath and records the run timestamp.
func RecordMonthlySystemCareRunAtPath(dbPath string) error {
	if dbPath == "" {
		return nil
	}
	db, err := openCadenceDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	return recordMonthlySystemCareTimestamp(db)
}

// RunMonthlySystemCareIfDue checks the SQLite cadence timestamp and, if due, runs SystemCare Deep Clean,
// advances the cadence timestamp, and dispatches a Go Bento notification when files were cleaned.
func RunMonthlySystemCareIfDue(ctx context.Context, dbPath string, cadenceDays int, dryRun bool) (SystemCareResult, bool, error) {
	return runMonthlySystemCareIfDue(
		ctx,
		dbPath,
		cadenceDays,
		dryRun,
		func(c context.Context, dr bool) SystemCareResult {
			return RunSystemCareDeepClean(c, dr)
		},
		func(title, body string) error {
			if err := notify.ShowBentoNotification(title, body, "deskpilot://open"); err != nil {
				return notify.SendWindowsToast(title, body, "deskpilot://open")
			}
			return nil
		},
	)
}

func runMonthlySystemCareIfDue(
	ctx context.Context,
	dbPath string,
	cadenceDays int,
	dryRun bool,
	cleanFn func(context.Context, bool) SystemCareResult,
	notifyFn func(title, body string) error,
) (SystemCareResult, bool, error) {
	if dbPath == "" {
		return SystemCareResult{}, false, nil
	}
	db, err := openCadenceDB(dbPath)
	if err != nil {
		return SystemCareResult{}, false, err
	}
	defer db.Close()

	due, err := ShouldTriggerMonthlySystemCare(db, cadenceDays)
	if err != nil || !due {
		return SystemCareResult{}, false, err
	}

	res := cleanFn(ctx, dryRun)
	if !dryRun {
		_ = recordMonthlySystemCareTimestamp(db)
		if res.FilesCleaned > 0 && res.BytesFreed > 0 && notifyFn != nil {
			body := fmt.Sprintf("Cleaned %d stale files (%s) across caches & logs.", res.FilesCleaned, FormatBytes(res.BytesFreed))
			_ = notifyFn("DeskPilot SystemCare Deep Clean", body)
		}
	}
	return res, true, nil
}
