// Package jobs implements the asynchronous analysis pipeline and its
// Postgres-backed worker.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// NewAnalyzeHandler adapts the analysis pipeline to a job handler.
func NewAnalyzeHandler(pipeline *Pipeline) Handler {
	return func(ctx context.Context, job store.Job, progress ProgressFunc) (json.RawMessage, error) {
		var payload AnalyzePayload
		if err := json.Unmarshal(job.Payload, &payload); err != nil {
			return nil, fmt.Errorf("decode analyze payload: %w", err)
		}
		result, err := pipeline.Analyze(ctx, payload.Username, payload.TimeClass, progress)
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}
}
