package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/store/db"
)

// UpstreamEntry is a cached upstream HTTP response with its validators.
type UpstreamEntry struct {
	URL          string
	ETag         string
	LastModified string
	Body         []byte
	CheckedAt    time.Time
}

// GetUpstream returns a cached response and whether it exists.
func (s *Store) GetUpstream(ctx context.Context, url string) (UpstreamEntry, bool, error) {
	row, err := s.q.GetUpstreamCache(ctx, url)
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return UpstreamEntry{}, false, nil
		}
		return UpstreamEntry{}, false, fmt.Errorf("get upstream cache: %w", err)
	}
	return UpstreamEntry{
		URL:          row.Url,
		ETag:         derefString(row.Etag),
		LastModified: derefString(row.LastModified),
		Body:         row.Body,
		CheckedAt:    row.CheckedAt,
	}, true, nil
}

// PutUpstream stores or replaces a cached response.
func (s *Store) PutUpstream(ctx context.Context, entry UpstreamEntry) error {
	err := s.q.UpsertUpstreamCache(ctx, db.UpsertUpstreamCacheParams{
		Url:          entry.URL,
		Etag:         nullableString(entry.ETag),
		LastModified: nullableString(entry.LastModified),
		Body:         entry.Body,
		CheckedAt:    entry.CheckedAt,
	})
	if err != nil {
		return fmt.Errorf("put upstream cache: %w", err)
	}
	return nil
}

// TouchUpstream records a successful 304 check time.
func (s *Store) TouchUpstream(ctx context.Context, url string, at time.Time) error {
	if err := s.q.TouchUpstreamCache(ctx, db.TouchUpstreamCacheParams{Url: url, CheckedAt: at}); err != nil {
		return fmt.Errorf("touch upstream cache: %w", err)
	}
	return nil
}

func derefString(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

func nullableString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
