package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// LoadDotEnv loads KEY=VALUE pairs from .env (in cwd or parent dir) into the
// process environment without overwriting already-set environment variables.
func LoadDotEnv() {
	for _, p := range []string{".env", filepath.Join("..", ".env")} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, v, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			v = strings.Trim(v, `"'`)
			if k != "" && os.Getenv(k) == "" {
				_ = os.Setenv(k, v)
			}
		}
		f.Close()
		return
	}
}

type Config struct {
	TempCleaner TempCleanerConfig `yaml:"temp_cleaner"`
	Storage     StorageConfig     `yaml:"storage"`
	Calendar    CalendarConfig    `yaml:"calendar"`
	Screenshots ScreenshotsConfig `yaml:"screenshots"`
	Downloads   DownloadsConfig   `yaml:"downloads"`
	Notion      NotionConfig      `yaml:"notion"`
	Ollama      OllamaConfig      `yaml:"ollama"`
	Winget      WingetConfig      `yaml:"winget"`
	News        NewsConfig        `yaml:"news"`
	Voice       VoiceConfig       `yaml:"voice"`
}

type StorageConfig struct {
	Enabled bool   `yaml:"enabled"`
	DbPath  string `yaml:"db_path"`
}

type ScreenshotsConfig struct {
	Enabled           bool   `yaml:"enabled"`
	Directory         string `yaml:"directory"`
	DeleteSyncedLocal bool   `yaml:"delete_synced_local"`
}

type NotionConfig struct {
	Enabled             bool   `yaml:"enabled"`
	Token               string `yaml:"token"`
	ReadLaterDatabaseID string `yaml:"read_later_database_id"`
}

type OllamaConfig struct {
	Model string `yaml:"model"`
	URL   string `yaml:"url"`
}

type CalendarConfig struct {
	Enabled    bool   `yaml:"enabled"`
	TokenPath  string `yaml:"token_path"`
	CalendarID string `yaml:"calendar_id"`
	MaxResults int    `yaml:"max_results"`
}

type DownloadsConfig struct {
	Enabled   bool   `yaml:"enabled"`
	Directory string `yaml:"directory"`
	StaleDays int    `yaml:"stale_days"`
}

type TempCleanerConfig struct {
	Enabled     bool    `yaml:"enabled"`
	MaxAgeHours float64 `yaml:"max_age_hours"`
	TempPath    string  `yaml:"temp_path"`
}

type WingetConfig struct {
	Enabled        bool     `yaml:"enabled"`
	TimeoutSecs    int      `yaml:"timeout_secs"`
	IgnorePackages []string `yaml:"ignore_packages"`
}

type NewsConfig struct {
	Enabled         bool   `yaml:"enabled"`
	SourcesPath     string `yaml:"sources_path"`
	CacheDbPath     string `yaml:"cache_db_path"`
	CacheTTLMinutes int    `yaml:"cache_ttl_minutes"`
}

type VoiceConfig struct {
	Enabled   bool    `yaml:"enabled"`
	PiperPath string  `yaml:"piper_path"`
	ModelPath string  `yaml:"model_path"`
	Voice     string  `yaml:"voice"`
	Speed     float64 `yaml:"speed"`
	Lang      string  `yaml:"lang"`
}

func Default() *Config {
	return &Config{
		TempCleaner: TempCleanerConfig{
			Enabled:     true,
			MaxAgeHours: 24,
		},
		Storage: StorageConfig{
			Enabled: true,
			DbPath:  defaultStoragePath(),
		},
		Winget: WingetConfig{
			Enabled:        true,
			TimeoutSecs:    15,
			IgnorePackages: []string{"AdvancedSystemCare", "RevoUninstallerPro", "DriverBooster"},
		},
		News: NewsConfig{
			Enabled: true,
		},
		Voice: VoiceConfig{
			Enabled:   true,
			PiperPath: "piper.exe",
			Speed:     1.0,
		},
	}
}

func defaultStoragePath() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".deskpilot", "storage.db")
	}
	return "storage.db"
}

func expandHomePath(p string) string {
	if p == "" {
		return defaultStoragePath()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

// Load searches for config.yaml in the current directory or parent directory.
func Load(explicitPath string) (*Config, string, error) {
	cfg := Default()

	candidates := []string{}
	if explicitPath != "" {
		candidates = append(candidates, explicitPath)
	} else {
		candidates = append(candidates, "config.yaml", filepath.Join("..", "config.yaml"))
	}

	for _, p := range candidates {
		data, err := os.ReadFile(p)
		if err == nil {
			if err := yaml.Unmarshal(data, cfg); err != nil {
				return cfg, p, err
			}
			if cfg.Winget.TimeoutSecs <= 0 {
				cfg.Winget.TimeoutSecs = 15
			}
			if cfg.TempCleaner.MaxAgeHours <= 0 {
				cfg.TempCleaner.MaxAgeHours = 24
			}
			if cfg.Voice.PiperPath == "" {
				cfg.Voice.PiperPath = "piper.exe"
			}
			cfg.Storage.DbPath = expandHomePath(cfg.Storage.DbPath)
			return cfg, p, nil
		}
	}

	return cfg, "(defaults)", nil
}
