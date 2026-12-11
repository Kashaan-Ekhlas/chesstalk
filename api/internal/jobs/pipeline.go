package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/coach"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/pgn"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// ErrNoGames means the selected window contains no analysable games.
var ErrNoGames = errors.New("no analysable games")

// KindAnalyze is the job kind that runs a full analysis.
const KindAnalyze = "analyze"

// AnalyzePayload is the payload stored on an analyze job.
type AnalyzePayload struct {
	Username  string `json:"username"`
	TimeClass string `json:"time_class,omitempty"`
}

// Upstream is the subset of the Chess.com client used by the analysis pipeline.
// It is an interface so the pipeline can be tested without the network.
type Upstream interface {
	Player(ctx context.Context, username string) (chesscom.Player, error)
	Stats(ctx context.Context, username string) (chesscom.Stats, error)
	Archives(ctx context.Context, username string) (chesscom.Archives, error)
	MonthGames(ctx context.Context, username string, year, month int) (chesscom.MonthGames, error)
}

// Repository is the persistence subset the pipeline needs. The concrete
// store.Store satisfies it; tests use a small in-memory fake.
type Repository interface {
	UpsertPlayer(ctx context.Context, in store.PlayerInput) (store.Player, error)
	ListFacts(ctx context.Context, playerID int64, timeClass string) ([]analysis.Fact, error)
	UpsertFacts(ctx context.Context, playerID int64, facts []analysis.Fact) error
	InsertAnalysis(ctx context.Context, in store.AnalysisInput) (store.AnalysisRecord, error)
}

// AnalysisCacheWriter stores a completed analysis for read-through serving.
type AnalysisCacheWriter interface {
	Set(ctx context.Context, key string, body []byte) error
}

// Progress is the job progress document surfaced to polling clients.
type Progress struct {
	Phase          string `json:"phase"`
	MonthsDone     int    `json:"months_done"`
	MonthsTotal    int    `json:"months_total"`
	GamesTotal     int    `json:"games_total"`
	GamesProcessed int    `json:"games_processed"`
	Message        string `json:"message,omitempty"`
}

// ProgressFunc receives progress updates. Pipeline serialises calls, so an
// implementation does not need to be safe for concurrent use.
type ProgressFunc func(Progress)

func ignoreProgress(Progress) {}

// AnalyzeResult is the compact result stored on a succeeded analyze job.
type AnalyzeResult struct {
	AnalysisID int64  `json:"analysis_id"`
	Username   string `json:"username"`
	TimeClass  string `json:"time_class"`
	Games      int    `json:"games"`
}

// Pipeline fetches a player's recent games, extracts facts, scores them and
// persists an analysis snapshot.
type Pipeline struct {
	cfg      config.Config
	repo     Repository
	up       Upstream
	scorer   *analysis.Scorer
	factCfg  analysis.FactConfig
	log      *slog.Logger
	now      func() time.Time
	cache    AnalysisCacheWriter
	insights *coach.Service
	// runMu serialises whole analyses. Upstream politeness requires one
	// in-flight request per process, and keeping the pipeline itself single
	// flight also bounds CPU use and avoids overlapping writes for one player.
	runMu sync.Mutex
}

// NewPipeline wires the deterministic analysis pipeline. An optional cache
// writer receives the serialised analysis after a successful run.
func NewPipeline(cfg config.Config, repo Repository, up Upstream, scorer *analysis.Scorer, log *slog.Logger, now func() time.Time, caches ...AnalysisCacheWriter) *Pipeline {
	if log == nil {
		log = slog.Default()
	}
	if now == nil {
		now = time.Now
	}
	p := &Pipeline{
		cfg: cfg, repo: repo, up: up, scorer: scorer,
		factCfg: analysis.DefaultFactConfig(), log: log, now: now,
		insights: coach.NewService(nil, "", nil, log, now),
	}
	if len(caches) > 0 {
		p.cache = caches[0]
	}
	return p
}

// SetInsights replaces the default template-only insight service with one that
// can call an LLM. The worker calls this when a key is configured.
func (p *Pipeline) SetInsights(service *coach.Service) {
	if service != nil {
		p.insights = service
	}
}

