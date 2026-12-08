package jobs

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

type fakeReanalyzeRepo struct {
	players  []store.Player
	latest   map[int64]store.AnalysisRecord
	facts    map[int64][]analysis.Fact
	inserted []store.AnalysisInput
}

func (f *fakeReanalyzeRepo) DistinctPlayerIDs(context.Context) ([]int64, error) {
	ids := make([]int64, 0, len(f.players))
	for _, player := range f.players {
		ids = append(ids, player.ID)
	}
	return ids, nil
}

func (f *fakeReanalyzeRepo) GetPlayerByID(_ context.Context, id int64) (store.Player, error) {
	for _, player := range f.players {
		if player.ID == id {
			return player, nil
		}
	}
	return store.Player{}, store.ErrNotFound
}

func (f *fakeReanalyzeRepo) LatestAnalysis(_ context.Context, playerID int64) (store.AnalysisRecord, error) {
	record, ok := f.latest[playerID]
	if !ok {
		return store.AnalysisRecord{}, store.ErrNotFound
	}
	return record, nil
}

func (f *fakeReanalyzeRepo) ListFacts(_ context.Context, playerID int64, _ string) ([]analysis.Fact, error) {
	return f.facts[playerID], nil
}

func (f *fakeReanalyzeRepo) InsertAnalysis(_ context.Context, in store.AnalysisInput) (store.AnalysisRecord, error) {
	f.inserted = append(f.inserted, in)
	return store.AnalysisRecord{ID: int64(len(f.inserted))}, nil
}

func reanalyzeFixture(t *testing.T, scoringVersion, featuresVersion int) (*fakeReanalyzeRepo, *Reanalyzer) {
	t.Helper()
	previous := analysis.PlayerAnalysis{
		SchemaVersion:  analysis.SchemaVersion,
		ScoringVersion: scoringVersion,
		Player:         analysis.Player{Username: "erik", DisplayUsername: "Erik"},
		Ratings:        analysis.Ratings{Current: 1500, Peak: 1600},
		Window: analysis.Window{
			TimeClass: "blitz", From: "2026-01-01", To: "2026-01-31",
			GamesAnalyzed: 1,
		},
		AsOf: "2026-02-01T00:00:00Z",
	}
	body, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeReanalyzeRepo{
		players: []store.Player{{ID: 5, Username: "erik"}},
		latest: map[int64]store.AnalysisRecord{
			5: {
				PlayerID: 5, SchemaVersion: analysis.SchemaVersion,
				ScoringVersion: scoringVersion, FeaturesVersion: featuresVersion, Result: body,
				DataThrough: ptrTime(time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)),
			},
		},
		facts: map[int64][]analysis.Fact{
			5: {{
				GameURL: "https://c/1", EndTime: time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC),
				TimeClass: "blitz", Color: analysis.White, Result: analysis.Win,
				FeaturesVersion: featuresVersion,
			}},
		},
	}
	scorer, err := analysis.DefaultScorer()
	if err != nil {
		t.Fatal(err)
	}
	reanalyzer := NewReanalyzer(repo, scorer, slog.New(slog.DiscardHandler), nil,
		func() time.Time { return time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC) })
	return repo, reanalyzer
}

func TestReanalyzeRescoresOldScoringVersion(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion-1, analysis.FeaturesVersion)
	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if summary.Rescored != 1 || len(repo.inserted) != 1 {
		t.Fatalf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
	if repo.inserted[0].ScoringVersion != analysis.ScoringVersion ||
		repo.inserted[0].PlayerID != 5 {
		t.Errorf("inserted = %+v", repo.inserted[0])
	}
	var result analysis.PlayerAnalysis
	if err := json.Unmarshal(repo.inserted[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Card.OVR == 0 || result.Window.GamesAnalyzed != 1 {
		t.Errorf("result = %+v", result)
	}
}

func TestReanalyzeSkipsCurrentVersions(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion, analysis.FeaturesVersion)
	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Current != 1 || len(repo.inserted) != 0 {
		t.Errorf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
}

func TestReanalyzeSkipsStaleFacts(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion-1, analysis.FeaturesVersion-1)
	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Stale != 1 || len(repo.inserted) != 0 {
		t.Errorf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
}

func TestReanalyzeDryRunDoesNotWrite(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion-1, analysis.FeaturesVersion)
	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rescored != 1 || len(repo.inserted) != 0 {
		t.Errorf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
}

func TestReanalyzeUsernameFilter(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion-1, analysis.FeaturesVersion)
	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{Username: "someone-else"})
	if err != nil {
		t.Fatal(err)
	}
	if summary.Rescored != 0 || len(repo.inserted) != 0 {
		t.Errorf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestReanalyzeExcludesFactsAfterDataThrough(t *testing.T) {
	repo, reanalyzer := reanalyzeFixture(t, analysis.ScoringVersion-1, analysis.FeaturesVersion)
	repo.facts[5] = append(repo.facts[5], analysis.Fact{
		GameURL: "https://c/later", EndTime: time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC),
		TimeClass: "blitz", Color: analysis.White, Result: analysis.Win,
		FeaturesVersion: analysis.FeaturesVersion,
	})

	summary, err := reanalyzer.Run(context.Background(), ReanalyzeOptions{})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if summary.Rescored != 1 || len(repo.inserted) != 1 {
		t.Fatalf("summary = %+v inserted = %d", summary, len(repo.inserted))
	}
	var result analysis.PlayerAnalysis
	if err := json.Unmarshal(repo.inserted[0].Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Window.GamesAnalyzed != 1 {
		t.Errorf("games analyzed = %d, want 1", result.Window.GamesAnalyzed)
	}
}
