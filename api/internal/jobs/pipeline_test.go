package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

const testPGN = `[Event "Live Chess"]
[Site "Chess.com"]
[Date "2024.01.01"]
[White "Erik"]
[Black "Opp"]
[Result "1-0"]
[TimeControl "300+2"]
[ECO "B08"]
[ECOUrl "https://www.chess.com/openings/Pirc-Defense"]

1. e4 d6 2. d4 Nf6 3. Nc3 g6 1-0
`

const testLossPGN = `[Event "Live Chess"]
[Site "Chess.com"]
[Date "2024.02.01"]
[White "Opp"]
[Black "Erik"]
[Result "1-0"]
[TimeControl "300+2"]

1. d4 e5 2. dxe5 Qh4 3. Nf3 Qxf2# 1-0
`

type fakeUpstream struct {
	player   chesscom.Player
	stats    chesscom.Stats
	archives []string
	months   map[string][]chesscom.Game
	err      error
	mu       sync.Mutex
	calls    []string
}

func (f *fakeUpstream) record(call string) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

func (f *fakeUpstream) Player(context.Context, string) (chesscom.Player, error) {
	f.record("player")
	if f.err != nil {
		return chesscom.Player{}, f.err
	}
	return f.player, nil
}

func (f *fakeUpstream) Stats(context.Context, string) (chesscom.Stats, error) {
	f.record("stats")
	return f.stats, nil
}

func (f *fakeUpstream) Archives(context.Context, string) (chesscom.Archives, error) {
	f.record("archives")
	return chesscom.Archives{Archives: f.archives}, nil
}

func (f *fakeUpstream) MonthGames(_ context.Context, _ string, year, month int) (chesscom.MonthGames, error) {
	f.record(fmt.Sprintf("month:%04d-%02d", year, month))
	key := fmt.Sprintf("%04d-%02d", year, month)
	return chesscom.MonthGames{Games: f.months[key]}, nil
}

type fakeRepo struct {
	mu       sync.Mutex
	player   store.Player
	facts    []analysis.Fact
	analysis store.AnalysisInput
	upserts  int
	upserted int
}

func (f *fakeRepo) UpsertPlayer(_ context.Context, in store.PlayerInput) (store.Player, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.player = store.Player{
		ID: 7, Username: in.Username, PlayerID: in.PlayerID,
		DisplayUsername: in.DisplayUsername, AvatarURL: in.AvatarURL,
		CountryCode: in.CountryCode, Title: in.Title, Status: in.Status,
	}
	return f.player, nil
}

func (f *fakeRepo) UpsertFacts(_ context.Context, playerID int64, facts []analysis.Fact) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if playerID != 7 {
		return fmt.Errorf("player id = %d", playerID)
	}
	f.upserts++
	f.upserted += len(facts)
	byURL := make(map[string]analysis.Fact, len(f.facts)+len(facts))
	for _, fact := range f.facts {
		byURL[fact.GameURL] = fact
	}
	for _, fact := range facts {
		byURL[fact.GameURL] = fact
	}
	merged := make([]analysis.Fact, 0, len(byURL))
	for _, fact := range byURL {
		merged = append(merged, fact)
	}
	sort.Slice(merged, func(i, j int) bool {
		if merged[i].EndTime.Equal(merged[j].EndTime) {
			return merged[i].GameURL < merged[j].GameURL
		}
		return merged[i].EndTime.Before(merged[j].EndTime)
	})
	f.facts = merged
	return nil
}

func (f *fakeRepo) LatestAnalysis(context.Context, int64) (store.AnalysisRecord, error) {
	return store.AnalysisRecord{}, store.ErrNotFound
}

func (f *fakeRepo) ListFacts(context.Context, int64, string) ([]analysis.Fact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]analysis.Fact(nil), f.facts...), nil
}

func (f *fakeRepo) InsertAnalysis(_ context.Context, in store.AnalysisInput) (store.AnalysisRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.analysis = in
	return store.AnalysisRecord{ID: 99}, nil
}