// Analyze runs one complete analysis. An empty timeClass keeps the configured
// default (or the busiest class) while an explicit class pins the card to that
// pool. Upstream requests stay serial because the client owns a shared size-1
// limiter; only PGN replay and fact extraction run concurrently.
func (p *Pipeline) Analyze(ctx context.Context, username, timeClass string, progress ProgressFunc) (AnalyzeResult, error) {
	p.runMu.Lock()
	defer p.runMu.Unlock()

	if progress == nil {
		progress = ignoreProgress
	}
	var progressMu sync.Mutex
	report := func(update Progress) {
		progressMu.Lock()
		defer progressMu.Unlock()
		progress(update)
	}

	username = strings.TrimSpace(username)
	if err := chesscom.ValidateUsername(username); err != nil {
		return AnalyzeResult{}, err
	}

	report(Progress{Phase: "profile", Message: "fetching profile"})
	profile, err := p.up.Player(ctx, username)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("fetch player %q: %w", username, err)
	}
	canonical := strings.TrimSpace(profile.Username)
	if canonical == "" {
		canonical = username
	}
	stats, err := p.up.Stats(ctx, username)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("fetch stats for %q: %w", username, err)
	}
	archives, err := p.up.Archives(ctx, username)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("fetch archives for %q: %w", username, err)
	}

	playerRecord, err := p.persistPlayer(ctx, canonical, profile)
	if err != nil {
		return AnalyzeResult{}, err
	}

	requestedClass := p.timeClassOverride(timeClass)
	games, months, err := p.fetchGames(ctx, username, archives.Archives, requestedClass, report)
	if err != nil {
		return AnalyzeResult{}, err
	}
	// The global game cap applies to the class that is actually analysed. The
	// fetch above keeps reading older months until an explicitly requested
	// class has enough games, so a busy class cannot hide a quiet one.
	filtered := filterGames(games, 0)
	if len(filtered) == 0 {
		return AnalyzeResult{}, fmt.Errorf("%w for %q", ErrNoGames, canonical)
	}
	primary, counts, err := chooseTimeClass(filtered, requestedClass)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("%w for %q", err, canonical)
	}

	primaryGames := make([]chesscom.Game, 0, len(filtered))
	for i := range filtered {
		if filtered[i].TimeClass == primary {
			primaryGames = append(primaryGames, filtered[i])
		}
	}
	if limit := p.cfg.AnalysisMaxGames; limit > 0 && len(primaryGames) > limit {
		primaryGames = primaryGames[:limit]
	}

	// Reuse facts that are already stored for the current extraction version.
	// A refresh therefore only parses new games, and a feature-version bump
	// naturally re-extracts everything. A read failure is an optimisation loss,
	// not a correctness problem, so fall back to extracting all games.
	reused, missing := p.reusableFacts(ctx, playerRecord.ID, primary, primaryGames)
	report(Progress{
		Phase: "facts", MonthsDone: months, MonthsTotal: months,
		GamesTotal: len(primaryGames), GamesProcessed: len(reused),
		Message: "extracting facts",
	})

	extracted, err := p.extractFacts(ctx, canonical, missing, func(update Progress) {
		// Keep month counters visible while facts are extracted so progress does
		// not appear to fall back to zero between phases.
		update.MonthsDone = months
		update.MonthsTotal = months
		update.GamesTotal = len(primaryGames)
		update.GamesProcessed += len(reused)
		report(update)
	})
	if err != nil {
		return AnalyzeResult{}, err
	}
	facts := make([]analysis.Fact, 0, len(reused)+len(extracted))
	facts = append(facts, reused...)
	facts = append(facts, extracted...)
	sort.SliceStable(facts, func(i, j int) bool {
		if facts[i].EndTime.Equal(facts[j].EndTime) {
			return facts[i].GameURL < facts[j].GameURL
		}
		return facts[i].EndTime.Before(facts[j].EndTime)
	})
	if len(facts) == 0 {
		return AnalyzeResult{}, fmt.Errorf("%w for %q", ErrNoGames, canonical)
	}

	report(Progress{
		Phase: "persist", MonthsDone: months, MonthsTotal: months,
		GamesTotal: len(primaryGames), GamesProcessed: len(facts),
		Message: "saving facts",
	})
	if len(extracted) > 0 {
		if err := p.repo.UpsertFacts(ctx, playerRecord.ID, extracted); err != nil {
			return AnalyzeResult{}, err
		}
	}

	asOf := p.now().UTC()
	result, err := p.scorer.Analyze(analysis.Input{
		Player: analysis.Player{
			Username:        playerRecord.Username,
			DisplayUsername: playerRecord.DisplayUsername,
			PlayerID:        valueOrZero(playerRecord.PlayerID),
			Title:           playerRecord.Title,
			AvatarURL:       playerRecord.AvatarURL,
			CountryCode:     playerRecord.CountryCode,
			Status:          playerRecord.Status,
			ProfileURL:      profileURL(profile, canonical),
			JoinedAt:        joinedAt(profile.Joined),
		},
		Facts:   facts,
		Ratings: ratingsFor(stats, primary),
		Window: analysis.Window{
			TimeClass:     primary,
			GamesAnalyzed: len(facts),
			GamesByTime:   counts,
		},
		AsOf: asOf,
	})
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("score %q: %w", canonical, err)
	}

	// Prefer the previous card's prose when the deterministic numbers barely
	// moved; refresh should not pay for a new LLM call on every no-op update.
	previous, previousInsights := p.previousInsights(ctx, playerRecord.ID, primary)
	generated := p.insights.ForAnalysis(ctx, result, previous, previousInsights)
	result.Insights = &generated

	insightsJSON, err := json.Marshal(result.Insights)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("marshal insights: %w", err)
	}
	var llmModel, promptVersion *string
	if result.Insights != nil {
		if result.Insights.PromptVersion != "" {
			promptVersion = &result.Insights.PromptVersion
		}
		if result.Insights.AIGenerated && result.Insights.Model != "" {
			llmModel = &result.Insights.Model
		}
	}

	windowJSON, err := json.Marshal(result.Window)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("marshal window: %w", err)
	}
	resultJSON, err := json.Marshal(result)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("marshal analysis: %w", err)
	}
	dataThrough, err := time.Parse(time.RFC3339, result.DataThrough)
	if err != nil {
		return AnalyzeResult{}, fmt.Errorf("parse data_through: %w", err)
	}
	record, err := p.repo.InsertAnalysis(ctx, store.AnalysisInput{
		PlayerID:        playerRecord.ID,
		SchemaVersion:   result.SchemaVersion,
		ScoringVersion:  result.ScoringVersion,
		FeaturesVersion: analysis.FeaturesVersion,
		Window:          windowJSON,
		AsOf:            asOf,
		DataThrough:     &dataThrough,
		Result:          resultJSON,
		Insights:        insightsJSON,
		LLMModel:        llmModel,
		PromptVersion:   promptVersion,
	})
	if err != nil {
		return AnalyzeResult{}, err
	}
	if p.cache != nil {
		key := cache.AnalysisKeyForTimeClass(result.SchemaVersion, result.ScoringVersion,
			analysis.FeaturesVersion, playerRecord.Username, primary)
		if err := p.cache.Set(ctx, key, resultJSON); err != nil {
			p.log.WarnContext(ctx, "write analysis cache", slog.Any("error", err))
		}
		// The newest card is also what a request without a time class should
		// read, so warm that key too.
		latestKey := cache.AnalysisKey(result.SchemaVersion, result.ScoringVersion,
			analysis.FeaturesVersion, playerRecord.Username)
		if latestKey != key {
			if err := p.cache.Set(ctx, latestKey, resultJSON); err != nil {
				p.log.WarnContext(ctx, "write latest analysis cache", slog.Any("error", err))
			}
		}
	}

	report(Progress{
		Phase: "done", MonthsDone: months, MonthsTotal: months,
		GamesTotal: len(primaryGames), GamesProcessed: len(facts),
		Message: "analysis complete",
	})
	return AnalyzeResult{
		AnalysisID: record.ID,
		Username:   playerRecord.Username,
		TimeClass:  primary,
		Games:      len(facts),
	}, nil
}

