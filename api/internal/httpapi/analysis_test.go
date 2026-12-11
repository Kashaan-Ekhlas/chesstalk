package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

type fakeStore struct {
	player         store.Player
	playerErr      error
	analysis       store.AnalysisRecord
	analysisErr    error
	playersByName  map[string]store.Player
	analysesByName map[string]store.AnalysisRecord
	job            store.Job
	jobErr         error
	enqueued       *store.EnqueueInput
	enqueueErr     error
	feedbackCall   int
	playerCalls    atomic.Int32
	playerStarted  chan struct{}
	playerRelease  chan struct{}
}

func (f *fakeStore) Ping(context.Context) error { return nil }

func (f *fakeStore) InsertFeedback(context.Context, string, *int) (int64, error) {
	f.feedbackCall++
	return 1, nil
}

func (f *fakeStore) GetPlayerByUsername(_ context.Context, username string) (store.Player, error) {
	f.playerCalls.Add(1)
	if f.playerStarted != nil {
		select {
		case f.playerStarted <- struct{}{}:
		default:
		}
	}
	if f.playerRelease != nil {
		<-f.playerRelease
	}
	if f.playersByName != nil {
		player, ok := f.playersByName[strings.ToLower(username)]
		if !ok {
			return store.Player{}, store.ErrNotFound
		}
		return player, nil
	}
	return f.player, f.playerErr
}

func (f *fakeStore) LatestAnalysis(_ context.Context, playerID int64) (store.AnalysisRecord, error) {
	return f.latestAnalysis(playerID, "")
}

func (f *fakeStore) LatestAnalysisForTimeClass(_ context.Context, playerID int64, timeClass string) (store.AnalysisRecord, error) {
	return f.latestAnalysis(playerID, timeClass)
}

func (f *fakeStore) latestAnalysis(playerID int64, timeClass string) (store.AnalysisRecord, error) {
	if f.analysesByName != nil {
		for name, record := range f.analysesByName {
			if f.playersByName[name].ID != playerID {
				continue
			}
			if timeClass != "" {
				var window analysis.Window
				if err := json.Unmarshal(record.Window, &window); err != nil || window.TimeClass != timeClass {
					return store.AnalysisRecord{}, store.ErrNotFound
				}
			}
			return record, nil
		}
		return store.AnalysisRecord{}, store.ErrNotFound
	}
	return f.analysis, f.analysisErr
}

func (f *fakeStore) EnqueueJob(_ context.Context, in store.EnqueueInput) (store.Job, error) {
	if f.enqueueErr != nil {
		return store.Job{}, f.enqueueErr
	}
	f.enqueued = &in
	job := f.job
	job.ID = 11
	job.Kind = in.Kind
	job.Payload = in.Payload
	job.DedupeKey = in.DedupeKey
	job.Status = store.JobQueued
	job.MaxAttempts = in.MaxAttempts
	job.Progress = json.RawMessage(`{}`)
	return job, nil
}

func (f *fakeStore) GetJob(context.Context, int64) (store.Job, error) {
	return f.job, f.jobErr
}

func apiServer(st Store) *Server {
	return New(config.Config{
		CORSOrigins:              []string{"http://localhost:3000"},
		JobMaxAttempts:           3,
		RateLimitPerMinute:       100,
		RateLimitStrictPerMinute: 5,
	}, slog.New(slog.DiscardHandler), st,
		WithRateLimiter(&fakeLimiter{result: cache.Limit{Allowed: true}}))
}

func doRequest(t *testing.T, s *Server, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, http.NoBody)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var envelope errorEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error envelope: %v (body %s)", err, rec.Body)
	}
	return envelope.Error
}

