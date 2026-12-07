package store

import (
	"context"
	"fmt"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// InsertFeedback stores demo feedback.
func (s *Store) InsertFeedback(ctx context.Context, message string, rating *int) (int64, error) {
	var r *int32
	if rating != nil {
		v := safeInt32(*rating)
		r = &v
	}
	row, err := s.q.InsertFeedback(ctx, db.InsertFeedbackParams{Message: message, Rating: r})
	if err != nil {
		return 0, fmt.Errorf("insert feedback: %w", err)
	}
	return row.ID, nil
}

// RecordLLMUsage records token usage for cost accounting.
func (s *Store) RecordLLMUsage(ctx context.Context, kind, model string, promptTokens, outputTokens int) error {
	err := s.q.InsertLLMUsage(ctx, db.InsertLLMUsageParams{
		Kind: kind, Model: model,
		PromptTokens: safeInt32(promptTokens), OutputTokens: safeInt32(outputTokens),
	})
	if err != nil {
		return fmt.Errorf("record llm usage: %w", err)
	}
	return nil
}

// LLMRequestsSince counts LLM requests since a timestamp (daily cap).
func (s *Store) LLMRequestsSince(ctx context.Context, since time.Time) (int, error) {
	n, err := s.q.CountLLMUsageSince(ctx, since)
	if err != nil {
		return 0, fmt.Errorf("count llm usage: %w", err)
	}
	return int(n), nil
}
