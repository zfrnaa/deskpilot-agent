package boot

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"deskpilot/internal/config"
)

const defaultNewsSourcesPath = "news_sources.json"

type NewsItem struct {
	Topic string
	Title string
	Link  string
}

type NewsResult struct {
	Items    []NewsItem
	Duration time.Duration
	Err      error
}

type NewsSourceConfig struct {
	Topic    string  `json:"topic"`
	URL      string  `json:"url"`
	Weight   float64 `json:"weight,omitempty"`
	MaxItems int     `json:"max_items"`
}

type NewsSourcesFile struct {
	MaxTotal     int                `json:"max_total"`
	MuteKeywords []string           `json:"mute_keywords,omitempty"`
	Sources      []NewsSourceConfig `json:"sources"`
}

type rssFeed struct {
	Channel struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomFeed struct {
	Entries []struct {
		Title string `xml:"title"`
		Link  struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Updated   string `xml:"updated"`
		Published string `xml:"published"`
	} `xml:"entry"`
}

type scoredNewsItem struct {
	item  NewsItem
	score float64
}

func defaultNewsSources() NewsSourcesFile {
	return NewsSourcesFile{
		MaxTotal: 6,
		Sources: []NewsSourceConfig{
			{Topic: "Tech", URL: "https://news.google.com/rss/search?q=technology+AI+when:1d&hl=en-US&gl=US&ceid=US:en", MaxItems: 2},
			{Topic: "Malaysia", URL: "https://news.google.com/rss/search?q=Malaysia+when:1d&hl=en-MY&gl=MY&ceid=MY:en", MaxItems: 2},
			{Topic: "Music", URL: "https://news.google.com/rss/search?q=K-Pop+OR+concerts+when:2d&hl=en-US&gl=US&ceid=US:en", MaxItems: 2},
		},
	}
}

func loadOrCreateNewsSources(path string) (NewsSourcesFile, error) {
	if path == "" {
		path = defaultNewsSourcesPath
	}

	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		def := defaultNewsSources()
		if dir := filepath.Dir(path); dir != "." && dir != "" {
			if mkErr := os.MkdirAll(dir, 0o755); mkErr != nil {
				return NewsSourcesFile{}, mkErr
			}
		}
		encoded, encErr := json.MarshalIndent(def, "", "  ")
		if encErr != nil {
			return NewsSourcesFile{}, encErr
		}
		if wrErr := os.WriteFile(path, encoded, 0o644); wrErr != nil {
			return NewsSourcesFile{}, wrErr
		}
		return def, nil
	}
	if err != nil {
		return NewsSourcesFile{}, err
	}

	var parsed NewsSourcesFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		return NewsSourcesFile{}, err
	}
	if parsed.MaxTotal <= 0 {
		parsed.MaxTotal = 6
	}
	return parsed, nil
}

func parseFeedTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC1123Z,
		time.RFC1123,
		time.RFC3339,
		time.RFC3339Nano,
		time.RFC822Z,
		time.RFC822,
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func scoreNewsItem(weight float64, publishedAt time.Time, hasTime bool, now time.Time) float64 {
	if weight <= 0 {
		weight = 1.0
	}
	ageHours := 24.0
	if hasTime {
		ageHours = now.Sub(publishedAt).Hours()
		if ageHours < 0 {
			ageHours = 0
		}
	}
	return weight / (1.0 + ageHours/24.0)
}

func normalizeLink(raw string) string {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return strings.ToLower(raw)
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.ToLower(u.String())
}

func isMuted(title string, muteKeywords []string) bool {
	if len(muteKeywords) == 0 {
		return false
	}
	lower := strings.ToLower(title)
	for _, kw := range muteKeywords {
		kw = strings.TrimSpace(strings.ToLower(kw))
		if kw != "" && strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func rankAndFilterNews(candidates []scoredNewsItem, muteKeywords []string, maxTotal int) []NewsItem {
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})

	seenTitles := make(map[string]struct{}, len(candidates))
	seenLinks := make(map[string]struct{}, len(candidates))
	out := make([]NewsItem, 0, len(candidates))

	for _, c := range candidates {
		if isMuted(c.item.Title, muteKeywords) {
			continue
		}
		normTitle := strings.ToLower(strings.TrimSpace(c.item.Title))
		normLink := normalizeLink(c.item.Link)
		if _, ok := seenTitles[normTitle]; ok {
			continue
		}
		if normLink != "" {
			if _, ok := seenLinks[normLink]; ok {
				continue
			}
			seenLinks[normLink] = struct{}{}
		}
		seenTitles[normTitle] = struct{}{}
		out = append(out, c.item)
		if maxTotal > 0 && len(out) >= maxTotal {
			break
		}
	}
	return out
}