func TestAnalyzeEnqueuesFirstAnalysis(t *testing.T) {
	st := &fakeStore{playerErr: store.ErrNotFound}
	rec := doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/Erik/analyze")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued == nil {
		t.Fatal("no job enqueued")
	}
	if st.enqueued.Kind != "analyze" || st.enqueued.DedupeKey == nil || *st.enqueued.DedupeKey != "analyze:erik" {
		t.Errorf("enqueue input = %+v", st.enqueued)
	}
	var payload struct {
		Username string `json:"username"`
	}
	if err := json.Unmarshal(st.enqueued.Payload, &payload); err != nil {
		t.Fatalf("payload = %s", st.enqueued.Payload)
	}
	if payload.Username != "Erik" {
		t.Errorf("payload username = %q", payload.Username)
	}
	var view jobView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode job view: %v", err)
	}
	if view.ID != 11 || view.Status != store.JobQueued {
		t.Errorf("job view = %+v", view)
	}
}

func TestRepairAnalysisBodyRewritesOldReport(t *testing.T) {
	doc := analysis.PlayerAnalysis{
		Player:     analysis.Player{Username: "erik", DisplayUsername: "Erik"},
		Window:     analysis.Window{TimeClass: "blitz", GamesAnalyzed: 200},
		Confidence: analysis.Confidence{Level: "medium"},
		Insights: &analysis.Insights{
			Summary:   "Hello Erik, welcome back.",
			Playstyle: "Your confidence is medium. Patient, then sharp.",
		},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	repairedBody := repairAnalysisBody(body, time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC))
	var repaired analysis.PlayerAnalysis
	if err := json.Unmarshal(repairedBody, &repaired); err != nil {
		t.Fatalf("repaired body = %s", repairedBody)
	}
	want := `We analysed 200 of your blitz games and built this card with medium confidence.`
	if repaired.Insights == nil || repaired.Insights.Summary != want {
		t.Errorf("summary = %+v", repaired.Insights)
	}
	if strings.Contains(strings.ToLower(repaired.Insights.Playstyle), "confidence") {
		t.Errorf("playstyle = %q", repaired.Insights.Playstyle)
	}
	if !strings.Contains(repaired.Insights.Playstyle, "Patient, then sharp.") {
		t.Errorf("playstyle lost content: %q", repaired.Insights.Playstyle)
	}
}

func TestAnalyzePinsRequestedTimeClass(t *testing.T) {
	st := &fakeStore{playerErr: store.ErrNotFound}
	rec := doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/Erik/analyze?time_class=blitz")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued == nil {
		t.Fatal("no job enqueued")
	}
	if st.enqueued.DedupeKey == nil || *st.enqueued.DedupeKey != "analyze:erik:blitz" {
		t.Errorf("dedupe key = %v", st.enqueued.DedupeKey)
	}
	var payload struct {
		Username  string `json:"username"`
		TimeClass string `json:"time_class"`
	}
	if err := json.Unmarshal(st.enqueued.Payload, &payload); err != nil {
		t.Fatalf("payload = %s", st.enqueued.Payload)
	}
	if payload.Username != "Erik" || payload.TimeClass != "blitz" {
		t.Errorf("payload = %+v", payload)
	}
}

func TestAnalyzeRejectsInvalidTimeClass(t *testing.T) {
	st := &fakeStore{}
	rec := doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/Erik/analyze?time_class=classical")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued != nil {
		t.Fatal("invalid class was enqueued")
	}
	if got := decodeError(t, rec).Code; got != "invalid_time_class" {
		t.Errorf("code = %q", got)
	}
}

func TestAnalyzeReturnsCurrentAnalysis(t *testing.T) {
	st := &fakeStore{
		player: store.Player{ID: 5, Username: "erik"},
		analysis: store.AnalysisRecord{
			ID: 3, PlayerID: 5,
			SchemaVersion:   analysis.SchemaVersion,
			ScoringVersion:  analysis.ScoringVersion,
			FeaturesVersion: analysis.FeaturesVersion,
			Result:          json.RawMessage(`{"schema_version":1,"player":{"username":"erik"}}`),
		},
	}
	rec := doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued != nil {
		t.Error("current analysis was enqueued again")
	}
	if !strings.Contains(rec.Body.String(), `"username":"erik"`) {
		t.Errorf("body = %s", rec.Body)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("content type = %q", got)
	}
}