func blitzSide(username, result string, rating int) chesscom.Side {
	return chesscom.Side{Username: username, Result: result, Rating: rating}
}

func pipelineFixture() (*Pipeline, *fakeUpstream, *fakeRepo) {
	up := &fakeUpstream{
		player: chesscom.Player{
			PlayerID: 42, Username: "Erik", URL: "https://www.chess.com/member/erik",
			Country: "https://api.chess.com/pub/country/US", Joined: 1200000000,
			Status: "premium",
		},
		stats: chesscom.Stats{ChessBlitz: &chesscom.TimeClassStats{
			Last: &chesscom.Rating{Rating: 1700},
			Best: &chesscom.Rating{Rating: 1800},
		}},
		archives: []string{
			"https://api.chess.com/pub/player/erik/games/2024/01",
			"https://api.chess.com/pub/player/erik/games/2024/02",
		},
		months: map[string][]chesscom.Game{
			"2024-01": {
				{URL: "https://c/blitz-win", PGN: testPGN, TimeClass: "blitz", Rules: "chess",
					EndTime: 100, Rated: boolPtr(true),
					White: blitzSide("Erik", "win", 1690), Black: blitzSide("Opp", "resigned", 1600)},
				{URL: "https://c/unrated", PGN: testPGN, TimeClass: "blitz", Rules: "chess",
					EndTime: 110, Rated: boolPtr(false),
					White: blitzSide("Erik", "win", 1690), Black: blitzSide("Opp", "resigned", 1600)},
			},
			"2024-02": {
				{URL: "https://c/blitz-loss", PGN: testLossPGN, TimeClass: "blitz", Rules: "chess",
					EndTime: 200, Rated: boolPtr(true),
					White: blitzSide("Opp", "win", 1650), Black: blitzSide("Erik", "checkmated", 1700)},
				{URL: "https://c/bullet", PGN: testPGN, TimeClass: "bullet", Rules: "chess",
					EndTime: 210, Rated: boolPtr(true),
					White: blitzSide("Erik", "win", 1500), Black: blitzSide("Opp", "timeout", 1400)},
			},
		},
	}
	repo := &fakeRepo{}
	cfg := config.Config{
		AnalysisWindowMonths: 12,
		AnalysisMaxGames:     3000,
	}
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		panic(err)
	}
	p := NewPipeline(cfg, repo, up, scorer, slog.New(slog.DiscardHandler), func() time.Time {
		return time.Date(2024, 3, 1, 12, 0, 0, 0, time.UTC)
	})
	return p, up, repo
}

