// Command worker runs asynchronous analysis jobs from the Postgres queue. It
// also hosts maintenance subcommands such as reanalyze.
package main

import (
	"context"
	"flag"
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
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "reanalyze":
			return runReanalyze(os.Args[2:])
		default:
			return fmt.Errorf("unknown subcommand %q (try: reanalyze)", os.Args[1])
		}
	}
	return runWorker()
}

func runWorker() error {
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
	cacheWriter := openAnalysisCache(ctx, cfg, log)
	pipeline := jobs.NewPipeline(cfg, st, client, scorer, log, nil, cacheWriter)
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

func runReanalyze(args []string) error {
	flags := flag.NewFlagSet("reanalyze", flag.ContinueOnError)
	username := flags.String("username", "", "only rescore this username")
	force := flags.Bool("force", false, "rescore even when versions already match")
	dryRun := flags.Bool("dry-run", false, "report what would be rescored without writing")
	if err := flags.Parse(args); err != nil {
		return err
	}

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
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		return fmt.Errorf("create scorer: %w", err)
	}
	reanalyzer := jobs.NewReanalyzer(st, scorer, log, openAnalysisCache(ctx, cfg, log), nil)
	summary, err := reanalyzer.Run(ctx, jobs.ReanalyzeOptions{
		Username: *username,
		Force:    *force,
		DryRun:   *dryRun,
	})
	if err != nil {
		return err
	}
	fmt.Printf("reanalyze: players=%d rescored=%d current=%d stale=%d no_facts=%d failed=%d dry_run=%v elapsed=%dms\n",
		summary.Players, summary.Rescored, summary.Current, summary.Stale,
		summary.NoFacts, summary.Failed, summary.DryRun, summary.ElapsedMS)
	if summary.Failed > 0 {
		return fmt.Errorf("%d player(s) failed; see logs", summary.Failed)
	}
	return nil
}

// openAnalysisCache returns a cache writer. A startup ping failure is only a
// warning: the writer stays wired so a later Redis recovery does not require a
// worker restart. Writes fail open with a logged warning while Redis is down.
func openAnalysisCache(ctx context.Context, cfg config.Config, log *slog.Logger) jobs.AnalysisCacheWriter {
	r, err := cache.OpenRedis(cfg.RedisURL)
	if err != nil {
		log.WarnContext(ctx, "redis url invalid; analysis cache disabled", slog.Any("error", err))
		return nil
	}
	if err := r.Ping(ctx); err != nil {
		log.WarnContext(ctx, "redis unreachable at startup; will retry writes on each job", slog.Any("error", err))
	}
	return cache.NewAnalyses(r, cfg.CacheTTL)
}
