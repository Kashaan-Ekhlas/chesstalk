package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// ReanalyzeRepository is the storage subset needed to rescore stored facts.
type ReanalyzeRepository interface {
	DistinctPlayerIDs(ctx context.Context) ([]int64, error)
	GetPlayerByID(ctx context.Context, id int64) (store.Player, error)
	LatestAnalysis(ctx context.Context, playerID int64) (store.AnalysisRecord, error)
	ListFacts(ctx context.Context, playerID int64, timeClass string) ([]analysis.Fact, error)
	InsertAnalysis(ctx context.Context, in store.AnalysisInput) (store.AnalysisRecord, error)
}

// ReanalyzeOptions filters and controls a rescoring pass.
type ReanalyzeOptions struct {
	Username string
	Force    bool
	DryRun   bool
}

// ReanalyzeSummary reports what a pass did.
type ReanalyzeSummary struct {
	Players   int
	Rescored  int
	Current   int
	Stale     int
	NoFacts   int
	Failed    int
	DryRun    bool
	ElapsedMS int64
}

// Reanalyzer recomputes stored analyses from persisted game facts when the
// scoring rules change. It never contacts Chess.com.
type Reanalyzer struct {
	repo   ReanalyzeRepository
	scorer *analysis.Scorer
	cache  AnalysisCacheWriter
	log    *slog.Logger
	now    func() time.Time
}

// NewReanalyzer wires a rescoring pass.
func NewReanalyzer(repo ReanalyzeRepository, scorer *analysis.Scorer, log *slog.Logger,
	writer AnalysisCacheWriter, now func() time.Time) *Reanalyzer {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	return &Reanalyzer{repo: repo, scorer: scorer, cache: writer, log: log, now: now}
}

// Run rescoring every matching player. A player is skipped when the stored
// extraction is older than the current feature version, because that needs a
// refetch rather than a rescore.
func (r *Reanalyzer) Run(ctx context.Context, opts ReanalyzeOptions) (ReanalyzeSummary, error) {
	started := r.now()
	summary := ReanalyzeSummary{DryRun: opts.DryRun}
	ids, err := r.repo.DistinctPlayerIDs(ctx)
	if err != nil {
		return summary, fmt.Errorf("list players: %w", err)
	}
	summary.Players = len(ids)

	for _, playerID := range ids {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		player, err := r.repo.GetPlayerByID(ctx, playerID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			return summary, fmt.Errorf("load player %d: %w", playerID, err)
		}
		if opts.Username != "" && !strings.EqualFold(opts.Username, player.Username) {
			continue
		}

		outcome, err := r.reanalyzePlayer(ctx, player, opts)
		if err != nil {
			r.log.ErrorContext(ctx, "reanalyze player",
				slog.Int64("player_id", playerID), slog.Any("error", err))
			summary.Failed++
			continue
		}
		switch outcome {
		case outcomeRescored:
			summary.Rescored++
		case outcomeCurrent:
			summary.Current++
		case outcomeStale:
			summary.Stale++
		case outcomeNoFacts:
			summary.NoFacts++
		}
	}
	summary.ElapsedMS = r.now().Sub(started).Milliseconds()
	return summary, nil
}

type reanalyzeOutcome int

const (
	outcomeCurrent reanalyzeOutcome = iota
	outcomeStale
	outcomeNoFacts
	outcomeRescored
)

func (r *Reanalyzer) reanalyzePlayer(ctx context.Context, player store.Player, opts ReanalyzeOptions) (reanalyzeOutcome, error) {
	latest, err := r.repo.LatestAnalysis(ctx, player.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return outcomeNoFacts, nil
		}
		return outcomeCurrent, fmt.Errorf("load latest analysis: %w", err)
	}
	if !opts.Force &&
		latest.SchemaVersion == analysis.SchemaVersion &&
		latest.ScoringVersion == analysis.ScoringVersion &&
		latest.FeaturesVersion == analysis.FeaturesVersion {
		return outcomeCurrent, nil
	}

	var previous analysis.PlayerAnalysis
	if err := json.Unmarshal(latest.Result, &previous); err != nil {
		return outcomeCurrent, fmt.Errorf("decode previous analysis: %w", err)
	}
	facts, err := r.repo.ListFacts(ctx, player.ID, previous.Window.TimeClass)
	if err != nil {
		return outcomeCurrent, fmt.Errorf("list facts: %w", err)
	}
	facts = withinWindow(facts, previous.Window)
	if len(facts) == 0 {
		return outcomeNoFacts, nil
	}
	for i := range facts {
		if facts[i].FeaturesVersion != analysis.FeaturesVersion {
			return outcomeStale, nil
		}
	}
	if opts.DryRun {
		return outcomeRescored, nil
	}

	window := previous.Window
	window.GamesAnalyzed = len(facts)
	result, err := r.scorer.Analyze(analysis.Input{
		Player:  previous.Player,
		Facts:   facts,
		Ratings: previous.Ratings,
		Window:  window,
		AsOf:    r.now().UTC(),
	})
	if err != nil {
		return outcomeCurrent, fmt.Errorf("rescore: %w", err)
	}
	windowJSON, err := json.Marshal(result.Window)
	if err != nil {
		return outcomeCurrent, fmt.Errorf("marshal window: %w", err)
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return outcomeCurrent, fmt.Errorf("marshal analysis: %w", err)
	}
	var dataThrough *time.Time
	if result.DataThrough != "" {
		if parsed, err := time.Parse(time.RFC3339, result.DataThrough); err == nil {
			dataThrough = &parsed
		}
	}
	if _, err := r.repo.InsertAnalysis(ctx, store.AnalysisInput{
		PlayerID:        player.ID,
		SchemaVersion:   result.SchemaVersion,
		ScoringVersion:  result.ScoringVersion,
		FeaturesVersion: analysis.FeaturesVersion,
		Window:          windowJSON,
		AsOf:            r.now().UTC(),
		DataThrough:     dataThrough,
		Result:          resultJSON,
	}); err != nil {
		return outcomeCurrent, err
	}
	if r.cache != nil {
		key := cache.AnalysisKey(result.SchemaVersion, result.ScoringVersion,
			analysis.FeaturesVersion, player.Username)
		if err := r.cache.Set(ctx, key, resultJSON); err != nil {
			r.log.WarnContext(ctx, "write analysis cache", slog.Any("error", err))
		}
	}
	return outcomeRescored, nil
}

// withinWindow drops stored facts outside the previous analysis window so a
// rescore sees the same slice of history the card was built from.
func withinWindow(facts []analysis.Fact, window analysis.Window) []analysis.Fact {
	from, err := time.Parse(time.RFC3339, window.From)
	if err != nil {
		from, err = time.Parse("2006-01-02", window.From)
	}
	to, toErr := time.Parse(time.RFC3339, window.To)
	if toErr != nil {
		to, toErr = time.Parse("2006-01-02", window.To)
		to = to.AddDate(0, 0, 1) // the stored To is a date; include that day
	}
	if err != nil || toErr != nil {
		return facts
	}
	out := make([]analysis.Fact, 0, len(facts))
	for i := range facts {
		if !facts[i].EndTime.Before(from) && facts[i].EndTime.Before(to) {
			out = append(out, facts[i])
		}
	}
	return out
}
