package boot

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"deskpilot/internal/config"
)

type PackageUpdate struct {
	Name      string
	ID        string
	Version   string
	Available string
}

type PackageDetail struct {
	ID              string
	Publisher       string
	Description     string
	Homepage        string
	ReleaseNotes    string
	ReleaseNotesURL string
	Err             error
}

type WingetResult struct {
	Updates  []PackageUpdate
	Duration time.Duration
	Err      error
}

var multiSpaceRe = regexp.MustCompile(`\s{2,}`)

// RunWingetCheck queries winget for available upgrades and filters ignored packages.
func RunWingetCheck(cfg config.WingetConfig) WingetResult {
	start := time.Now()
	res := WingetResult{}

	if !cfg.Enabled {
		res.Duration = time.Since(start)
		return res
	}

	timeout := time.Duration(cfg.TimeoutSecs) * time.Second
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "winget", "upgrade", "--accept-source-agreements")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	ignored := make(map[string]bool, len(cfg.IgnorePackages))
	for _, pkg := range cfg.IgnorePackages {
		ignored[strings.ToLower(strings.TrimSpace(pkg))] = true
	}

	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	inTable := false
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "---") {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		// Stop at footer summary like "5 upgrades available."
		if strings.Contains(strings.ToLower(line), "upgrades available") ||
			strings.Contains(strings.ToLower(line), "package(s) have version numbers") {
			break
		}

		cols := multiSpaceRe.Split(line, -1)
		if len(cols) < 3 {
			continue
		}
		name := cols[0]
		id := cols[1]
		var curVer, availVer string
		if len(cols) >= 5 {
			curVer, availVer = cols[2], cols[3]
		} else if len(cols) == 4 {
			// Sometimes Version and Available are separated by a single space while Source is cols[3]
			verParts := strings.Fields(cols[2])
			if len(verParts) >= 2 && strings.EqualFold(cols[3], "winget") {
				curVer, availVer = verParts[0], verParts[1]
			} else {
				curVer, availVer = cols[2], cols[3]
			}
		} else {
			verParts := strings.Fields(cols[2])
			if len(verParts) < 2 {
				continue
			}
			curVer, availVer = verParts[0], verParts[1]
		}
		if isIgnored(name, id, ignored) {
			continue
		}
		res.Updates = append(res.Updates, PackageUpdate{
			Name:      name,
			ID:        id,
			Version:   curVer,
			Available: availVer,
		})
	}

	res.Duration = time.Since(start)
	return res
}

func isIgnored(name, id string, ignored map[string]bool) bool {
	ln := strings.ToLower(name)
	li := strings.ToLower(id)
	for k := range ignored {
		if k != "" && (strings.Contains(ln, k) || strings.Contains(li, k)) {
			return true
		}
	}
	return false
}

// FetchPackageDetail queries `winget show --id <id>` and parses description & release notes.
func FetchPackageDetail(pkgID string) PackageDetail {
	detail := PackageDetail{ID: pkgID}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "winget", "show", "--id", pkgID, "--exact", "--accept-source-agreements")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		detail.Err = err
		return detail
	}

	lines := strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	var currentSection string
	var descLines, notesLines []string

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "Publisher:") {
			detail.Publisher = strings.TrimSpace(strings.TrimPrefix(trimmed, "Publisher:"))
			currentSection = ""
		} else if strings.HasPrefix(trimmed, "Homepage:") {
			detail.Homepage = strings.TrimSpace(strings.TrimPrefix(trimmed, "Homepage:"))
			currentSection = ""
		} else if strings.HasPrefix(trimmed, "Release Notes Url:") {
			detail.ReleaseNotesURL = strings.TrimSpace(strings.TrimPrefix(trimmed, "Release Notes Url:"))
			currentSection = ""
		} else if strings.HasPrefix(trimmed, "Description:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Description:"))
			if rest != "" {
				descLines = append(descLines, rest)
			}
			currentSection = "description"
		} else if strings.HasPrefix(trimmed, "Release Notes:") {
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Release Notes:"))
			if rest != "" {
				notesLines = append(notesLines, rest)
			}
			currentSection = "notes"
		} else if strings.HasPrefix(raw, "  ") && trimmed != "" {
			if currentSection == "description" {
				descLines = append(descLines, trimmed)
			} else if currentSection == "notes" {
				notesLines = append(notesLines, trimmed)
			}
		} else if strings.Contains(trimmed, ":") && !strings.HasPrefix(raw, " ") {
			currentSection = ""
		}
	}

	detail.Description = strings.Join(descLines, " ")
	detail.ReleaseNotes = strings.Join(notesLines, "\n")
	return detail
}

// RunPackageUpgrade upgrades a single package by ID using winget.
func RunPackageUpgrade(ctx context.Context, pkgID string) error {
	cmd := exec.CommandContext(
		ctx,
		"winget", "upgrade",
		"--id", pkgID,
		"--exact",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--silent",
	)
	return cmd.Run()
}
