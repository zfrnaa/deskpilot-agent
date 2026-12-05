package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"deskpilot/internal/config"
)

type ReadLaterItem struct {
	ID        string
	Title     string
	URL       string
	SourceURL string
	Summary   string
	Priority  string
}

type ReadLaterResult struct {
	Items      []ReadLaterItem
	TodaysPick *ReadLaterItem
	Notice     string
	Duration   time.Duration
	Err        error
}

// HTTPDoer executes HTTP requests and can be mocked in tests.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// RunReadLaterDigest queries Notion's Read-Later database for unread items
// and selects Today's Pick.
func RunReadLaterDigest(ctx context.Context, cfg config.NotionConfig) ReadLaterResult {
	return RunReadLaterDigestWithClient(ctx, cfg, nil)
}

// RunReadLaterDigestWithClient queries Notion's Read-Later database using the provided HTTPDoer.
func RunReadLaterDigestWithClient(ctx context.Context, cfg config.NotionConfig, client HTTPDoer) ReadLaterResult {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	ctx, span := tracer.Start(ctx, "read_later_digest")
	defer span.End()

	res := ReadLaterResult{}
	token := strings.TrimSpace(cfg.Token)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("NOTION_TOKEN"))
	}
	if token == "" {
		token = strings.TrimSpace(os.Getenv("NOTION_API_KEY"))
	}
	dbID := strings.TrimSpace(cfg.ReadLaterDatabaseID)
	if dbID == "" {
		dbID = strings.TrimSpace(os.Getenv("NOTION_READ_LATER_DATABASE_ID"))
	}

	if token == "" || dbID == "" {
		res.Notice = "Notion token or read_later_database_id not configured"
		res.Duration = time.Since(start)
		return res
	}

	reqBody := map[string]any{
		"page_size": 10,
	}
	bodyBytes, _ := json.Marshal(reqBody)

	url := fmt.Sprintf("https://api.notion.com/v1/databases/%s/query", dbID)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(bodyBytes))
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Notion-Version", "2022-06-28")
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		span.RecordError(err)
		return res
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		res.Err = fmt.Errorf("notion API status %d", resp.StatusCode)
		res.Duration = time.Since(start)
		return res
	}

	var payload struct {
		Results []struct {
			ID         string                    `json:"id"`
			URL        string                    `json:"url"`
			Properties map[string]map[string]any `json:"properties"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	for _, page := range payload.Results {
		title := extractNotionTitle(page.Properties)
		if title == "" {
			title = "(Untitled)"
		}
		res.Items = append(res.Items, ReadLaterItem{
			ID:        page.ID,
			Title:     title,
			URL:       page.URL,
			SourceURL: extractNotionURL(page.Properties),
			Summary:   extractNotionSummary(page.Properties),
			Priority:  extractNotionSelect(page.Properties),
		})
	}
	if len(res.Items) > 0 {
		pick := res.Items[0]
		res.TodaysPick = &pick
	}

	res.Duration = time.Since(start)
	span.SetAttributes(attribute.Int("read_later.items_count", len(res.Items)))
	return res
}

func extractNotionTitle(props map[string]map[string]any) string {
	for _, prop := range props {
		if prop["type"] == "title" {
			if arr, ok := prop["title"].([]any); ok && len(arr) > 0 {
				if first, ok := arr[0].(map[string]any); ok {
					if pt, ok := first["plain_text"].(string); ok {
						return strings.TrimSpace(pt)
					}
				}
			}
		}
	}
	return ""
}

func extractNotionURL(props map[string]map[string]any) string {
	for _, prop := range props {
		if prop["type"] == "url" {
			if u, ok := prop["url"].(string); ok && strings.TrimSpace(u) != "" {
				return strings.TrimSpace(u)
			}
		}
	}
	return ""
}

func extractNotionSummary(props map[string]map[string]any) string {
	for _, prop := range props {
		if prop["type"] == "rich_text" {
			if arr, ok := prop["rich_text"].([]any); ok && len(arr) > 0 {
				var parts []string
				for _, item := range arr {
					if m, ok := item.(map[string]any); ok {
						if pt, ok := m["plain_text"].(string); ok && strings.TrimSpace(pt) != "" {
							parts = append(parts, strings.TrimSpace(pt))
						}
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, " ")
				}
			}
		}
	}
	return ""
}

func extractNotionSelect(props map[string]map[string]any) string {
	for _, prop := range props {
		if prop["type"] == "select" {
			if sel, ok := prop["select"].(map[string]any); ok {
				if name, ok := sel["name"].(string); ok && strings.TrimSpace(name) != "" {
					return strings.TrimSpace(name)
				}
			}
		}
	}
	return ""
}
