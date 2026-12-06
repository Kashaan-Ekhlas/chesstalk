// Command worker runs asynchronous analysis jobs from the Postgres queue.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/jobs"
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
	}
	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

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
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		return fmt.Errorf("create scorer: %w", err)
	}
	pipeline := jobs.NewPipeline(cfg, st, client, scorer, log, nil)
	worker := jobs.NewWorker(cfg, st, map[string]jobs.Handler{
		jobs.KindAnalyze: jobs.NewAnalyzeHandler(pipeline),
	}, log)

	log.Info("worker started",
		slog.String("worker_id", worker.ID()),
		slog.Int("concurrency", cfg.WorkerConcurrency),
		slog.Duration("poll", cfg.JobPollInterval))
	if err := worker.Run(ctx); err != nil {
		return fmt.Errorf("run worker: %w", err)
	}
	log.Info("worker stopped")
	return nil
}