func parseFeedItems(topic string, body []byte, limit int, weight float64, now time.Time) []scoredNewsItem {
	if limit <= 0 {
		limit = 2
	}

	var rss rssFeed
	if err := xml.Unmarshal(body, &rss); err == nil && len(rss.Channel.Items) > 0 {
		n := limit
		if len(rss.Channel.Items) < n {
			n = len(rss.Channel.Items)
		}
		out := make([]scoredNewsItem, 0, n)
		for i := 0; i < n; i++ {
			title := strings.TrimSpace(rss.Channel.Items[i].Title)
			if title != "" {
				pub, ok := parseFeedTime(rss.Channel.Items[i].PubDate)
				out = append(out, scoredNewsItem{
					item: NewsItem{
						Topic: topic,
						Title: title,
						Link:  strings.TrimSpace(rss.Channel.Items[i].Link),
					},
					score: scoreNewsItem(weight, pub, ok, now),
				})
			}
		}
		return out
	}

	var atom atomFeed
	if err := xml.Unmarshal(body, &atom); err == nil && len(atom.Entries) > 0 {
		n := limit
		if len(atom.Entries) < n {
			n = len(atom.Entries)
		}
		out := make([]scoredNewsItem, 0, n)
		for i := 0; i < n; i++ {
			title := strings.TrimSpace(atom.Entries[i].Title)
			if title != "" {
				rawTime := atom.Entries[i].Published
				if rawTime == "" {
					rawTime = atom.Entries[i].Updated
				}
				pub, ok := parseFeedTime(rawTime)
				out = append(out, scoredNewsItem{
					item: NewsItem{
						Topic: topic,
						Title: title,
						Link:  strings.TrimSpace(atom.Entries[i].Link.Href),
					},
					score: scoreNewsItem(weight, pub, ok, now),
				})
			}
		}
		return out
	}

	return nil
}

// RunNewsDigest fetches curated RSS/Atom headlines concurrently from configured sources.
func RunNewsDigest(cfg config.NewsConfig) NewsResult {
	start := time.Now()
	res := NewsResult{}

	if !cfg.Enabled {
		res.Duration = time.Since(start)
		return res
	}

	now := time.Now()
	ttl := defaultNewsCacheTTL
	if cfg.CacheTTLMinutes > 0 {
		ttl = time.Duration(cfg.CacheTTLMinutes) * time.Minute
	}
	if cached, ok := loadCachedNews(cfg.CacheDbPath, ttl, now); ok {
		res.Items = cached
		res.Duration = time.Since(start)
		return res
	}

	sourcesCfg, err := loadOrCreateNewsSources(cfg.SourcesPath)
	if err != nil {
		res.Err = fmt.Errorf("unable to load news config: %w", err)
		res.Duration = time.Since(start)
		return res
	}

	client := &http.Client{Timeout: 6 * time.Second}
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		candidates []scoredNewsItem
	)

	for _, src := range sourcesCfg.Sources {
		if strings.TrimSpace(src.URL) == "" {
			continue
		}
		wg.Add(1)
		go func(s NewsSourceConfig) {
			defer wg.Done()
			resp, err := client.Get(s.URL)
			if err != nil {
				return
			}
			defer resp.Body.Close()

			body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			if err != nil {
				return
			}

			parsed := parseFeedItems(s.Topic, body, s.MaxItems, s.Weight, now)
			if len(parsed) == 0 {
				return
			}

			mu.Lock()
			candidates = append(candidates, parsed...)
			mu.Unlock()
		}(src)
	}

	wg.Wait()
	res.Items = rankAndFilterNews(candidates, sourcesCfg.MuteKeywords, sourcesCfg.MaxTotal)
	saveCachedNews(cfg.CacheDbPath, res.Items, now)
	res.Duration = time.Since(start)
	return res
}
