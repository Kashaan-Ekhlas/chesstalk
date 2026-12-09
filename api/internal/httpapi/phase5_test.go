package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

type fakeCache struct {
	data    map[string][]byte
	missing map[string]bool
	getErr  error
	setErr  error
	sets    int
	marks   int
}

func (f *fakeCache) Get(_ context.Context, key string) (body []byte, ok bool, err error) {
	if f.getErr != nil {
		return nil, false, f.getErr
	}
	value, found := f.data[key]
	return value, found, nil
}

func (f *fakeCache) Set(_ context.Context, key string, body []byte) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.sets++
	if f.data == nil {
		f.data = make(map[string][]byte)
	}
	f.data[key] = append([]byte(nil), body...)
	return nil
}

func (f *fakeCache) Delete(_ context.Context, key string) error {
	delete(f.data, key)
	return nil
}

func (f *fakeCache) SetIfAbsent(_ context.Context, key string, body []byte) error {
	if f.setErr != nil {
		return f.setErr
	}
	if _, ok := f.data[key]; ok {
		return nil
	}
	return f.Set(context.Background(), key, body)
}

func (f *fakeCache) MarkMissing(_ context.Context, key string) error {
	f.marks++
	if f.missing == nil {
		f.missing = make(map[string]bool)
	}
	f.missing[key] = true
	return nil
}

func (f *fakeCache) Missing(_ context.Context, key string) (bool, error) {
	if f.getErr != nil {
		return false, f.getErr
	}
	return f.missing[key], nil
}

type fakeLimiter struct {
	result cache.Limit
	err    error
	calls  int
}

func (f *fakeLimiter) Allow(context.Context, string, string, int) (cache.Limit, error) {
	f.calls++
	return f.result, f.err
}

type fakeCooldowns struct {
	acquire  bool
	err      error
	ttl      time.Duration
	released bool
}

func (f *fakeCooldowns) Acquire(context.Context, string, time.Duration) (bool, error) {
	return f.acquire, f.err
}

func (f *fakeCooldowns) TTL(context.Context, string) (time.Duration, error) {
	return f.ttl, nil
}

func (f *fakeCooldowns) Release(context.Context, string) error {
	f.released = true
	return nil
}

type fakeUpstream struct {
	player     chesscom.Player
	playerErr  error
	months     map[string]chesscom.MonthGames
	monthErr   error
	monthCalls []string
}

func (f *fakeUpstream) Player(context.Context, string) (chesscom.Player, error) {
	return f.player, f.playerErr
}

func (f *fakeUpstream) Stats(context.Context, string) (chesscom.Stats, error) {
	return chesscom.Stats{}, f.playerErr
}

func (f *fakeUpstream) Archives(context.Context, string) (chesscom.Archives, error) {
	return chesscom.Archives{}, f.playerErr
}

func (f *fakeUpstream) MonthGames(_ context.Context, _ string, year, month int) (chesscom.MonthGames, error) {
	if f.monthErr != nil {
		return chesscom.MonthGames{}, f.monthErr
	}
	key := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
	f.monthCalls = append(f.monthCalls, key)
	return f.months[key], nil
}

func phase5Server(st Store, opts ...Option) *Server {
	all := append([]Option{WithRateLimiter(&fakeLimiter{result: cache.Limit{Allowed: true}})}, opts...)
	server := New(config.Config{
		CORSOrigins:              []string{"http://localhost:3000"},
		JobMaxAttempts:           3,
		RateLimitPerMinute:       100,
		RateLimitStrictPerMinute: 5,
		RateLimitChatPerMinute:   10,
		RefreshCooldown:          time.Hour,
		StaleAfter:               24 * time.Hour,
	}, slog.New(slog.DiscardHandler), st, all...)
	server.clock = func() time.Time { return time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC) }
	return server
}

func currentAnalysis(body string) store.AnalysisRecord {
	return store.AnalysisRecord{
		ID: 3, PlayerID: 5,
		SchemaVersion:   analysis.SchemaVersion,
		ScoringVersion:  analysis.ScoringVersion,
		FeaturesVersion: analysis.FeaturesVersion,
		Result:          json.RawMessage(body),
	}
}

