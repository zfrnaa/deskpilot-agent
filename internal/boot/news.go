package boot

import (
	"encoding/xml"
	"net/http"
	"strings"
	"sync"
	"time"

	"deskpilot/internal/config"
)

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

type rssFeed struct {
	Channel struct {
		Items []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
		} `xml:"item"`
	} `xml:"channel"`
}

var defaultFeeds = []struct {
	Topic string
	URL   string
}{
	{Topic: "Tech", URL: "https://news.google.com/rss/search?q=technology+AI+when:1d&hl=en-US&gl=US&ceid=US:en"},
	{Topic: "Malaysia", URL: "https://news.google.com/rss/search?q=Malaysia+when:1d&hl=en-MY&gl=MY&ceid=MY:en"},
	{Topic: "Music", URL: "https://news.google.com/rss/search?q=K-Pop+OR+concerts+when:2d&hl=en-US&gl=US&ceid=US:en"},
}

// RunNewsDigest fetches curated RSS headlines concurrently.
func RunNewsDigest(cfg config.NewsConfig) NewsResult {
	start := time.Now()
	res := NewsResult{}

	if !cfg.Enabled {
		res.Duration = time.Since(start)
		return res
	}

	client := &http.Client{Timeout: 6 * time.Second}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		items []NewsItem
	)

	for _, f := range defaultFeeds {
		wg.Add(1)
		go func(topic, url string) {
			defer wg.Done()
			resp, err := client.Get(url)
			if err != nil {
				return
			}
			defer resp.Body.Close()

			var feed rssFeed
			if err := xml.NewDecoder(resp.Body).Decode(&feed); err != nil {
				return
			}

			limit := 2
			if len(feed.Channel.Items) < limit {
				limit = len(feed.Channel.Items)
			}
			mu.Lock()
			for i := 0; i < limit; i++ {
				title := strings.TrimSpace(feed.Channel.Items[i].Title)
				if title != "" {
					items = append(items, NewsItem{
						Topic: topic,
						Title: title,
						Link:  feed.Channel.Items[i].Link,
					})
				}
			}
			mu.Unlock()
		}(f.Topic, f.URL)
	}

	wg.Wait()
	res.Items = items
	res.Duration = time.Since(start)
	return res
}