// latestAnalysisReader is implemented by store.Store. It is optional so small
// test repositories do not need to provide analysis history.
type latestAnalysisReader interface {
	LatestAnalysis(ctx context.Context, playerID int64) (store.AnalysisRecord, error)
}

// timeClassAnalysisReader lets the pipeline reuse prose from the same time
// class instead of a card for a different pool.
type timeClassAnalysisReader interface {
	LatestAnalysisForTimeClass(ctx context.Context, playerID int64, timeClass string) (store.AnalysisRecord, error)
}

// timeClassOverride resolves the requested class, falling back to the
// configured default. The busiest class wins when both are empty.
func (p *Pipeline) timeClassOverride(requested string) string {
	if requested = strings.ToLower(strings.TrimSpace(requested)); requested != "" {
		return requested
	}
	return strings.ToLower(strings.TrimSpace(p.cfg.AnalysisTimeClass))
}

// previousInsights returns the last published card and its prose, when the
// repository can supply them. Missing history is not an error.
func (p *Pipeline) previousInsights(ctx context.Context, playerID int64, timeClass string) (*analysis.PlayerAnalysis, *analysis.Insights) {
	reader, ok := p.repo.(latestAnalysisReader)
	if !ok {
		return nil, nil
	}
	var (
		record store.AnalysisRecord
		err    error
	)
	if scoped, ok := p.repo.(timeClassAnalysisReader); ok && strings.TrimSpace(timeClass) != "" {
		record, err = scoped.LatestAnalysisForTimeClass(ctx, playerID, timeClass)
	} else {
		record, err = reader.LatestAnalysis(ctx, playerID)
	}
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			p.log.WarnContext(ctx, "load previous analysis for insight reuse", slog.Any("error", err))
		}
		return nil, nil
	}
	var previous analysis.PlayerAnalysis
	if err := json.Unmarshal(record.Result, &previous); err != nil {
		p.log.WarnContext(ctx, "decode previous analysis for insight reuse", slog.Any("error", err))
		return nil, nil
	}
	if len(record.Insights) > 0 && string(record.Insights) != "null" {
		var insights analysis.Insights
		if err := json.Unmarshal(record.Insights, &insights); err == nil {
			return &previous, &insights
		}
	}
	return &previous, previous.Insights
}