func TestAnalysisCacheReadAndMetadata(t *testing.T) {
	st := &fakeStore{playerErr: errors.New("store should not be called")}
	fc := &fakeCache{data: map[string][]byte{
		cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion, analysis.FeaturesVersion, "erik"): []byte(`{"as_of":"2026-12-06T10:00:00Z","card":{"ovr":72}}`),
	}}
	s := phase5Server(st, WithAnalysisCache(fc), WithCooldowns(&fakeCooldowns{ttl: 30 * time.Minute}))
	rec := doRequest(t, s, http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var doc map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["stale"] != false {
		t.Errorf("stale = %v, want false", doc["stale"])
	}
	if got, _ := doc["can_refresh_at"].(string); got != "2026-12-06T12:30:00Z" {
		t.Errorf("can_refresh_at = %v", doc["can_refresh_at"])
	}
	if doc["card"].(map[string]any)["ovr"] != float64(72) {
		t.Errorf("card = %v", doc["card"])
	}
}

func TestAnalysisCacheFailsOpenToStore(t *testing.T) {
	fc := &fakeCache{getErr: errors.New("redis down")}
	st := &fakeStore{player: store.Player{ID: 5}, analysis: currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`)}
	s := phase5Server(st, WithAnalysisCache(fc))
	rec := doRequest(t, s, http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if fc.sets != 1 {
		t.Errorf("cache writes = %d, want 1", fc.sets)
	}
}

func TestAnalyzeFailsClosedWhenLimiterUnavailable(t *testing.T) {
	s := phase5Server(&fakeStore{}, WithRateLimiter(&fakeLimiter{err: errors.New("redis down")}))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusServiceUnavailable || decodeError(t, rec).Code != "rate_limiter_unavailable" {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
}

func TestAnalyzeRateLimited(t *testing.T) {
	limiter := &fakeLimiter{result: cache.Limit{Allowed: false, RetryAfter: 30 * time.Second}}
	s := phase5Server(&fakeStore{}, WithRateLimiter(limiter))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusTooManyRequests || decodeError(t, rec).Code != "rate_limited" {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Retry-After"); got != "30" {
		t.Errorf("Retry-After = %q", got)
	}
}

func TestRefreshUpToDate(t *testing.T) {
	record := currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`)
	record.DataThrough = timePtr(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	st := &fakeStore{
		player:   store.Player{ID: 5, Username: "erik"},
		analysis: record,
	}
	up := &fakeUpstream{
		player: chesscom.Player{Username: "Erik"},
		months: map[string]chesscom.MonthGames{
			"2026-12": {Games: []chesscom.Game{{URL: "https://chess.com/game/1", TimeClass: "daily", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Unix()}}},
			"2026-11": {Games: []chesscom.Game{{URL: "https://chess.com/game/1", TimeClass: "daily", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC).Unix()}}},
		},
	}
	cd := &fakeCooldowns{acquire: true}
	s := phase5Server(st, WithUpstream(up), WithCooldowns(cd))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "up_to_date" {
		t.Errorf("body = %s", rec.Body)
	}
	if st.enqueued != nil {
		t.Error("up_to_date request enqueued a job")
	}
	if cd.released {
		t.Error("cooldown was released on a successful check")
	}
}