func TestPipelineAnalyze(t *testing.T) {
	p, up, repo := pipelineFixture()
	var progressMu sync.Mutex
	var updates []Progress
	result, err := p.Analyze(context.Background(), "Erik", "", func(update Progress) {
		progressMu.Lock()
		updates = append(updates, update)
		progressMu.Unlock()
	})
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.AnalysisID != 99 || result.Username != "erik" || result.TimeClass != "blitz" || result.Games != 2 {
		t.Errorf("result = %+v", result)
	}

	// Upstream calls are serial and in the documented order.
	if got := strings.Join(up.calls, ","); got != "player,stats,archives,month:2024-02,month:2024-01" {
		t.Errorf("upstream calls = %s", got)
	}

	repo.mu.Lock()
	facts := append([]analysis.Fact(nil), repo.facts...)
	insert := repo.analysis
	repo.mu.Unlock()
	if len(facts) != 2 {
		t.Fatalf("facts = %d, want 2", len(facts))
	}
	if facts[0].EndTime.Unix() != 100 || facts[1].EndTime.Unix() != 200 {
		t.Errorf("facts are not ordered oldest first: %v", facts)
	}
	if facts[0].FeaturesVersion != analysis.FeaturesVersion {
		t.Errorf("features version = %d", facts[0].FeaturesVersion)
	}
	if insert.PlayerID != 7 || insert.SchemaVersion != analysis.SchemaVersion ||
		insert.ScoringVersion != analysis.ScoringVersion || insert.FeaturesVersion != analysis.FeaturesVersion {
		t.Errorf("analysis input = %+v", insert)
	}
	if insert.DataThrough == nil || !insert.DataThrough.Equal(time.Unix(200, 0)) {
		t.Errorf("data through = %v", insert.DataThrough)
	}
	if len(insert.Insights) == 0 || string(insert.Insights) == "null" {
		t.Error("analysis input missing insights")
	}
	if insert.PromptVersion == nil || *insert.PromptVersion == "" {
		t.Error("analysis input missing prompt version")
	}
	var storedInsights analysis.Insights
	if err := json.Unmarshal(insert.Insights, &storedInsights); err != nil {
		t.Fatalf("decode insights: %v", err)
	}
	if storedInsights.AIGenerated {
		t.Error("template insights marked AI generated")
	}
	if storedInsights.Summary == "" || len(storedInsights.TrainingTips) == 0 {
		t.Errorf("insights = %+v", storedInsights)
	}

	var analysisResult analysis.PlayerAnalysis
	if err := json.Unmarshal(insert.Result, &analysisResult); err != nil {
		t.Fatalf("decode analysis: %v", err)
	}
	if analysisResult.Player.DisplayUsername != "Erik" || analysisResult.Player.CountryCode == nil ||
		*analysisResult.Player.CountryCode != "US" {
		t.Errorf("player = %+v", analysisResult.Player)
	}
	if analysisResult.Ratings.Current != 1700 || analysisResult.Ratings.Peak != 1800 {
		t.Errorf("ratings = %+v", analysisResult.Ratings)
	}
	if analysisResult.Window.TimeClass != "blitz" || analysisResult.Window.GamesAnalyzed != 2 {
		t.Errorf("window = %+v", analysisResult.Window)
	}
	if analysisResult.Window.GamesByTime["bullet"] != 1 || analysisResult.Window.GamesByTime["blitz"] != 2 {
		t.Errorf("games by time = %+v", analysisResult.Window.GamesByTime)
	}
	if analysisResult.Window.From != "1970-01-01" || analysisResult.Window.To != "1970-01-01" {
		t.Errorf("window dates = %q..%q", analysisResult.Window.From, analysisResult.Window.To)
	}

	progressMu.Lock()
	defer progressMu.Unlock()
	phases := make([]string, 0, len(updates))
	for _, update := range updates {
		phases = append(phases, update.Phase)
	}
	joined := strings.Join(phases, ",")
	for _, want := range []string{"profile", "games", "facts", "persist", "done"} {
		if !strings.Contains(joined, want) {
			t.Errorf("progress phases %q missing %q", joined, want)
		}
	}
}

