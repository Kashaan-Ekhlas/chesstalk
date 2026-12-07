// Package cache contains the Redis read-through cache (analysis results, rate
// limits, refresh cooldowns) and the Postgres-backed upstream HTTP cache
// adapter used by the PubAPI client.
package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// Upstream adapts the Postgres upstream_cache repository to chesscom.Cache.
type Upstream struct {
	st *store.Store
}

// NewUpstream returns a Postgres-backed conditional-GET cache.
func NewUpstream(st *store.Store) *Upstream { return &Upstream{st: st} }

// Get returns a stored upstream response.
func (u *Upstream) Get(ctx context.Context, rawURL string) (chesscom.CachedResponse, bool, error) {
	entry, ok, err := u.st.GetUpstream(ctx, rawURL)
	if err != nil {
		return chesscom.CachedResponse{}, false, fmt.Errorf("get upstream cache: %w", err)
	}
	if !ok {
		return chesscom.CachedResponse{}, false, nil
	}
	return chesscom.CachedResponse{
		ETag:         entry.ETag,
		LastModified: entry.LastModified,
		Body:         entry.Body,
		CheckedAt:    entry.CheckedAt,
	}, true, nil
}

// Put stores a response and its validators.
func (u *Upstream) Put(ctx context.Context, rawURL string, resp chesscom.CachedResponse) error {
	err := u.st.PutUpstream(ctx, store.UpstreamEntry{
		URL:          rawURL,
		ETag:         resp.ETag,
		LastModified: resp.LastModified,
		Body:         resp.Body,
		CheckedAt:    resp.CheckedAt,
	})
	if err != nil {
		return fmt.Errorf("put upstream cache: %w", err)
	}
	return nil
}

// Touch records a 304 check without rewriting the body.
func (u *Upstream) Touch(ctx context.Context, rawURL string, checkedAt time.Time) error {
	if err := u.st.TouchUpstream(ctx, rawURL, checkedAt); err != nil {
		return fmt.Errorf("touch upstream cache: %w", err)
	}
	return nil
}
