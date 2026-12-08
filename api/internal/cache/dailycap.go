package cache

import (
	"context"
	"time"
)

// DailyCap is a shared fixed-window budget for LLM requests. The window ends at
// the next UTC midnight, so every process sees the same reset point.
type DailyCap struct {
	r     *Redis
	limit int
	now   func() time.Time
}

// NewDailyCap returns a cap; a non-positive limit means unlimited.
func NewDailyCap(r *Redis, limit int) *DailyCap {
	return &DailyCap{r: r, limit: limit, now: time.Now}
}

// Allow records one request and reports whether it fits the daily budget. An
// error means the budget could not be checked; cost endpoints should fail
// closed in that case.
func (c *DailyCap) Allow(ctx context.Context) (bool, error) {
	if c == nil || c.r == nil || c.limit <= 0 {
		return true, nil
	}
	now := c.now().UTC()
	key := "llm:requests:" + now.Format("2006-01-02")
	window := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).
		AddDate(0, 0, 1).Sub(now)
	if window <= 0 {
		window = 24 * time.Hour
	}
	count, _, err := c.r.Increment(ctx, key, window)
	if err != nil {
		return false, err
	}
	return count <= int64(c.limit), nil
}
