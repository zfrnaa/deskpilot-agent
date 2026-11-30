package agents

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestCleanBookmarkTitle(t *testing.T) {
	if got := cleanBookmarkTitle("  Hello   World \t\n "); got != "Hello World" {
		t.Fatalf("expected 'Hello World', got %q", got)
	}
}

func TestAuditAndCleanChromiumBookmarks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Bookmarks")
	doc := map[string]any{
		"roots": map[string]any{
			"bookmark_bar": map[string]any{
				"type": "folder",
				"children": []any{
					map[string]any{"type": "url", "name": "  Example   Site ", "url": "https://example.com/"},
					map[string]any{"type": "url", "name": "Dup", "url": "https://EXAMPLE.com"},
				},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}

	total, dups, ok := auditChromiumBookmarks(path)
	if !ok || total != 2 || dups != 1 {
		t.Fatalf("unexpected audit: ok=%v total=%d dups=%d", ok, total, dups)
	}

	dupsRemoved, titlesCleaned, changed, ok := cleanChromiumBookmarks(path, false)
	if !ok || !changed || dupsRemoved != 1 || titlesCleaned != 1 {
		t.Fatalf("unexpected cleanup: ok=%v changed=%v dups=%d titles=%d", ok, changed, dupsRemoved, titlesCleaned)
	}

	if _, err := os.Stat(path + ".bak"); err != nil {
		t.Fatalf("expected .bak file to exist: %v", err)
	}

	total, dups, ok = auditChromiumBookmarks(path)
	if !ok || total != 1 || dups != 0 {
		t.Fatalf("unexpected post-clean audit: ok=%v total=%d dups=%d", ok, total, dups)
	}
}

func TestAuditAndCleanLumaBookmarks(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "luma.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE bookmarks (
			id INTEGER PRIMARY KEY,
			kind TEXT NOT NULL,
			title TEXT NOT NULL,
			url TEXT
		);
		INSERT INTO bookmarks (id, kind, title, url) VALUES
			(1, 'folder', 'Bar', NULL),
			(2, 'url', '  Messy   Title ', 'https://luma.example.com/'),
			(3, 'url', 'Dup', 'https://luma.example.com');
	`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	total, dups, ok := auditLumaBookmarks(dbPath)
	if !ok || total != 2 || dups != 1 {
		t.Fatalf("unexpected luma audit: ok=%v total=%d dups=%d", ok, total, dups)
	}

	dupsRemoved, titlesCleaned, changed, ok := cleanLumaBookmarks(dbPath, false)
	if !ok || !changed || dupsRemoved != 1 || titlesCleaned != 1 {
		t.Fatalf("unexpected luma cleanup: ok=%v changed=%v dups=%d titles=%d", ok, changed, dupsRemoved, titlesCleaned)
	}

	if _, err := os.Stat(dbPath + ".bak"); err != nil {
		t.Fatalf("expected .bak file to exist: %v", err)
	}

	total, dups, ok = auditLumaBookmarks(dbPath)
	if !ok || total != 1 || dups != 0 {
		t.Fatalf("unexpected post-clean luma audit: ok=%v total=%d dups=%d", ok, total, dups)
	}
}
