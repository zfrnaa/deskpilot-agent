package agents

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	_ "modernc.org/sqlite"
)

type BrowserBookmarkSummary struct {
	Browser    string
	Total      int
	Duplicates int
}

type BookmarkAuditResult struct {
	Browsers        []BrowserBookmarkSummary
	TotalBookmarks  int
	TotalDuplicates int
	Duration        time.Duration
}

// RunBookmarkAudit auto-detects installed Windows browsers (Floorp, Firefox,
// Chrome, Edge, Brave, Vivaldi) and audits their bookmarks read-only.
func RunBookmarkAudit(ctx context.Context) BookmarkAuditResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	_, span := tracer.Start(ctx, "browser_bookmark_auditor")
	defer span.End()

	res := BookmarkAuditResult{}
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")

	// 1. Chromium-based browsers (JSON Bookmarks file)
	chromiumTargets := []struct {
		Name string
		Path string
	}{
		{"Chrome", filepath.Join(localAppData, "Google", "Chrome", "User Data", "Default", "Bookmarks")},
		{"Edge", filepath.Join(localAppData, "Microsoft", "Edge", "User Data", "Default", "Bookmarks")},
		{"Brave", filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data", "Default", "Bookmarks")},
		{"Vivaldi", filepath.Join(localAppData, "Vivaldi", "User Data", "Default", "Bookmarks")},
	}
	for _, b := range chromiumTargets {
		if total, dups, ok := auditChromiumBookmarks(b.Path); ok {
			res.Browsers = append(res.Browsers, BrowserBookmarkSummary{
				Browser:    b.Name,
				Total:      total,
				Duplicates: dups,
			})
			res.TotalBookmarks += total
			res.TotalDuplicates += dups
		}
	}

	// 2. Gecko-based browsers (Floorp, Firefox — read-only immutable SQLite)
	geckoRoots := []struct {
		Name string
		Root string
	}{
		{"Floorp", filepath.Join(appData, "Floorp", "Profiles")},
		{"Firefox", filepath.Join(appData, "Mozilla", "Firefox", "Profiles")},
	}
	for _, g := range geckoRoots {
		if total, dups, ok := auditGeckoBookmarks(g.Root); ok {
			res.Browsers = append(res.Browsers, BrowserBookmarkSummary{
				Browser:    g.Name,
				Total:      total,
				Duplicates: dups,
			})
			res.TotalBookmarks += total
			res.TotalDuplicates += dups
		}
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.Int("bookmarks.browsers_found", len(res.Browsers)),
		attribute.Int("bookmarks.total", res.TotalBookmarks),
		attribute.Int("bookmarks.duplicates", res.TotalDuplicates),
	)
	return res
}

type BookmarkCleanupResult struct {
	BrowsersModified  []string
	DuplicatesRemoved int
	TitlesCleaned     int
	DryRun            bool
	Duration          time.Duration
}

// RunBookmarkCleanup removes duplicate URLs and cleans messy whitespace in titles
// for Chromium-based browsers (Chrome, Edge, Brave, Vivaldi).
// When dryRun is false, a .bak copy is written before modifying each Bookmarks file.
func RunBookmarkCleanup(ctx context.Context, dryRun bool) BookmarkCleanupResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	_, span := tracer.Start(ctx, "browser_bookmark_cleanup")
	defer span.End()

	res := BookmarkCleanupResult{DryRun: dryRun}
	localAppData := os.Getenv("LOCALAPPDATA")

	chromiumTargets := []struct {
		Name string
		Path string
	}{
		{"Chrome", filepath.Join(localAppData, "Google", "Chrome", "User Data", "Default", "Bookmarks")},
		{"Edge", filepath.Join(localAppData, "Microsoft", "Edge", "User Data", "Default", "Bookmarks")},
		{"Brave", filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data", "Default", "Bookmarks")},
		{"Vivaldi", filepath.Join(localAppData, "Vivaldi", "User Data", "Default", "Bookmarks")},
	}

	for _, b := range chromiumTargets {
		dups, titles, changed, ok := cleanChromiumBookmarks(b.Path, dryRun)
		if !ok || !changed {
			continue
		}
		res.BrowsersModified = append(res.BrowsersModified, b.Name)
		res.DuplicatesRemoved += dups
		res.TitlesCleaned += titles
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.Int("bookmarks.duplicates_removed", res.DuplicatesRemoved),
		attribute.Int("bookmarks.titles_cleaned", res.TitlesCleaned),
		attribute.Bool("bookmarks.dry_run", dryRun),
	)
	return res
}

