package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func setValidEnv(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db?sslmode=disable")
	t.Setenv("REDIS_URL", "redis://localhost:6379/0")
	t.Setenv("CHESSCOM_USER_AGENT", "chesstalk/0.1 (contact: dev@real-domain.test)")
	t.Setenv("CORS_ORIGINS", "http://localhost:3000, https://example.test")
	t.Setenv("HTTP_ADDR", ":8080")
	t.Setenv("LOG_LEVEL", "info")
	t.Setenv("ANALYSIS_WINDOW_MONTHS", "12")
	t.Setenv("ANALYSIS_MAX_GAMES", "3000")
	t.Setenv("ANALYSIS_TIME_CLASS", "")
	t.Setenv("LLM_MODEL", "gemini-2.5-flash")
}

func TestLoadDefaults(t *testing.T) {
	setValidEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q, want :8080", cfg.Addr)
	}
	if cfg.AnalysisWindowMonths != 12 || cfg.AnalysisMaxGames != 3000 {
		t.Errorf("window defaults = %d/%d", cfg.AnalysisWindowMonths, cfg.AnalysisMaxGames)
	}
	if cfg.LogLvl != slog.LevelInfo {
		t.Errorf("LogLvl = %v, want info", cfg.LogLvl)
	}
	if got := len(cfg.CORSOrigins); got != 2 {
		t.Errorf("CORS origins = %d, want 2", got)
	}
}

func TestLoadRejectsPlaceholderUserAgent(t *testing.T) {
	setValidEnv(t)
	t.Setenv("CHESSCOM_USER_AGENT", "chesstalk/0.1 (contact: your-email@example.com)")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "placeholder") {
		t.Fatalf("Load() error = %v, want placeholder error", err)
	}
}

func TestLoadRejectsMissingContact(t *testing.T) {
	setValidEnv(t)
	t.Setenv("CHESSCOM_USER_AGENT", "chesstalk/0.1")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "contact") {
		t.Fatalf("Load() error = %v, want contact error", err)
	}
}

func TestLoadRejectsContactKeywordWithoutAddress(t *testing.T) {
	setValidEnv(t)
	t.Setenv("CHESSCOM_USER_AGENT", "chesstalk/0.1 (contact)")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "email or URL") {
		t.Fatalf("Load() error = %v, want contact address error", err)
	}
}

func TestLoadRejectsBadWindow(t *testing.T) {
	setValidEnv(t)
	t.Setenv("ANALYSIS_WINDOW_MONTHS", "99")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "ANALYSIS_WINDOW_MONTHS") {
		t.Fatalf("Load() error = %v, want window error", err)
	}
}

func TestLoadValidatesLLMBaseURL(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want string
	}{
		{"empty host", "https:///v1", "host"},
		{"empty hostname", "https://:443", "host"},
		{"remote http", "http://example.com", "https"},
		{"bad scheme", "ftp://example.com", "http or https"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setValidEnv(t)
			t.Setenv("LLM_BASE_URL", tc.url)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load() error = %v, want %q", err, tc.want)
			}
		})
	}

	setValidEnv(t)
	t.Setenv("LLM_BASE_URL", "http://127.0.0.1:9999")
	if _, err := Load(); err != nil {
		t.Fatalf("loopback base URL rejected: %v", err)
	}
}

func TestLLMReadyRequiresBudgetStorageWhenCapped(t *testing.T) {
	cfg := Config{GeminiAPIKey: "key"}
	if !cfg.LLMReady(false) {
		t.Error("unlimited key was disabled without budget storage")
	}
	cfg.LLMDailyCap = 100
	if cfg.LLMReady(false) {
		t.Error("capped key was enabled without budget storage")
	}
	if !cfg.LLMReady(true) {
		t.Error("capped key was disabled with budget storage")
	}
	cfg.GeminiAPIKey = ""
	if cfg.LLMReady(true) {
		t.Error("missing key was enabled")
	}
}

func TestDurationFallback(t *testing.T) {
	t.Setenv("X_DURATION", "not-a-duration")
	if got := durationEnv("X_DURATION", 3*time.Second); got != 3*time.Second {
		t.Errorf("durationEnv fallback = %v", got)
	}
}
