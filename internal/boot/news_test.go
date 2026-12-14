package boot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"deskpilot/internal/config"
)

func TestLoadOrCreateNewsSources_CreatesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "news_sources.json")

	cfg, err := loadOrCreateNewsSources(path)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if cfg.MaxTotal != 6 {
		t.Fatalf("expected MaxTotal 6, got %d", cfg.MaxTotal)
	}
	if len(cfg.Sources) != 3 {
		t.Fatalf("expected 3 default sources, got %d", len(cfg.Sources))
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected default config file to be created: %v", err)
	}
}

func TestRunNewsDigest_InvalidConfigReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "news_sources.json")
	if err := os.WriteFile(path, []byte("{invalid json"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := RunNewsDigest(config.NewsConfig{
		Enabled:     true,
		SourcesPath: path,
	})
	if res.Err == nil || !strings.Contains(res.Err.Error(), "unable to load news config") {
		t.Fatalf("expected 'unable to load news config' error, got %v", res.Err)
	}
}

func TestRunNewsDigest_MixedRSSAndAtom(t *testing.T) {
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item><title>RSS One</title><link>https://example.com/1</link></item>
  <item><title>RSS Two</title><link>https://example.com/2</link></item>
  <item><title>RSS Three</title><link>https://example.com/3</link></item>
</channel></rss>`))
	}))
	defer rssSrv.Close()

	atomSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry><title>Atom One</title><link href="https://example.com/a1"/></entry>
  <entry><title>Atom Two</title><link href="https://example.com/a2"/></entry>
</feed>`))
	}))
	defer atomSrv.Close()

	path := filepath.Join(t.TempDir(), "news_sources.json")
	cfgFile := NewsSourcesFile{
		MaxTotal: 3,
		Sources: []NewsSourceConfig{
			{Topic: "Tech", URL: rssSrv.URL, MaxItems: 2},
			{Topic: "Blogs", URL: atomSrv.URL, MaxItems: 2},
		},
	}
	data, _ := json.Marshal(cfgFile)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	res := RunNewsDigest(config.NewsConfig{
		Enabled:     true,
		SourcesPath: path,
	})
	if res.Err != nil {
		t.Fatalf("unexpected error: %v", res.Err)
	}
	if len(res.Items) != 3 {
		t.Fatalf("expected 3 items (capped by MaxTotal), got %d", len(res.Items))
	}
}

func TestRankAndFilterNews_DedupMuteAndWeight(t *testing.T) {
	candidates := []scoredNewsItem{
		{item: NewsItem{Topic: "Tech", Title: "Sponsored: Buy Now", Link: "https://ad.example.com/1"}, score: 5.0},
		{item: NewsItem{Topic: "Tech", Title: "AI Breakthrough", Link: "https://example.com/ai?utm_source=rss"}, score: 1.5},
		{item: NewsItem{Topic: "World", Title: "AI Breakthrough", Link: "https://other.example.com/ai"}, score: 1.0},
		{item: NewsItem{Topic: "Music", Title: "Concert Tour", Link: "https://example.com/tour"}, score: 2.0},
	}

	got := rankAndFilterNews(candidates, []string{"sponsored"}, 6)
	if len(got) != 2 {
		t.Fatalf("expected 2 items after mute and dedup, got %d", len(got))
	}
	if got[0].Title != "Concert Tour" || got[1].Title != "AI Breakthrough" {
		t.Fatalf("unexpected order: %+v", got)
	}
}

func TestNewsCache_HitAndExpiry(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "news_cache.db")
	now := time.Unix(1700000000, 0)
	items := []NewsItem{
		{Topic: "Tech", Title: "Cached Headline", Link: "https://example.com/cached"},
	}

	saveCachedNews(dbPath, items, now)

	got, ok := loadCachedNews(dbPath, 30*time.Minute, now.Add(10*time.Minute))
	if !ok || len(got) != 1 || got[0].Title != "Cached Headline" {
		t.Fatalf("expected cache hit, got ok=%v items=%+v", ok, got)
	}

	if _, ok := loadCachedNews(dbPath, 30*time.Minute, now.Add(31*time.Minute)); ok {
		t.Fatalf("expected cache miss after TTL expiry")
	}
}
