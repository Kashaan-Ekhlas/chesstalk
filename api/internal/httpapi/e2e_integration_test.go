//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/jobs"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

const e2eUsername = "iteste2e"

const e2ePGN = `[Event "Live Chess"]
[Site "Chess.com"]
[Date "2026.01.01"]
[White "iteste2e"]
[Black "opponent"]
[Result "1-0"]
[TimeControl "300+2"]

1. e4 e5 2. Nf3 Nc6 3. Bb5 a6 1-0
`

type e2eUpstream struct{}

func (e2eUpstream) Player(context.Context, string) (chesscom.Player, error) {
	return chesscom.Player{
		PlayerID: 9001, Username: "iteste2e", URL: "https://www.chess.com/member/iteste2e",
		Country: "https://api.chess.com/pub/country/US", Joined: 1600000000, Status: "basic",
	}, nil
}

func (e2eUpstream) Stats(context.Context, string) (chesscom.Stats, error) {
	return chesscom.Stats{ChessBlitz: &chesscom.TimeClassStats{
		Last: &chesscom.Rating{Rating: 1500},
		Best: &chesscom.Rating{Rating: 1600},
	}}, nil
}

func (e2eUpstream) Archives(context.Context, string) (chesscom.Archives, error) {
	return chesscom.Archives{Archives: []string{
		"https://api.chess.com/pub/player/iteste2e/games/2026/01",
	}}, nil
}

func (e2eUpstream) MonthGames(context.Context, string, int, int) (chesscom.MonthGames, error) {
	rated := true
	return chesscom.MonthGames{Games: []chesscom.Game{
		{
			URL: "https://www.chess.com/game/live/1", PGN: e2ePGN,
			TimeClass: "blitz", Rules: "chess", Rated: &rated, EndTime: 1767225600,
			White: chesscom.Side{Username: "iteste2e", Result: "win", Rating: 1500},
			Black: chesscom.Side{Username: "opponent", Result: "resigned", Rating: 1480},
		},
		{
			URL: "https://www.chess.com/game/live/2", PGN: e2ePGN,
			TimeClass: "blitz", Rules: "chess", Rated: &rated, EndTime: 1767229200,
			White: chesscom.Side{Username: "opponent", Result: "resigned", Rating: 1490},
			Black: chesscom.Side{Username: "iteste2e", Result: "win", Rating: 1505},
		},
	}}, nil
}

func e2eStore(t *testing.T) *store.Store {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := store.Migrate(ctx, dsn); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(st.Close)
	cleanup := func() {
		_, _ = st.Pool().Exec(ctx, "DELETE FROM jobs WHERE dedupe_key = $1", "analyze:"+e2eUsername)
		_, _ = st.DeletePlayerByUsername(ctx, e2eUsername)
	}
	cleanup()
	t.Cleanup(cleanup)
	return st
}

func TestE2EAnalyzeAndFetch(t *testing.T) {
	st := e2eStore(t)
	cfg := config.Config{
		CORSOrigins:              []string{"http://localhost:3000"},
		JobMaxAttempts:           2,
		JobPollInterval:          5 * time.Millisecond,
		JobVisibilityTimeout:     2 * time.Second,
		WorkerConcurrency:        1,
		AnalysisWindowMonths:     1,
		AnalysisMaxGames:         100,
		RateLimitPerMinute:       100,
		RateLimitStrictPerMinute: 5,
	}
	log := slog.New(slog.DiscardHandler)
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		t.Fatalf("scorer: %v", err)
	}
	pipeline := jobs.NewPipeline(cfg, st, e2eUpstream{}, scorer, log, nil)
	worker := jobs.NewWorker(cfg, st, map[string]jobs.Handler{
		jobs.KindAnalyze: jobs.NewAnalyzeHandler(pipeline),
	}, log)
	ctx, cancel := context.WithCancel(context.Background())
	workerDone := make(chan error, 1)
	go func() { workerDone <- worker.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-workerDone:
		case <-time.After(5 * time.Second):
			t.Error("worker did not stop")
		}
	}()

	server := httptest.NewServer(New(cfg, log, st,
		WithRateLimiter(&fakeLimiter{result: cache.Limit{Allowed: true}})).Handler())
	defer server.Close()

	resp, err := http.Post(server.URL+"/api/v1/players/"+e2eUsername+"/analyze", "application/json", http.NoBody)
	if err != nil {
		t.Fatalf("POST analyze: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("analyze status = %d: %s", resp.StatusCode, body)
	}
	var job jobView
	if err := json.NewDecoder(resp.Body).Decode(&job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	if job.ID == 0 {
		t.Fatal("job id is zero")
	}

	deadline := time.Now().Add(15 * time.Second)
	for {
		statusResp, err := http.Get(fmt.Sprintf("%s/api/v1/jobs/%d", server.URL, job.ID))
		if err != nil {
			t.Fatalf("GET job: %v", err)
		}
		var current jobView
		if err := json.NewDecoder(statusResp.Body).Decode(&current); err != nil {
			statusResp.Body.Close()
			t.Fatalf("decode job status: %v", err)
		}
		statusResp.Body.Close()
		if current.Status == store.JobSucceeded {
			break
		}
		if current.Status == store.JobFailed {
			t.Fatalf("job failed: %s", current.Error)
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not finish; last status = %+v", current)
		}
		time.Sleep(20 * time.Millisecond)
	}

	analysisResp, err := http.Get(server.URL + "/api/v1/players/" + e2eUsername + "/analysis")
	if err != nil {
		t.Fatalf("GET analysis: %v", err)
	}
	defer analysisResp.Body.Close()
	if analysisResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(analysisResp.Body)
		t.Fatalf("analysis status = %d: %s", analysisResp.StatusCode, body)
	}
	var result analysis.PlayerAnalysis
	if err := json.NewDecoder(analysisResp.Body).Decode(&result); err != nil {
		t.Fatalf("decode analysis: %v", err)
	}
	if result.Player.Username != e2eUsername || result.Window.GamesAnalyzed != 2 {
		t.Errorf("analysis = username %q, games %d", result.Player.Username, result.Window.GamesAnalyzed)
	}
	if result.Card.OVR <= 0 || len(result.Radar) != 6 {
		t.Errorf("card/radar = %+v, %d axes", result.Card, len(result.Radar))
	}
	if result.Ratings.Current != 1500 {
		t.Errorf("rating = %d", result.Ratings.Current)
	}

	// A second POST returns the current analysis instead of queueing again.
	second, err := http.Post(server.URL+"/api/v1/players/"+e2eUsername+"/analyze", "application/json", http.NoBody)
	if err != nil {
		t.Fatalf("second POST: %v", err)
	}
	defer second.Body.Close()
	if second.StatusCode != http.StatusOK {
		t.Fatalf("second analyze status = %d", second.StatusCode)
	}
	body, _ := io.ReadAll(second.Body)
	if !strings.Contains(string(body), `"schema_version"`) {
		t.Errorf("second response = %s", body)
	}
}
