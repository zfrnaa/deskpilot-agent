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

	// 3. Luma Browser (Electron/SQLite luma.db)
	lumaDB := filepath.Join(localAppData, "Luma", "User Data", "Profiles", "default", "luma.db")
	if total, dups, ok := auditLumaBookmarks(lumaDB); ok {
		res.Browsers = append(res.Browsers, BrowserBookmarkSummary{
			Browser:    "Luma",
			Total:      total,
			Duplicates: dups,
		})
		res.TotalBookmarks += total
		res.TotalDuplicates += dups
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
// for all detected browsers (Chrome, Edge, Brave, Vivaldi, Floorp, Firefox).
// When dryRun is false, a .bak copy is written before modifying each bookmarks file/database.
func RunBookmarkCleanup(ctx context.Context, dryRun bool) BookmarkCleanupResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	_, span := tracer.Start(ctx, "browser_bookmark_cleanup")
	defer span.End()

	res := BookmarkCleanupResult{DryRun: dryRun}
	localAppData := os.Getenv("LOCALAPPDATA")
	appData := os.Getenv("APPDATA")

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

	geckoRoots := []struct {
		Name string
		Root string
	}{
		{"Floorp", filepath.Join(appData, "Floorp", "Profiles")},
		{"Firefox", filepath.Join(appData, "Mozilla", "Firefox", "Profiles")},
	}

	for _, g := range geckoRoots {
		dups, titles, changed, ok := cleanGeckoBookmarks(g.Root, dryRun)
		if !ok || !changed {
			continue
		}
		res.BrowsersModified = append(res.BrowsersModified, g.Name)
		res.DuplicatesRemoved += dups
		res.TitlesCleaned += titles
	}

	lumaDB := filepath.Join(localAppData, "Luma", "User Data", "Profiles", "default", "luma.db")
	if dups, titles, changed, ok := cleanLumaBookmarks(lumaDB, dryRun); ok && changed {
		res.BrowsersModified = append(res.BrowsersModified, "Luma")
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

func sqliteReadOnlyURI(dbPath string) string {
	p := filepath.ToSlash(dbPath)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := &url.URL{
		Scheme:   "file",
		Path:     p,
		RawQuery: "immutable=1&mode=ro",
	}
	return u.String()
}

func auditLumaBookmarks(dbPath string) (int, int, bool) {
	if _, err := os.Stat(dbPath); err != nil {
		return 0, 0, false
	}
	db, err := sql.Open("sqlite", sqliteReadOnlyURI(dbPath))
	if err != nil {
		return 0, 0, false
	}
	defer db.Close()

	rows, err := db.Query(`SELECT url FROM bookmarks WHERE kind = 'url' AND url IS NOT NULL AND url LIKE 'http%'`)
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

func cleanLumaBookmarks(dbPath string, dryRun bool) (dupsRemoved int, titlesCleaned int, changed bool, ok bool) {
	if _, err := os.Stat(dbPath); err != nil {
		return 0, 0, false, false
	}
	roDB, err := sql.Open("sqlite", sqliteReadOnlyURI(dbPath))
	if err != nil {
		return 0, 0, false, false
	}
	rows, err := roDB.Query(`
		SELECT id, COALESCE(title, ''), url
		FROM bookmarks
		WHERE kind = 'url' AND url IS NOT NULL AND url LIKE 'http%'
		ORDER BY id ASC
	`)
	if err != nil {
		roDB.Close()
		return 0, 0, false, false
	}

	type titleUpdate struct {
		id    int64
		title string
	}
	var dupIDs []int64
	var updates []titleUpdate
	seen := make(map[string]bool)

	for rows.Next() {
		var id int64
		var title, rawURL string
		if err := rows.Scan(&id, &title, &rawURL); err != nil || rawURL == "" {
			continue
		}
		norm := strings.TrimRight(strings.ToLower(rawURL), "/")
		if seen[norm] {
			dupIDs = append(dupIDs, id)
			dupsRemoved++
			changed = true
			continue
		}
		seen[norm] = true
		if title != "" {
			cleaned := cleanBookmarkTitle(title)
			if cleaned != title && cleaned != "" {
				updates = append(updates, titleUpdate{id: id, title: cleaned})
				titlesCleaned++
				changed = true
			}
		}
	}
	rows.Close()
	roDB.Close()

	if !changed || dryRun {
		return dupsRemoved, titlesCleaned, changed, true
	}

	if data, err := os.ReadFile(dbPath); err == nil {
		_ = os.WriteFile(dbPath+".bak", data, 0644)
	}

	rwDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}
	defer rwDB.Close()
	_, _ = rwDB.Exec("PRAGMA busy_timeout = 3000;")

	tx, err := rwDB.Begin()
	if err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}
	for _, id := range dupIDs {
		if _, err := tx.Exec("DELETE FROM bookmarks WHERE id = ?", id); err != nil {
			_ = tx.Rollback()
			return dupsRemoved, titlesCleaned, false, false
		}
	}
	for _, upd := range updates {
		if _, err := tx.Exec("UPDATE bookmarks SET title = ? WHERE id = ?", upd.title, upd.id); err != nil {
			_ = tx.Rollback()
			return dupsRemoved, titlesCleaned, false, false
		}
	}
	if err := tx.Commit(); err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}

	return dupsRemoved, titlesCleaned, true, true
}

