// Package config loads and validates process configuration from environment
// variables. It performs no I/O and has no global state.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/contact"
)

const (
	// DefaultLLMModel is the low-cost Gemini Flash-Lite model selected for this
	// project. Override with LLM_MODEL.
	DefaultLLMModel = "gemini-3.5-flash-lite"

	// DefaultUserAgentContact is deliberately a placeholder; startup rejects it
	// so an operator must supply real contact information for upstream requests.
	DefaultUserAgentContact = "your-email@example.com"
)

// Config is the fully validated process configuration.
type Config struct {
	Env    string
	Addr   string
	LogLvl slog.Level

	DatabaseURL string
	RedisURL    string
	AutoMigrate bool

	ChesscomBaseURL   string
	ChesscomUserAgent string

	GeminiAPIKey string
	LLMModel     string
	LLMBaseURL   string
	// LLMDailyCap limits logical LLM completions per UTC day. A completion may
	// retry inside the client; those attempts share the completion's unit.
	LLMDailyCap int
	LLMTimeout  time.Duration

	CORSOrigins []string

	AnalysisWindowMonths int
	AnalysisMaxGames     int
	AnalysisTimeClass    string

	CacheTTL        time.Duration
	StaleAfter      time.Duration
	RefreshCooldown time.Duration

	RateLimitPerMinute       int
	RateLimitStrictPerMinute int
	RateLimitChatPerMinute   int

	JobPollInterval      time.Duration
	JobVisibilityTimeout time.Duration
	JobMaxAttempts       int
	WorkerConcurrency    int
}