func cleanBookmarkTitle(title string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
}

func cleanChromiumBookmarks(path string, dryRun bool) (dupsRemoved int, titlesCleaned int, changed bool, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false, false
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0, 0, false, false
	}
	roots, exists := doc["roots"].(map[string]any)
	if !exists {
		return 0, 0, false, false
	}

	seen := make(map[string]bool)
	var walk func(node map[string]any)
	walk = func(node map[string]any) {
		childrenRaw, hasChildren := node["children"].([]any)
		if !hasChildren {
			return
		}
		kept := make([]any, 0, len(childrenRaw))
		for _, item := range childrenRaw {
			child, isMap := item.(map[string]any)
			if !isMap {
				kept = append(kept, item)
				continue
			}
			typ, _ := child["type"].(string)
			rawURL, _ := child["url"].(string)
			if typ == "url" && rawURL != "" {
				norm := strings.TrimRight(strings.ToLower(rawURL), "/")
				if seen[norm] {
					dupsRemoved++
					changed = true
					continue
				}
				seen[norm] = true

				if name, hasName := child["name"].(string); hasName {
					cleaned := cleanBookmarkTitle(name)
					if cleaned != name && cleaned != "" {
						child["name"] = cleaned
						titlesCleaned++
						changed = true
					}
				}
			}
			walk(child)
			kept = append(kept, child)
		}
		node["children"] = kept
	}

	for _, rootVal := range roots {
		if rootMap, isMap := rootVal.(map[string]any); isMap {
			walk(rootMap)
		}
	}

	if changed && !dryRun {
		_ = os.WriteFile(path+".bak", data, 0644)
		out, err := json.MarshalIndent(doc, "", "   ")
		if err != nil {
			return dupsRemoved, titlesCleaned, false, false
		}
		if err := os.WriteFile(path, out, 0644); err != nil {
			return dupsRemoved, titlesCleaned, false, false
		}
	}

	return dupsRemoved, titlesCleaned, changed, true
}

type chromiumNode struct {
	Type     string         `json:"type"`
	URL      string         `json:"url"`
	Children []chromiumNode `json:"children"`
}

func auditChromiumBookmarks(path string) (int, int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, false
	}
	var doc struct {
		Roots map[string]chromiumNode `json:"roots"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return 0, 0, false
	}

	seen := make(map[string]bool)
	total, dups := 0, 0
	var walk func(n chromiumNode)
	walk = func(n chromiumNode) {
		if n.Type == "url" && n.URL != "" {
			total++
			norm := strings.TrimRight(strings.ToLower(n.URL), "/")
			if seen[norm] {
				dups++
			} else {
				seen[norm] = true
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, root := range doc.Roots {
		walk(root)
	}
	return total, dups, true
}

func auditGeckoBookmarks(profilesRoot string) (int, int, bool) {
	entries, err := os.ReadDir(profilesRoot)
	if err != nil {
		return 0, 0, false
	}
	var dbPath string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		cand := filepath.Join(profilesRoot, e.Name(), "places.sqlite")
		if _, err := os.Stat(cand); err == nil {
			dbPath = cand
			if strings.Contains(strings.ToLower(e.Name()), "default") {
				break
			}
		}
	}
	if dbPath == "" {
		return 0, 0, false
	}

	// Use read-only immutable URI so we never contend with an open browser.
	u := &url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(dbPath),
		RawQuery: "immutable=1&mode=ro",
	}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return 0, 0, false
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT p.url
		FROM moz_bookmarks b
		JOIN moz_places p ON b.fk = p.id
		WHERE b.type = 1 AND p.url LIKE 'http%'
	`)
	if err != nil {
		return 0, 0, false
	}
	defer rows.Close()

	seen := make(map[string]bool)
	total, dups := 0, 0
	for rows.Next() {
		var rawURL string
		if err := rows.Scan(&rawURL); err == nil && rawURL != "" {
			total++
			norm := strings.TrimRight(strings.ToLower(rawURL), "/")
			if seen[norm] {
				dups++
			} else {
				seen[norm] = true
			}
		}
	}
	return total, dups, true
}
