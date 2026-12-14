package boot

import (
	"database/sql"
	"encoding/json"
	"time"
)

const defaultNewsCacheTTL = 30 * time.Minute

func ensureNewsCacheTable(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS news_cache (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			payload TEXT NOT NULL,
			fetched_at INTEGER NOT NULL
		)
	`)
	return err
}

func loadCachedNews(dbPath string, ttl time.Duration, now time.Time) ([]NewsItem, bool) {
	if dbPath == "" || ttl <= 0 {
		return nil, false
	}
	db, err := sql.Open("sqlite", buildCadenceDSN(dbPath))
	if err != nil {
		return nil, false
	}
	defer db.Close()

	if err := ensureNewsCacheTable(db); err != nil {
		return nil, false
	}

	var payload string
	var fetchedAt int64
	err = db.QueryRow(`SELECT payload, fetched_at FROM news_cache WHERE id = 1`).Scan(&payload, &fetchedAt)
	if err != nil {
		return nil, false
	}
	if now.Sub(time.Unix(fetchedAt, 0)) > ttl {
		return nil, false
	}

	var items []NewsItem
	if err := json.Unmarshal([]byte(payload), &items); err != nil || len(items) == 0 {
		return nil, false
	}
	return items, true
}

func saveCachedNews(dbPath string, items []NewsItem, now time.Time) {
	if dbPath == "" || len(items) == 0 {
		return
	}
	db, err := sql.Open("sqlite", buildCadenceDSN(dbPath))
	if err != nil {
		return
	}
	defer db.Close()

	if err := ensureNewsCacheTable(db); err != nil {
		return
	}

	payload, err := json.Marshal(items)
	if err != nil {
		return
	}

	_, _ = db.Exec(
		`INSERT INTO news_cache (id, payload, fetched_at) VALUES (1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET payload = excluded.payload, fetched_at = excluded.fetched_at`,
		string(payload),
		now.Unix(),
	)
}
