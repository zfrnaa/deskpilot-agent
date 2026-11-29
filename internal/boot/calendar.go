package boot

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"deskpilot/internal/config"
)

type CalendarEvent struct {
	Summary  string
	Start    string
	AllDay   bool
	Location string
}

type CalendarResult struct {
	Events   []CalendarEvent
	Duration time.Duration
	Notice   string
	Err      error
}

type oauthTokenFile struct {
	Token        string `json:"token"`
	RefreshToken string `json:"refresh_token"`
	TokenURI     string `json:"token_uri"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// RunCalendarAgenda fetches today's events from Google Calendar using the
// existing token.json file (with automatic refresh if expired).
func RunCalendarAgenda(cfg config.CalendarConfig) CalendarResult {
	start := time.Now()
	res := CalendarResult{}

	if !cfg.Enabled {
		res.Notice = "Calendar disabled in config"
		res.Duration = time.Since(start)
		return res
	}

	tokPath := cfg.TokenPath
	if tokPath == "" {
		tokPath = "token.json"
	}
	raw, err := os.ReadFile(tokPath)
	if err != nil {
		// Also check parent directory if launched from go-app/
		raw, err = os.ReadFile(filepath.Join("..", tokPath))
		if err != nil {
			res.Notice = "Not connected (token.json not found)"
			res.Duration = time.Since(start)
			return res
		}
	}

	var tok oauthTokenFile
	if err := json.Unmarshal(raw, &tok); err != nil || tok.Token == "" {
		res.Notice = "Invalid token.json"
		res.Duration = time.Since(start)
		return res
	}

	calID := cfg.CalendarID
	if calID == "" {
		calID = "primary"
	}
	maxRes := cfg.MaxResults
	if maxRes <= 0 {
		maxRes = 10
	}

	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	dayEnd := dayStart.Add(24 * time.Hour)

	events, status, err := fetchEvents(tok.Token, calID, dayStart, dayEnd, maxRes)
	if status == http.StatusUnauthorized && tok.RefreshToken != "" && tok.ClientID != "" {
		if newTok, rErr := refreshAccessToken(tok); rErr == nil && newTok != "" {
			events, status, err = fetchEvents(newTok, calID, dayStart, dayEnd, maxRes)
		}
	}

	if err != nil {
		res.Err = err
	} else if status == http.StatusUnauthorized {
		res.Notice = "OAuth token expired — re-auth needed"
	} else {
		res.Events = events
	}
	res.Duration = time.Since(start)
	return res
}

func fetchEvents(accessToken, calID string, dayStart, dayEnd time.Time, maxRes int) ([]CalendarEvent, int, error) {
	u := fmt.Sprintf(
		"https://www.googleapis.com/calendar/v3/calendars/%s/events?timeMin=%s&timeMax=%s&singleEvents=true&orderBy=startTime&maxResults=%d",
		url.PathEscape(calID),
		url.QueryEscape(dayStart.Format(time.RFC3339)),
		url.QueryEscape(dayEnd.Format(time.RFC3339)),
		maxRes,
	)

	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}

	var payload struct {
		Items []struct {
			Summary  string `json:"summary"`
			Location string `json:"location"`
			Start    struct {
				DateTime string `json:"dateTime"`
				Date     string `json:"date"`
			} `json:"start"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, resp.StatusCode, err
	}

	var out []CalendarEvent
	for _, it := range payload.Items {
		ev := CalendarEvent{
			Summary:  strings.TrimSpace(it.Summary),
			Location: strings.TrimSpace(it.Location),
		}
		if ev.Summary == "" {
			ev.Summary = "(No title)"
		}
		if it.Start.DateTime != "" {
			if t, err := time.Parse(time.RFC3339, it.Start.DateTime); err == nil {
				ev.Start = t.Local().Format("15:04")
			} else {
				ev.Start = it.Start.DateTime
			}
		} else {
			ev.AllDay = true
			ev.Start = "All-day"
		}
		out = append(out, ev)
	}
	return out, resp.StatusCode, nil
}

func refreshAccessToken(tok oauthTokenFile) (string, error) {
	tokenURI := tok.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	form := url.Values{
		"client_id":     {tok.ClientID},
		"client_secret": {tok.ClientSecret},
		"refresh_token": {tok.RefreshToken},
		"grant_type":    {"refresh_token"},
	}
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.PostForm(tokenURI, form)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("refresh failed: %d", resp.StatusCode)
	}
	var res struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", err
	}
	return res.AccessToken, nil
}