func TestAnalyzeRequeuesStaleVersions(t *testing.T) {
	st := &fakeStore{
		player: store.Player{ID: 5, Username: "erik"},
		analysis: store.AnalysisRecord{
			ScoringVersion:  analysis.ScoringVersion - 1,
			FeaturesVersion: analysis.FeaturesVersion,
			Result:          json.RawMessage(`{}`),
		},
	}
	rec := doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	if st.enqueued == nil {
		t.Error("stale analysis was not requeued")
	}
}

func TestAnalyzeFailures(t *testing.T) {
	rec := doRequest(t, apiServer(&fakeStore{}), http.MethodPost, "/api/v1/players/bad%20name/analyze")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid username status = %d", rec.Code)
	}
	if got := decodeError(t, rec); got.Code != "invalid_username" {
		t.Errorf("error code = %q", got.Code)
	}

	st := &fakeStore{playerErr: store.ErrNotFound, enqueueErr: errors.New("db down")}
	rec = doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("enqueue failure status = %d", rec.Code)
	}

	st = &fakeStore{playerErr: errors.New("db down")}
	rec = doRequest(t, apiServer(st), http.MethodPost, "/api/v1/players/erik/analyze")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("player failure status = %d", rec.Code)
	}
}

func TestJobStatus(t *testing.T) {
	progress := json.RawMessage(`{"phase":"facts","games_processed":3}`)
	result := json.RawMessage(`{"analysis_id":9}`)
	st := &fakeStore{job: store.Job{
		ID: 7, Kind: "analyze", Status: store.JobSucceeded,
		Attempts: 1, MaxAttempts: 3, Progress: progress, Result: result,
		CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 1, 1, 0, 0, 1, 0, time.UTC),
	}}
	rec := doRequest(t, apiServer(st), http.MethodGet, "/api/v1/jobs/7")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var view jobView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if view.ID != 7 || view.Status != store.JobSucceeded || string(view.Result) != string(result) {
		t.Errorf("view = %+v", view)
	}
	if view.CreatedAt != "2026-01-01T00:00:00Z" {
		t.Errorf("created at = %q", view.CreatedAt)
	}

	if rec := doRequest(t, apiServer(st), http.MethodGet, "/api/v1/jobs/nope"); rec.Code != http.StatusBadRequest {
		t.Errorf("invalid id status = %d", rec.Code)
	}
	st.jobErr = store.ErrNotFound
	rec = doRequest(t, apiServer(st), http.MethodGet, "/api/v1/jobs/8")
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != "job_not_found" {
		t.Errorf("missing job = %d %s", rec.Code, rec.Body)
	}
}

func TestLatestAnalysis(t *testing.T) {
	st := &fakeStore{
		player: store.Player{ID: 5},
		analysis: store.AnalysisRecord{
			SchemaVersion:   analysis.SchemaVersion,
			ScoringVersion:  analysis.ScoringVersion,
			FeaturesVersion: analysis.FeaturesVersion,
			Result:          json.RawMessage(`{"card":{"ovr":72}}`),
		},
	}
	rec := doRequest(t, apiServer(st), http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ovr":72`) {
		t.Fatalf("analysis response = %d %s", rec.Code, rec.Body)
	}

	st = &fakeStore{playerErr: store.ErrNotFound}
	rec = doRequest(t, apiServer(st), http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != "player_not_found" {
		t.Errorf("missing player = %d %s", rec.Code, rec.Body)
	}

	st = &fakeStore{player: store.Player{ID: 5}, analysisErr: store.ErrNotFound}
	rec = doRequest(t, apiServer(st), http.MethodGet, "/api/v1/players/erik/analysis")
	if rec.Code != http.StatusNotFound || decodeError(t, rec).Code != "analysis_not_found" {
		t.Errorf("missing analysis = %d %s", rec.Code, rec.Body)
	}
}

func TestRouteTableHasNoConflicts(t *testing.T) {
	// Constructing the server panics if patterns conflict.
	if s := apiServer(&fakeStore{}); s.Handler() == nil {
		t.Fatal("nil handler")
	}
}