func findGeckoPlacesDB(profilesRoot string) string {
	entries, err := os.ReadDir(profilesRoot)
	if err != nil {
		return ""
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
	return dbPath
}

func cleanGeckoBookmarks(profilesRoot string, dryRun bool) (dupsRemoved int, titlesCleaned int, changed bool, ok bool) {
	dbPath := findGeckoPlacesDB(profilesRoot)
	if dbPath == "" {
		return 0, 0, false, false
	}

	roDB, err := sql.Open("sqlite", sqliteReadOnlyURI(dbPath))
	if err != nil {
		return 0, 0, false, false
	}
	rows, err := roDB.Query(`
		SELECT b.id, COALESCE(b.title, ''), p.url
		FROM moz_bookmarks b
		JOIN moz_places p ON b.fk = p.id
		WHERE b.type = 1 AND p.url LIKE 'http%'
		ORDER BY b.id ASC
	`)
	if err != nil {
		roDB.Close()
		return 0, 0, false, false
	}

	type titleUpdate struct {
		id    int64
		title string
	}
	var dupIDs []int64
	var updates []titleUpdate
	seen := make(map[string]bool)

	for rows.Next() {
		var id int64
		var title, rawURL string
		if err := rows.Scan(&id, &title, &rawURL); err != nil || rawURL == "" {
			continue
		}
		norm := strings.TrimRight(strings.ToLower(rawURL), "/")
		if seen[norm] {
			dupIDs = append(dupIDs, id)
			dupsRemoved++
			changed = true
			continue
		}
		seen[norm] = true
		if title != "" {
			cleaned := cleanBookmarkTitle(title)
			if cleaned != title && cleaned != "" {
				updates = append(updates, titleUpdate{id: id, title: cleaned})
				titlesCleaned++
				changed = true
			}
		}
	}
	rows.Close()
	roDB.Close()

	if !changed || dryRun {
		return dupsRemoved, titlesCleaned, changed, true
	}

	if data, err := os.ReadFile(dbPath); err == nil {
		_ = os.WriteFile(dbPath+".bak", data, 0644)
	}

	rwDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}
	defer rwDB.Close()
	_, _ = rwDB.Exec("PRAGMA busy_timeout = 3000;")

	tx, err := rwDB.Begin()
	if err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}
	for _, id := range dupIDs {
		if _, err := tx.Exec("DELETE FROM moz_bookmarks WHERE id = ?", id); err != nil {
			_ = tx.Rollback()
			return dupsRemoved, titlesCleaned, false, false
		}
	}
	for _, upd := range updates {
		if _, err := tx.Exec("UPDATE moz_bookmarks SET title = ? WHERE id = ?", upd.title, upd.id); err != nil {
			_ = tx.Rollback()
			return dupsRemoved, titlesCleaned, false, false
		}
	}
	if err := tx.Commit(); err != nil {
		return dupsRemoved, titlesCleaned, false, false
	}

	return dupsRemoved, titlesCleaned, true, true
}

func auditGeckoBookmarks(profilesRoot string) (int, int, bool) {
	dbPath := findGeckoPlacesDB(profilesRoot)
	if dbPath == "" {
		return 0, 0, false
	}

	// Use read-only immutable URI so we never contend with an open browser.
	db, err := sql.Open("sqlite", sqliteReadOnlyURI(dbPath))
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