func (p *Pipeline) persistPlayer(ctx context.Context, canonical string, profile chesscom.Player) (store.Player, error) {
	profileJSON, err := json.Marshal(profile)
	if err != nil {
		return store.Player{}, fmt.Errorf("marshal player profile: %w", err)
	}
	var playerID *int64
	if profile.PlayerID > 0 {
		id := profile.PlayerID
		playerID = &id
	}
	record, err := p.repo.UpsertPlayer(ctx, store.PlayerInput{
		Username:        strings.ToLower(canonical),
		PlayerID:        playerID,
		DisplayUsername: canonical,
		Profile:         profileJSON,
		AvatarURL:       stringPtr(profile.Avatar),
		CountryCode:     stringPtr(profile.CountryCode()),
		Title:           stringPtr(profile.Title),
		Status:          firstNonEmpty(profile.Status, "basic"),
		JoinedAt:        unixPtr(profile.Joined),
		FetchedAt:       p.now().UTC(),
	})
	if err != nil {
		return store.Player{}, err
	}
	return record, nil
}

func (p *Pipeline) fetchGames(ctx context.Context, username string, archives []string, pinnedClass string, progress ProgressFunc) ([]chesscom.Game, int, error) {
	if len(archives) == 0 {
		return nil, 0, fmt.Errorf("%w for %q", ErrNoGames, username)
	}
	months := p.cfg.AnalysisWindowMonths
	if months < 1 {
		months = 1
	}
	start := len(archives) - months
	if start < 0 {
		start = 0
	}
	selected := archives[start:]
	progress(Progress{Phase: "games", MonthsTotal: len(selected), Message: "fetching monthly archives"})

	pinnedClass = strings.ToLower(strings.TrimSpace(pinnedClass))
	games := make([]chesscom.Game, 0, 512)
	fetchedMonths := 0
	pinnedGames := 0
	for i := len(selected) - 1; i >= 0; i-- {
		if err := ctx.Err(); err != nil {
			return nil, fetchedMonths, err
		}
		year, month, err := archiveYearMonth(selected[i])
		if err != nil {
			p.log.WarnContext(ctx, "skip malformed archive URL", slog.String("url", selected[i]), slog.Any("error", err))
			continue
		}
		monthGames, err := p.up.MonthGames(ctx, username, year, month)
		if err != nil {
			if errors.Is(err, chesscom.ErrGone) || errors.Is(err, chesscom.ErrPlayerNotFound) {
				p.log.WarnContext(ctx, "skip unavailable archive", slog.String("url", selected[i]), slog.Any("error", err))
				fetchedMonths++
				progress(Progress{
					Phase: "games", MonthsDone: fetchedMonths, MonthsTotal: len(selected),
					GamesTotal: len(games), Message: "fetching monthly archives",
				})
				continue
			}
			return nil, fetchedMonths, fmt.Errorf("fetch month %04d-%02d: %w", year, month, err)
		}
		games = append(games, monthGames.Games...)
		if pinnedClass != "" {
			for j := range monthGames.Games {
				if monthGames.Games[j].TimeClass == pinnedClass && eligibleGame(&monthGames.Games[j]) {
					pinnedGames++
				}
			}
		}
		fetchedMonths++
		progress(Progress{
			Phase: "games", MonthsDone: fetchedMonths, MonthsTotal: len(selected),
			GamesTotal: len(games), Message: "fetching monthly archives",
		})
		if limit := p.cfg.AnalysisMaxGames; limit > 0 {
			if pinnedClass != "" {
				if pinnedGames >= limit {
					break
				}
			} else if len(games) >= limit {
				break
			}
		}
	}
	if len(games) == 0 {
		return nil, fetchedMonths, fmt.Errorf("%w for %q", ErrNoGames, username)
	}
	return games, fetchedMonths, nil
}

