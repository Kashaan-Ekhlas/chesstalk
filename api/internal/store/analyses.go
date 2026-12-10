package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// AnalysisRecord is an append-only analysis snapshot.
type AnalysisRecord struct {
	ID              int64
	PlayerID        int64
	SchemaVersion   int
	ScoringVersion  int
	FeaturesVersion int
	Window          json.RawMessage
	AsOf            time.Time
	DataThrough     *time.Time
	Result          json.RawMessage
	Insights        json.RawMessage
	LLMModel        *string
	PromptVersion   *string
	CreatedAt       time.Time
}

// AnalysisInput is the insert payload for an analysis.
type AnalysisInput struct {
	PlayerID        int64
	SchemaVersion   int
	ScoringVersion  int
	FeaturesVersion int
	Window          json.RawMessage
	AsOf            time.Time
	DataThrough     *time.Time
	Result          json.RawMessage
	Insights        json.RawMessage
	LLMModel        *string
	PromptVersion   *string
}

// InsertAnalysis stores a new analysis snapshot.
func (s *Store) InsertAnalysis(ctx context.Context, in AnalysisInput) (AnalysisRecord, error) {
	row, err := s.q.InsertAnalysis(ctx, db.InsertAnalysisParams{
		PlayerID:        in.PlayerID,
		SchemaVersion:   safeInt32(in.SchemaVersion),
		ScoringVersion:  safeInt32(in.ScoringVersion),
		FeaturesVersion: safeInt32(in.FeaturesVersion),
		WindowInfo:      in.Window,
		AsOf:            in.AsOf.UTC(),
		DataThrough:     in.DataThrough,
		Result:          in.Result,
		Insights:        in.Insights,
		LlmModel:        in.LLMModel,
		PromptVersion:   in.PromptVersion,
	})
	if err != nil {
		return AnalysisRecord{}, fmt.Errorf("insert analysis: %w", err)
	}
	return toAnalysis(row), nil
}

// LatestAnalysis returns the newest analysis for a player.
func (s *Store) LatestAnalysis(ctx context.Context, playerID int64) (AnalysisRecord, error) {
	return s.LatestAnalysisForTimeClass(ctx, playerID, "")
}

// LatestAnalysisForTimeClass returns the newest analysis for one time class,
// or the newest analysis of any class when timeClass is empty.
func (s *Store) LatestAnalysisForTimeClass(ctx context.Context, playerID int64, timeClass string) (AnalysisRecord, error) {
	row, err := s.q.LatestAnalysisByPlayerTimeClass(ctx, db.LatestAnalysisByPlayerTimeClassParams{
		PlayerID:  playerID,
		TimeClass: strings.ToLower(strings.TrimSpace(timeClass)),
	})
	if err != nil {
		return AnalysisRecord{}, fmt.Errorf("latest analysis: %w", mapErr(err))
	}
	return toAnalysis(row), nil
}

// GetAnalysis returns one analysis by id.
func (s *Store) GetAnalysis(ctx context.Context, id int64) (AnalysisRecord, error) {
	row, err := s.q.GetAnalysisByID(ctx, id)
	if err != nil {
		return AnalysisRecord{}, fmt.Errorf("get analysis %d: %w", id, mapErr(err))
	}
	return toAnalysis(row), nil
}

func safeInt32(v int) int32 {
	if v > 1<<31-1 {
		return 1<<31 - 1
	}
	if v < -1<<31 {
		return -1 << 31
	}
	return int32(v)
}

func toAnalysis(a db.Analysis) AnalysisRecord {
	return AnalysisRecord{
		ID: a.ID, PlayerID: a.PlayerID,
		SchemaVersion: int(a.SchemaVersion), ScoringVersion: int(a.ScoringVersion),
		FeaturesVersion: int(a.FeaturesVersion), Window: json.RawMessage(a.WindowInfo),
		AsOf: a.AsOf, DataThrough: a.DataThrough, Result: json.RawMessage(a.Result),
		Insights: json.RawMessage(a.Insights), LLMModel: a.LlmModel,
		PromptVersion: a.PromptVersion, CreatedAt: a.CreatedAt,
	}
}
