package boot

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	cadenceNamespace             = `["daemon", "cadence"]`
	monthlyHygieneLastTriggerKey = "monthly_hygiene_last_run_ts"
)

func buildCadenceDSN(dbPath string) string {
	if dbPath == ":memory:" {
		return ":memory:?_pragma=busy_timeout(5000)"
	}
	slashed := filepath.ToSlash(dbPath)
	escaped := strings.ReplaceAll(slashed, "%", "%25")
	escaped = strings.ReplaceAll(escaped, "?", "%3F")
	escaped = strings.ReplaceAll(escaped, "#", "%23")
	return fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", escaped)
}

func openCadenceDB(dbPath string) (*sql.DB, error) {
	if dbPath != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return nil, fmt.Errorf("failed to create db directory: %w", err)
		}
	}
	db, err := sql.Open("sqlite", buildCadenceDSN(dbPath))
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite db: %w", err)
	}
	initSQL := `
	CREATE TABLE IF NOT EXISTS store_items (
		namespace TEXT NOT NULL,
		key TEXT NOT NULL,
		value TEXT NOT NULL,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		PRIMARY KEY (namespace, key)
	);
	CREATE INDEX IF NOT EXISTS idx_store_namespace ON store_items (namespace);
	`
	if _, err := db.Exec(initSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to initialize store_items: %w", err)
	}
	return db, nil
}

func getMonthlySystemCareTimestamp(db *sql.DB) (float64, error) {
	var valStr string
	err := db.QueryRow(
		"SELECT value FROM store_items WHERE namespace = ? AND key = ?",
		cadenceNamespace,
		monthlyHygieneLastTriggerKey,
	).Scan(&valStr)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, nil
		}
		return 0, err
	}
	var item map[string]any
	if err := json.Unmarshal([]byte(valStr), &item); err != nil {
		return 0, fmt.Errorf("failed to unmarshal cadence item: %w", err)
	}
	if ts, ok := item["timestamp"].(float64); ok {
		return ts, nil
	}
	return 0, nil
}

func recordMonthlySystemCareTimestamp(db *sql.DB) error {
	now := time.Now().UTC()
	valBytes, err := json.Marshal(map[string]any{
		"timestamp":   float64(now.Unix()),
		"recorded_at": now.Format(time.RFC3339),
	})
	if err != nil {
		return err
	}
	nowISO := now.Format(time.RFC3339)
	_, err = db.Exec(`
	INSERT INTO store_items (namespace, key, value, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?)
	ON CONFLICT(namespace, key) DO UPDATE SET
		value = excluded.value,
		updated_at = excluded.updated_at
	`, cadenceNamespace, monthlyHygieneLastTriggerKey, string(valBytes), nowISO, nowISO)
	return err
}