func (p *Pipeline) reusableFacts(ctx context.Context, playerID int64, timeClass string, games []chesscom.Game) ([]analysis.Fact, []chesscom.Game) {
	stored, err := p.repo.ListFacts(ctx, playerID, timeClass)
	if err != nil {
		p.log.WarnContext(ctx, "list stored facts; extracting fresh", slog.Any("error", err))
		return nil, games
	}
	byURL := make(map[string]analysis.Fact, len(stored))
	for i := range stored {
		if stored[i].FeaturesVersion == analysis.FeaturesVersion {
			byURL[stored[i].GameURL] = stored[i]
		}
	}
	reused := make([]analysis.Fact, 0, len(games))
	missing := make([]chesscom.Game, 0, len(games))
	for i := range games {
		if fact, ok := byURL[games[i].URL]; ok {
			reused = append(reused, fact)
			continue
		}
		missing = append(missing, games[i])
	}
	return reused, missing
}

func (p *Pipeline) extractFacts(ctx context.Context, username string, games []chesscom.Game, progress ProgressFunc) ([]analysis.Fact, error) {
	slots := make([]analysis.Fact, len(games))
	keep := make([]bool, len(games))
	var processed atomic.Int64
	limit := runtime.NumCPU()
	if limit < 1 {
		limit = 1
	}

	reportProgress := func() {
		progress(Progress{
			Phase: "facts", GamesTotal: len(games),
			GamesProcessed: int(processed.Add(1)), Message: "extracting facts",
		})
	}

	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(limit)
	for i := range games {
		group.Go(func() error {
			if err := groupCtx.Err(); err != nil {
				return err
			}
			game := games[i]
			meta, ok, err := gameMeta(game, username)
			if err != nil {
				p.log.WarnContext(groupCtx, "skip game with invalid metadata", slog.String("url", game.URL), slog.Any("error", err))
				reportProgress()
				return nil
			}
			if !ok {
				reportProgress()
				return nil
			}
			replay, err := pgn.Parse(game.PGN)
			if err != nil {
				p.log.WarnContext(groupCtx, "skip unparseable PGN", slog.String("url", game.URL), slog.Any("error", err))
				reportProgress()
				return nil
			}
			fact, err := analysis.ExtractFact(meta, replay, p.factCfg)
			if err != nil {
				p.log.WarnContext(groupCtx, "skip game without facts", slog.String("url", game.URL), slog.Any("error", err))
				reportProgress()
				return nil
			}
			slots[i] = fact
			keep[i] = true
			reportProgress()
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}

	facts := make([]analysis.Fact, 0, len(games))
	for i := range slots {
		if keep[i] {
			facts = append(facts, slots[i])
		}
	}
	sort.SliceStable(facts, func(i, j int) bool {
		if facts[i].EndTime.Equal(facts[j].EndTime) {
			return facts[i].GameURL < facts[j].GameURL
		}
		return facts[i].EndTime.Before(facts[j].EndTime)
	})
	return facts, nil
}

func gameMeta(game chesscom.Game, username string) (analysis.GameMeta, bool, error) {
	var own, opp chesscom.Side
	color := analysis.White
	switch {
	case strings.EqualFold(game.White.Username, username):
		own, opp = game.White, game.Black
	case strings.EqualFold(game.Black.Username, username):
		own, opp = game.Black, game.White
		color = analysis.Black
	default:
		return analysis.GameMeta{}, false, nil
	}
	if game.EndTime <= 0 {
		return analysis.GameMeta{}, false, errors.New("missing end time")
	}
	if strings.EqualFold(strings.TrimSpace(own.Result), "aborted") {
		// Chess.com marks games that never really started as aborted. They have
		// no meaningful result and must not be scored.
		return analysis.GameMeta{}, false, nil
	}
	result, ok := resultFromCode(own.Result)
	if !ok {
		return analysis.GameMeta{}, false, fmt.Errorf("unknown result code %q", own.Result)
	}
	return analysis.GameMeta{
		URL:           game.URL,
		EndTime:       time.Unix(game.EndTime, 0).UTC(),
		TimeClass:     game.TimeClass,
		Color:         color,
		Result:        result,
		OwnResultCode: own.Result,
		OppResultCode: opp.Result,
		OwnRating:     ratingPtr(own.Rating),
		OppRating:     ratingPtr(opp.Rating),
		ECO:           game.ECO,
		Accuracy:      accuracyFor(game, color),
		TimeControl:   game.TimeControl,
	}, true, nil
}

func resultFromCode(code string) (analysis.Result, bool) {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "win":
		return analysis.Win, true
	case "agreed", "repetition", "stalemate", "insufficient", "50move",
		"timevsinsufficient", "draw":
		return analysis.Draw, true
	case "checkmated", "resigned", "timeout", "abandoned", "lose", "bughousepartnerlose":
		return analysis.Loss, true
	default:
		return "", false
	}
}

func ratingsFor(stats chesscom.Stats, class string) analysis.Ratings {
	block := stats.ByTimeClass(class)
	if block == nil {
		return analysis.Ratings{}
	}
	ratings := analysis.Ratings{}
	if block.Last != nil {
		ratings.Current = block.Last.Rating
	}
	if block.Best != nil {
		ratings.Peak = block.Best.Rating
	}
	return ratings
}

func accuracyFor(game chesscom.Game, color analysis.Color) *float64 {
	if game.Accuracies == nil {
		return nil
	}
	value := game.Accuracies.White
	if color == analysis.Black {
		value = game.Accuracies.Black
	}
	if value <= 0 {
		return nil
	}
	return &value
}

func ratingPtr(rating int) *int {
	if rating <= 0 {
		return nil
	}
	return &rating
}

func stringPtr(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func unixPtr(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(seconds, 0).UTC()
	return &t
}

func joinedAt(seconds int64) string {
	if seconds <= 0 {
		return ""
	}
	return time.Unix(seconds, 0).UTC().Format(time.RFC3339)
}

func profileURL(profile chesscom.Player, username string) string {
	if profile.URL != "" {
		return profile.URL
	}
	return "https://www.chess.com/member/" + username
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func valueOrZero(value *int64) int64 {
	if value == nil {
		return 0
	}
	return *value
}