// LLMReady reports whether an LLM client may be constructed. A positive daily
// cap requires shared budget storage; without it provider calls would be
// unmetered. A zero cap means unlimited and needs no budget storage.
func (c Config) LLMReady(capStorage bool) bool {
	if c.GeminiAPIKey == "" {
		return false
	}
	return c.LLMDailyCap == 0 || capStorage
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	cfg := Config{
		Env:    env("APP_ENV", "development"),
		Addr:   env("HTTP_ADDR", ":8080"),
		LogLvl: parseLevel(env("LOG_LEVEL", "info")),

		DatabaseURL: env("DATABASE_URL", ""),
		RedisURL:    env("REDIS_URL", "redis://localhost:6379/0"),
		AutoMigrate: boolEnv("AUTO_MIGRATE", true),

		ChesscomBaseURL:   env("CHESSCOM_BASE_URL", "https://api.chess.com/pub"),
		ChesscomUserAgent: strings.TrimSpace(env("CHESSCOM_USER_AGENT", "")),

		GeminiAPIKey: strings.TrimSpace(env("GEMINI_API_KEY", "")),
		LLMModel:     env("LLM_MODEL", DefaultLLMModel),
		LLMBaseURL:   env("LLM_BASE_URL", "https://generativelanguage.googleapis.com"),
		LLMDailyCap:  intEnv("LLM_DAILY_CAP", 100),
		LLMTimeout:   durationEnv("LLM_TIMEOUT", 60*time.Second),

		CORSOrigins: splitCSV(env("CORS_ORIGINS", "http://localhost:3000")),

		AnalysisWindowMonths: intEnv("ANALYSIS_WINDOW_MONTHS", 12),
		AnalysisMaxGames:     intEnv("ANALYSIS_MAX_GAMES", 3000),
		AnalysisTimeClass:    strings.ToLower(strings.TrimSpace(env("ANALYSIS_TIME_CLASS", ""))),

		CacheTTL:        durationEnv("ANALYSIS_CACHE_TTL", 6*time.Hour),
		StaleAfter:      durationEnv("ANALYSIS_STALE_AFTER", 24*time.Hour),
		RefreshCooldown: durationEnv("REFRESH_COOLDOWN", time.Hour),

		RateLimitPerMinute:       intEnv("RATE_LIMIT_PER_MINUTE", 120),
		RateLimitStrictPerMinute: intEnv("RATE_LIMIT_STRICT_PER_MINUTE", 10),
		RateLimitChatPerMinute:   intEnv("RATE_LIMIT_CHAT_PER_MINUTE", 20),

		JobPollInterval:      durationEnv("JOB_POLL_INTERVAL", time.Second),
		JobVisibilityTimeout: durationEnv("JOB_VISIBILITY_TIMEOUT", 2*time.Minute),
		JobMaxAttempts:       intEnv("JOB_MAX_ATTEMPTS", 3),
		WorkerConcurrency:    intEnv("WORKER_CONCURRENCY", 1),
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate returns a clear error for missing or unsafe configuration.
func (c Config) Validate() error {
	var problems []error
	if strings.TrimSpace(c.DatabaseURL) == "" {
		problems = append(problems, errors.New("DATABASE_URL is required"))
	} else if _, err := url.Parse(c.DatabaseURL); err != nil {
		problems = append(problems, fmt.Errorf("DATABASE_URL: %w", err))
	}
	if c.RedisURL == "" {
		problems = append(problems, errors.New("REDIS_URL is required"))
	}
	if strings.TrimSpace(c.ChesscomBaseURL) == "" {
		problems = append(problems, errors.New("CHESSCOM_BASE_URL is required"))
	}
	if err := validateUserAgent(c.ChesscomUserAgent); err != nil {
		problems = append(problems, err)
	}
	if c.LLMModel == "" {
		problems = append(problems, errors.New("LLM_MODEL must not be empty"))
	}
	if parsed, err := url.Parse(c.LLMBaseURL); err != nil {
		problems = append(problems, fmt.Errorf("LLM_BASE_URL: %w", err))
	} else {
		switch {
		case parsed.Scheme != "http" && parsed.Scheme != "https":
			problems = append(problems, errors.New("LLM_BASE_URL must be an http or https URL"))
		case parsed.Hostname() == "":
			problems = append(problems, errors.New("LLM_BASE_URL must include a host"))
		case parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()):
			// The API key travels in this request; plain HTTP to a remote host
			// would expose it. Loopback is allowed for local fakes and tests.
			problems = append(problems, errors.New("LLM_BASE_URL must use https unless the host is loopback"))
		}
	}
	if c.LLMDailyCap < 0 {
		problems = append(problems, errors.New("LLM_DAILY_CAP must be >= 0"))
	}
	if c.LLMTimeout <= 0 {
		problems = append(problems, errors.New("LLM_TIMEOUT must be positive"))
	}
	if c.AnalysisWindowMonths < 1 || c.AnalysisWindowMonths > 24 {
		problems = append(problems, errors.New("ANALYSIS_WINDOW_MONTHS must be between 1 and 24"))
	}
	if c.AnalysisMaxGames < 1 {
		problems = append(problems, errors.New("ANALYSIS_MAX_GAMES must be positive"))
	}
	switch c.AnalysisTimeClass {
	case "", "bullet", "blitz", "rapid", "daily":
	default:
		problems = append(problems, fmt.Errorf("ANALYSIS_TIME_CLASS %q must be bullet, blitz, rapid, daily or empty", c.AnalysisTimeClass))
	}
	if c.JobVisibilityTimeout <= 0 {
		problems = append(problems, errors.New("JOB_VISIBILITY_TIMEOUT must be positive"))
	}
	if c.RateLimitPerMinute < 1 {
		problems = append(problems, errors.New("RATE_LIMIT_PER_MINUTE must be positive"))
	}
	if c.RateLimitStrictPerMinute < 1 {
		problems = append(problems, errors.New("RATE_LIMIT_STRICT_PER_MINUTE must be positive"))
	}
	if c.RateLimitChatPerMinute < 1 {
		problems = append(problems, errors.New("RATE_LIMIT_CHAT_PER_MINUTE must be positive"))
	}
	if c.CacheTTL <= 0 {
		problems = append(problems, errors.New("ANALYSIS_CACHE_TTL must be positive"))
	}
	if c.StaleAfter <= 0 {
		problems = append(problems, errors.New("ANALYSIS_STALE_AFTER must be positive"))
	}
	if c.RefreshCooldown <= 0 {
		problems = append(problems, errors.New("REFRESH_COOLDOWN must be positive"))
	}
	if c.JobMaxAttempts < 1 {
		problems = append(problems, errors.New("JOB_MAX_ATTEMPTS must be positive"))
	}
	if c.WorkerConcurrency < 1 {
		problems = append(problems, errors.New("WORKER_CONCURRENCY must be positive"))
	}
	if len(c.CORSOrigins) == 0 {
		problems = append(problems, errors.New("CORS_ORIGINS must contain at least one origin"))
	}
	return errors.Join(problems...)
}

func validateUserAgent(ua string) error {
	if err := contact.ValidateUserAgent(ua); err != nil {
		return err
	}
	low := strings.ToLower(ua)
	for _, placeholder := range []string{DefaultUserAgentContact, "your-email@example.com", "you@example.com", "example.com>"} {
		if strings.Contains(low, strings.ToLower(placeholder)) {
			return fmt.Errorf("CHESSCOM_USER_AGENT still contains placeholder %q; set a real contact", placeholder)
		}
	}
	return nil
}

func env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func intEnv(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return n
}

func boolEnv(key string, fallback bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return b
}

func durationEnv(key string, fallback time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return fallback
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return fallback
	}
	return d
}

func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
