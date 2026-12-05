package agents

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"

	"deskpilot/internal/config"
)

type ScreenshotItem struct {
	OriginalName string
	Category     string
	SemanticName string
	Moved        bool
}

type ScreenshotResult struct {
	Directory  string
	TotalFound int
	Organized  int
	Items      []ScreenshotItem
	Provider   string
	DryRun     bool
	Duration   time.Duration
	Err        error
}

var validImgExts = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".webp": "image/webp",
}

var nonSlugRe = regexp.MustCompile(`[^a-z0-9-]+`)

// RunScreenshotSorter scans top-level screenshots, classifies them via Gemini Vision
// (or local heuristic fallback if no API key), and organizes them into semantic folders.
func RunScreenshotSorter(ctx context.Context, cfg config.ScreenshotsConfig, dryRun bool) ScreenshotResult {
	start := time.Now()
	tracer := otel.Tracer("deskpilot.agents")
	ctx, span := tracer.Start(ctx, "smart_screenshot_sorter")
	defer span.End()

	rawDir := cfg.Directory
	if rawDir == "" {
		rawDir = "~/Pictures/Screenshots"
	}
	dir := resolveDir(rawDir)
	res := ScreenshotResult{
		Directory: dir,
		DryRun:    dryRun,
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		span.RecordError(err)
		return res
	}

	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		apiKey = os.Getenv("GOOGLE_API_KEY")
	}
	if apiKey != "" {
		res.Provider = "gemini-3.8-flash"
	} else {
		res.Provider = "local-heuristic"
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		ext := strings.ToLower(filepath.Ext(name))
		mimeType, ok := validImgExts[ext]
		if !ok {
			continue
		}

		res.TotalFound++
		srcPath := filepath.Join(dir, name)
		cat, slug := "Misc", sanitizeSlug(strings.TrimSuffix(name, ext))

		if apiKey != "" && res.TotalFound <= 10 {
			if c, s, err := classifyWithGemini(ctx, apiKey, srcPath, mimeType); err == nil {
				cat, slug = c, s
			}
		}

		item := ScreenshotItem{
			OriginalName: name,
			Category:     cat,
			SemanticName: slug + ext,
		}

		if !dryRun {
			destDir := filepath.Join(dir, cat)
			if err := os.MkdirAll(destDir, 0o755); err == nil {
				dstPath := filepath.Join(destDir, item.SemanticName)
				if err := os.Rename(srcPath, dstPath); err == nil {
					item.Moved = true
					res.Organized++
				}
			}
		}
		res.Items = append(res.Items, item)
	}

	res.Duration = time.Since(start)
	span.SetAttributes(
		attribute.String("screenshots.provider", res.Provider),
		attribute.Bool("screenshots.dry_run", dryRun),
		attribute.Int("screenshots.total_found", res.TotalFound),
		attribute.Int("screenshots.organized", res.Organized),
	)
	return res
}

func classifyWithGemini(ctx context.Context, apiKey, filePath, mimeType string) (string, string, error) {
	return classifyWithGeminiWithClient(ctx, apiKey, filePath, mimeType, nil)
}

func classifyWithGeminiWithClient(ctx context.Context, apiKey, filePath, mimeType string, client HTTPDoer) (string, string, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	imgBytes, err := os.ReadFile(filePath)
	if err != nil {
		return "", "", err
	}
	b64 := base64.StdEncoding.EncodeToString(imgBytes)

	payload := map[string]any{
		"contents": []map[string]any{
			{
				"parts": []map[string]any{
					{
						"text": `Classify this screenshot into one category: WorkNote, Diagram, Research, Receipt, Reference, or Misc. Also give a short kebab-case filename slug (3-5 words, no extension). Reply ONLY as JSON: {"category":"...","slug":"..."}`,
					},
					{
						"inline_data": map[string]any{
							"mime_type": mimeType,
							"data":      b64,
						},
					},
				},
			},
		},
	}

	body, _ := json.Marshal(payload)
	url := fmt.Sprintf("https://generativelanguage.googleapis.com/v1beta/models/gemini-3.8-flash:generateContent?key=%s", apiKey)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", "", err
	}
	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return "", "", fmt.Errorf("empty gemini response")
	}

	raw := strings.TrimSpace(out.Candidates[0].Content.Parts[0].Text)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	raw = strings.TrimSpace(raw)

	var parsed struct {
		Category string `json:"category"`
		Slug     string `json:"slug"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return "", "", err
	}
	if parsed.Category == "" {
		parsed.Category = "Misc"
	}
	return parsed.Category, sanitizeSlug(parsed.Slug), nil
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.ReplaceAll(s, "_", "-")
	s = nonSlugRe.ReplaceAllString(s, "")
	s = strings.Trim(s, "-")
	if s == "" {
		return "screenshot"
	}
	if len(s) > 48 {
		s = s[:48]
	}
	return s
}
