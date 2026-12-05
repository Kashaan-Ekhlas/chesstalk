package chesscom

import (
	"errors"
	"fmt"
	"time"
)

// Domain errors returned by the PubAPI client. Callers use errors.Is/As.
var (
	ErrPlayerNotFound = errors.New("player not found")
	ErrGone           = errors.New("resource permanently gone")
	ErrRateLimited    = errors.New("upstream rate limited")
	ErrBadResponse    = errors.New("bad upstream response")
)

// RateLimitError carries the upstream Retry-After hint.
type RateLimitError struct {
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("upstream rate limited; retry after %s", e.RetryAfter)
	}
	return "upstream rate limited"
}

// Is lets errors.Is(err, ErrRateLimited) succeed.
func (e *RateLimitError) Is(target error) bool { return target == ErrRateLimited }
