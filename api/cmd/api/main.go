// Command api serves the Chess Profile Analyzer REST API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/httpapi"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/llm"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/logging"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	log := logging.New(cfg.LogLvl)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.AutoMigrate {
		if err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
			return fmt.Errorf("migrate database: %w", err)
		}
		log.Info("database migrations applied")
	}

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	// Keep the cache, limiter and cooldowns wired even when Redis is down: the
	// cache fails open to Postgres, while strict routes (analyze, refresh,
	// chat) fail closed rather than run unmetered. A startup ping is only a
	// health signal.
	opts := make([]httpapi.Option, 0, 4)
	redis, err := cache.OpenRedis(cfg.RedisURL)
	if err != nil {
		// Without a limiter the strict cost routes could run unmetered, so a
		// malformed Redis URL is a startup error rather than a degraded mode.
		return fmt.Errorf("configure redis: %w", err)
	}
	defer func() { _ = redis.Close() }()
	if err := redis.Ping(ctx); err != nil {
		log.Warn("redis unreachable at startup; strict routes will fail closed", slog.Any("error", err))
	}
	opts = append(opts,
		httpapi.WithAnalysisCache(cache.NewAnalyses(redis, cfg.CacheTTL)),
		httpapi.WithRateLimiter(cache.NewLimiter(redis, time.Minute)),
		httpapi.WithCooldowns(cache.NewCooldowns(redis)),
		httpapi.WithDailyCap(cache.NewDailyCap(redis, cfg.LLMDailyCap)),
	)
	if cfg.GeminiAPIKey != "" && !cfg.LLMReady(redis != nil) {
		log.Warn("llm disabled: a positive LLM_DAILY_CAP requires Redis")
	} else if llmClient := newLLMClient(cfg, log); llmClient != nil {
		opts = append(opts, httpapi.WithLLM(llmClient))
	}

	client, err := chesscom.New(chesscom.Config{
		BaseURL:   cfg.ChesscomBaseURL,
		UserAgent: cfg.ChesscomUserAgent,
		Cache:     cache.NewUpstream(st),
		Limiter:   chesscom.NewLimiter(),
		Log:       log,
	})
	if err != nil {
		return fmt.Errorf("create chess.com client: %w", err)
	}
	opts = append(opts, httpapi.WithUpstream(client))

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.New(cfg, log, st, opts...).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", slog.String("addr", cfg.Addr))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		log.Info("shutting down api")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}

// newLLMClient returns nil when no key is configured. Coach chat is then
// disabled with a friendly 503, while analysis keeps deterministic insights.
func newLLMClient(cfg config.Config, log *slog.Logger) httpapi.Streamer {
	if cfg.GeminiAPIKey == "" {
		log.Info("GEMINI_API_KEY not set; coach chat disabled and insights use templates")
		return nil
	}
	client, err := llm.NewGemini(llm.GeminiConfig{
		APIKey:    cfg.GeminiAPIKey,
		Model:     cfg.LLMModel,
		BaseURL:   cfg.LLMBaseURL,
		UserAgent: cfg.ChesscomUserAgent,
		Timeout:   cfg.LLMTimeout,
		Log:       log,
	})
	if err != nil {
		log.Warn("gemini client disabled", slog.Any("error", err))
		return nil
	}
	log.Info("gemini client configured", slog.String("model", cfg.LLMModel))
	return client
}