func TestRefreshEnqueuesWhenNewGamesExist(t *testing.T) {
	record := currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`)
	record.DataThrough = timePtr(time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC))
	st := &fakeStore{
		player:   store.Player{ID: 5, Username: "erik"},
		analysis: record,
	}
	up := &fakeUpstream{
		player: chesscom.Player{Username: "Erik"},
		months: map[string]chesscom.MonthGames{
			"2026-12": {Games: []chesscom.Game{{URL: "https://chess.com/game/2", TimeClass: "daily", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC).Unix()}}},
			"2026-11": {},
		},
	}
	s := phase5Server(st, WithUpstream(up), WithCooldowns(&fakeCooldowns{acquire: true}))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued == nil || st.enqueued.DedupeKey == nil || *st.enqueued.DedupeKey != "analyze:erik" {
		t.Errorf("enqueued = %+v", st.enqueued)
	}
}

func TestRefreshCooldown(t *testing.T) {
	cd := &fakeCooldowns{acquire: false, ttl: 90 * time.Second}
	s := phase5Server(&fakeStore{}, WithUpstream(&fakeUpstream{}), WithCooldowns(cd))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusTooManyRequests || decodeError(t, rec).Code != "refresh_cooldown" {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("Retry-After"); got != "90" {
		t.Errorf("Retry-After = %q", got)
	}
}

func TestRefreshReleasesCooldownOnUpstreamError(t *testing.T) {
	cd := &fakeCooldowns{acquire: true}
	up := &fakeUpstream{playerErr: chesscom.ErrPlayerNotFound}
	s := phase5Server(&fakeStore{}, WithUpstream(up), WithCooldowns(cd))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != "player_not_found" {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if !cd.released {
		t.Error("cooldown was not released after an upstream failure")
	}
}

func TestCompare(t *testing.T) {
	fc := &fakeCache{data: map[string][]byte{
		cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion, analysis.FeaturesVersion, "erik"):   []byte(`{"as_of":"2026-12-06T10:00:00Z","card":{"ovr":72}}`),
		cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion, analysis.FeaturesVersion, "magnus"): []byte(`{"as_of":"2026-12-06T10:00:00Z","card":{"ovr":99}}`),
	}}
	st := &fakeStore{playerErr: errors.New("store should not be called")}
	s := phase5Server(st, WithAnalysisCache(fc))
	rec := doRequest(t, s, http.MethodGet, "/api/v1/compare?a=erik&b=magnus")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var body map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["a"]["card"].(map[string]any)["ovr"] != float64(72) ||
		body["b"]["card"].(map[string]any)["ovr"] != float64(99) {
		t.Errorf("body = %s", rec.Body)
	}
}

func TestCompareNamesMissingSide(t *testing.T) {
	st := &fakeStore{
		playersByName: map[string]store.Player{
			"erik": {ID: 5, Username: "erik"},
		},
		analysesByName: map[string]store.AnalysisRecord{
			"erik": currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`),
		},
	}
	s := phase5Server(st)
	rec := doRequest(t, s, http.MethodGet, "/api/v1/compare?a=erik&b=missing")
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var envelope struct {
		Error struct {
			Details map[string]any `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	missing, _ := envelope.Error.Details["missing"].([]any)
	if len(missing) != 1 || missing[0] != "b" {
		t.Errorf("details = %v", envelope.Error.Details)
	}
}

func TestCompareRejectsSamePlayer(t *testing.T) {
	rec := doRequest(t, phase5Server(&fakeStore{}), http.MethodGet, "/api/v1/compare?a=erik&b=Erik")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "same_player") {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
}

func TestAnalysisNegativeCacheShortCircuits(t *testing.T) {
	key := cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion, analysis.FeaturesVersion, "erik")
	fc := &fakeCache{missing: map[string]bool{key: true}}
	st := &fakeStore{playerErr: errors.New("store should not be called")}
	s := phase5Server(st, WithAnalysisCache(fc))
	rec := doRequest(t, s, http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != "analysis_not_found" {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if st.playerCalls.Load() != 0 {
		t.Error("negative cache still hit the store")
	}
}

func TestAnalysisCacheHitBeatsNegativeMarker(t *testing.T) {
	key := cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion, analysis.FeaturesVersion, "erik")
	fc := &fakeCache{
		data:    map[string][]byte{key: []byte(`{"as_of":"2026-12-06T10:00:00Z"}`)},
		missing: map[string]bool{key: true},
	}
	st := &fakeStore{playerErr: errors.New("store should not be called")}
	s := phase5Server(st, WithAnalysisCache(fc))
	rec := doRequest(t, s, http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusOK {
		t.Fatalf("response = %d %s", rec.Code, rec.Body)
	}
	if st.playerCalls.Load() != 0 {
		t.Error("cache hit still hit the store")
	}
}

func TestAnalysisConcurrentMissesShareOneLoad(t *testing.T) {
	st := &fakeStore{
		player:        store.Player{ID: 5},
		analysis:      currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`),
		playerStarted: make(chan struct{}, 1),
		playerRelease: make(chan struct{}),
	}
	s := phase5Server(st)

	start := make(chan struct{})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			rec := doRequest(t, s, http.MethodGet, "/api/v1/players/erik/analysis")
			if rec.Code != http.StatusOK {
				t.Errorf("status = %d, body = %s", rec.Code, rec.Body)
			}
		}()
	}
	close(start)

	// Hold the first store read open briefly so the other goroutines can join
	// the shared load, then release it. The fixed wait only creates the
	// opportunity to coalesce; the assertion is on the store load count.
	<-st.playerStarted
	time.Sleep(100 * time.Millisecond)
	close(st.playerRelease)
	wg.Wait()
	if calls := st.playerCalls.Load(); calls != 1 {
		t.Errorf("store loads = %d, want 1", calls)
	}
}

