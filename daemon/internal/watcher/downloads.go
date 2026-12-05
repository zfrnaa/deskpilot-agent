package watcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deskpilot/daemon/internal/db"
)

// DownloadsMinFileAge is how long a file must sit untouched before it is considered
// ready to sort. Mirrors MIN_FILE_AGE_MINUTES / DOWNLOADS_MIN_FILE_AGE_SECONDS in Python.
const DownloadsMinFileAge = 10 * time.Minute

// partialDownloadExts are in-progress browser/download-manager files that are never sorted.
var partialDownloadExts = map[string]bool{
	".crdownload": true, ".part": true, ".partial": true,
	".download": true, ".opdownload": true, ".tmp": true,
}

// CountEligibleDownloads counts top-level files in the downloads directory that are ready to sort:
// non-hidden, not partial downloads, and unmodified for at least minAge.
func CountEligibleDownloads(dirPath string, minAge time.Duration) (int, error) {
	if dirPath == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}

	now := time.Now()
	count := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") {
			continue
		}
		if lower := strings.ToLower(name); lower == "desktop.ini" || lower == "thumbs.db" {
			continue
		}
		if partialDownloadExts[strings.ToLower(filepath.Ext(name))] {
			continue
		}
		info, err := entry.Info()
		if err != nil || isHiddenOrSystem(info) || now.Sub(info.ModTime()) < minAge {
			continue
		}
		count++
	}
	return count, nil
}

// TimestampStore provides timestamp lookup for watcher cadence checks.
type TimestampStore interface {
	GetLastTimestamp(key string) (float64, error)
}

// ShouldTriggerDownloads checks if the configured downloads cadence (in days) has elapsed since last triage.
func ShouldTriggerDownloads(store TimestampStore, cadenceDays int) (bool, error) {
	lastTs, err := store.GetLastTimestamp(db.DownloadsLastTriggerKey)
	if err != nil {
		return false, err
	}
	if lastTs <= 0 {
		return true, nil
	}

	secondsThreshold := float64(cadenceDays * 86400)
	now := float64(time.Now().Unix())
	return (now - lastTs) >= secondsThreshold, nil
}

// categoryFolderFor returns the destination subfolder name for a filename, matching Python's CATEGORY_FOLDERS.
func categoryFolderFor(name string) string {
	lower := strings.ToLower(name)
	for _, compound := range []string{".tar.gz", ".tar.bz2", ".tar.xz"} {
		if strings.HasSuffix(lower, compound) {
			return "Archives"
		}
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".exe", ".msi", ".msix", ".appx", ".pkg", ".deb", ".rpm", ".dmg", ".appimage", ".iso", ".apk":
		return "Installers"
	case ".zip", ".tar", ".gz", ".7z", ".rar", ".tgz", ".bz2", ".xz":
		return "Archives"
	case ".pdf", ".docx", ".xlsx", ".pptx", ".csv", ".txt", ".doc", ".xls", ".ppt", ".rtf", ".odt", ".ods", ".odp", ".md", ".epub":
		return "Documents"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".svg", ".ico", ".tif", ".tiff", ".heic", ".psd":
		return "Images"
	case ".mp4", ".mkv", ".webm", ".avi", ".mov", ".wmv", ".flv", ".m4v":
		return "Videos"
	case ".mp3", ".wav", ".flac", ".aac", ".ogg", ".m4a", ".wma", ".opus":
		return "Audio"
	case ".py", ".js", ".ts", ".jsx", ".tsx", ".json", ".html", ".css", ".go", ".java", ".c", ".cpp", ".h", ".cs", ".rs", ".sh", ".ps1", ".bat", ".sql", ".xml", ".yaml", ".yml", ".toml", ".ipynb":
		return "Code"
	default:
		return "Other"
	}
}

func resolveSafeDest(destDir, name string) string {
	candidate := filepath.Join(destDir, name)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate = filepath.Join(destDir, fmt.Sprintf("%s_%d%s", stem, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

// AutoSortDownloads moves eligible top-level files into their category subfolders.
// It never deletes files and skips hidden/system, partial, and recently modified files.
func AutoSortDownloads(dirPath string, minAge time.Duration) (int, error) {
	if dirPath == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}

	now := time.Now()
	moved := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") {
			continue
		}
		if lower := strings.ToLower(name); lower == "desktop.ini" || lower == "thumbs.db" {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if partialDownloadExts[ext] || ext == ".dll" || ext == ".sys" || ext == ".drv" {
			continue
		}
		info, err := entry.Info()
		if err != nil || isHiddenOrSystem(info) || now.Sub(info.ModTime()) < minAge {
			continue
		}

		destDir := filepath.Join(dirPath, categoryFolderFor(name))
		if err := os.MkdirAll(destDir, 0755); err != nil {
			return moved, err
		}
		src := filepath.Join(dirPath, name)
		dst := resolveSafeDest(destDir, name)
		if err := os.Rename(src, dst); err != nil {
			return moved, err
		}
		moved++
	}
	return moved, nil
}