func TestPipelineReusesStoredFacts(t *testing.T) {
	p, _, repo := pipelineFixture()
	repo.facts = []analysis.Fact{{
		GameURL: "https://c/blitz-win", EndTime: time.Unix(100, 0).UTC(),
		TimeClass: "blitz", FeaturesVersion: analysis.FeaturesVersion,
	}}
	result, err := p.Analyze(context.Background(), "erik", "", nil)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.Games != 2 {
		t.Errorf("games = %d, want 2", result.Games)
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.upserted != 1 {
		t.Errorf("upserted facts = %d, want 1 (only the new game)", repo.upserted)
	}
	if len(repo.facts) != 2 {
		t.Errorf("stored facts = %d, want 2", len(repo.facts))
	}
}

func TestPipelineReextractsStaleFeaturesVersion(t *testing.T) {
	p, _, repo := pipelineFixture()
	repo.facts = []analysis.Fact{{
		GameURL: "https://c/blitz-win", EndTime: time.Unix(100, 0).UTC(),
		TimeClass: "blitz", FeaturesVersion: analysis.FeaturesVersion - 1,
	}}
	if _, err := p.Analyze(context.Background(), "erik", "", nil); err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.upserted != 2 {
		t.Errorf("upserted facts = %d, want both games re-extracted", repo.upserted)
	}
}

type captureCache struct {
	key  string
	body []byte
}

func (c *captureCache) Set(_ context.Context, key string, body []byte) error {
	c.key = key
	c.body = append([]byte(nil), body...)
	return nil
}

func TestPipelineWritesAnalysisCache(t *testing.T) {
	p, _, _ := pipelineFixture()
	cacheWriter := &captureCache{}
	p.cache = cacheWriter
	if _, err := p.Analyze(context.Background(), "erik", "", nil); err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if cacheWriter.key == "" || len(cacheWriter.body) == 0 {
		t.Fatalf("cache write = key %q body %d bytes", cacheWriter.key, len(cacheWriter.body))
	}
	if !strings.Contains(cacheWriter.key, "analysis:v1:s"+strconv.Itoa(analysis.ScoringVersion)+":f") {
		t.Errorf("cache key = %q", cacheWriter.key)
	}
}

func TestPipelineAnalyzeErrors(t *testing.T) {
	p, up, _ := pipelineFixture()
	up.err = errors.New("upstream down")
	if _, err := p.Analyze(context.Background(), "erik", "", nil); !errors.Is(err, up.err) {
		t.Fatalf("Analyze() error = %v, want upstream error", err)
	}

	p, up, _ = pipelineFixture()
	up.months = map[string][]chesscom.Game{"2024-01": {}, "2024-02": {}}
	if _, err := p.Analyze(context.Background(), "erik", "", nil); !errors.Is(err, ErrNoGames) {
		t.Fatalf("Analyze() error = %v, want ErrNoGames", err)
	}

	p, _, _ = pipelineFixture()
	if _, err := p.Analyze(context.Background(), "not a username!", "", nil); err == nil {
		t.Fatal("invalid username accepted")
	}
}

func TestPipelineAnalyzeTimeClassOverride(t *testing.T) {
	p, _, repo := pipelineFixture()
	p.cfg.AnalysisTimeClass = "bullet"
	result, err := p.Analyze(context.Background(), "erik", "", nil)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.TimeClass != "bullet" || result.Games != 1 {
		t.Errorf("result = %+v", result)
	}
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if len(repo.facts) != 1 || repo.facts[0].TimeClass != "bullet" {
		t.Errorf("facts = %+v", repo.facts)
	}
}

func TestPipelineAnalyzeExplicitClassBeyondGlobalCap(t *testing.T) {
	p, up, _ := pipelineFixture()
	// One recent blitz game would exhaust the global cap before the older
	// bullet month is read if the cap were applied across classes.
	p.cfg.AnalysisMaxGames = 1
	up.archives = []string{
		"https://api.chess.com/pub/player/erik/games/2024/01",
		"https://api.chess.com/pub/player/erik/games/2024/02",
	}
	up.months = map[string][]chesscom.Game{
		"2024-02": {
			{URL: "https://c/blitz-new", PGN: testPGN, TimeClass: "blitz", Rules: "chess",
				EndTime: 200, Rated: boolPtr(true),
				White: blitzSide("Erik", "win", 1700), Black: blitzSide("Opp", "resigned", 1600)},
		},
		"2024-01": {
			{URL: "https://c/bullet-old", PGN: testPGN, TimeClass: "bullet", Rules: "chess",
				EndTime: 100, Rated: boolPtr(true),
				White: blitzSide("Erik", "win", 1500), Black: blitzSide("Opp", "timeout", 1400)},
		},
	}

	result, err := p.Analyze(context.Background(), "erik", "bullet", nil)
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.TimeClass != "bullet" || result.Games != 1 {
		t.Errorf("result = %+v", result)
	}
}

func TestPipelineAnalyzeContextCancelled(t *testing.T) {
	p, _, _ := pipelineFixture()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.Analyze(ctx, "erik", "", nil); err == nil {
		t.Fatal("cancelled analysis succeeded")
	}
}