func TestRefreshOldAnalysisEnqueuesWithoutMonthChecks(t *testing.T) {
	record := currentAnalysis(`{"as_of":"2026-06-30T10:00:00Z"}`)
	record.Window = json.RawMessage(`{"time_class":"blitz","from":"2025-07-01","to":"2026-06-30"}`)
	st := &fakeStore{
		player:   store.Player{ID: 5, Username: "erik"},
		analysis: record,
	}
	up := &fakeUpstream{player: chesscom.Player{Username: "Erik"}}
	s := phase5Server(st, WithUpstream(up), WithCooldowns(&fakeCooldowns{acquire: true}))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if len(up.monthCalls) != 0 {
		t.Errorf("month checks = %v, want none for a long gap", up.monthCalls)
	}
}

func TestRefreshChecksMonthsSinceStoredWindow(t *testing.T) {
	record := currentAnalysis(`{"as_of":"2026-11-30T10:00:00Z"}`)
	record.Window = json.RawMessage(`{"time_class":"blitz","from":"2025-12-01","to":"2026-11-30"}`)
	st := &fakeStore{
		player:   store.Player{ID: 5, Username: "erik"},
		analysis: record,
	}
	up := &fakeUpstream{
		player: chesscom.Player{Username: "Erik"},
		months: map[string]chesscom.MonthGames{
			"2026-11": {Games: []chesscom.Game{{URL: "https://chess.com/game/1", TimeClass: "blitz", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC).Unix()}}},
			"2026-12": {Games: []chesscom.Game{{URL: "https://chess.com/game/1", TimeClass: "blitz", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC).Unix()}}},
		},
	}
	s := phase5Server(st, WithUpstream(up), WithCooldowns(&fakeCooldowns{acquire: true}))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if len(up.monthCalls) != 2 {
		t.Errorf("month checks = %v, want November and December", up.monthCalls)
	}
}

func TestRefreshIgnoresOtherTimeClasses(t *testing.T) {
	record := currentAnalysis(`{"as_of":"2026-12-06T10:00:00Z"}`)
	record.Window = json.RawMessage(`{"time_class":"daily","from":"2025-12-01","to":"2026-12-05"}`)
	st := &fakeStore{
		player:   store.Player{ID: 5, Username: "erik"},
		analysis: record,
	}
	up := &fakeUpstream{
		player: chesscom.Player{Username: "Erik"},
		months: map[string]chesscom.MonthGames{
			"2026-12": {Games: []chesscom.Game{
				{URL: "https://chess.com/game/1", TimeClass: "daily", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC).Unix()},
				{URL: "https://chess.com/game/2", TimeClass: "blitz", Rules: "chess", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC).Unix()},
				{URL: "https://chess.com/game/3", TimeClass: "daily", Rules: "chess960", PGN: "1. e4", Rated: boolPtr(true), EndTime: time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC).Unix()},
			}},
		},
	}
	s := phase5Server(st, WithUpstream(up), WithCooldowns(&fakeCooldowns{acquire: true}))
	rec := doRequest(t, s, http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued != nil {
		t.Error("a blitz game triggered a daily refresh")
	}
}

func TestRefreshRequiresUpstream(t *testing.T) {
	rec := doRequest(t, phase5Server(&fakeStore{}), http.MethodPost, "/api/v1/players/erik/refresh")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}

func boolPtr(value bool) *bool { return &value }

func timePtr(t time.Time) *time.Time { return &t }
