// Package chesscom implements a polite client for the documented Chess.com
// Published-Data API. See client.go for the serial and retry rules.
package chesscom

import (
	"context"
	"sync"
	"time"
)

// MemoryCache is an in-process Cache implementation for tests and the live
// probe. It is not used by the API or worker, which persist conditional-GET
// state in Postgres.
type MemoryCache struct {
	mu      sync.RWMutex
	entries map[string]CachedResponse
}

// NewMemoryCache returns an empty in-memory cache.
func NewMemoryCache() *MemoryCache {
	return &MemoryCache{entries: make(map[string]CachedResponse)}
}

// Get returns a cached response if present.
func (m *MemoryCache) Get(_ context.Context, rawURL string) (CachedResponse, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	entry, ok := m.entries[rawURL]
	return entry, ok, nil
}

// Put stores a response.
func (m *MemoryCache) Put(_ context.Context, rawURL string, resp CachedResponse) error {
	clone := CachedResponse{
		ETag: resp.ETag, LastModified: resp.LastModified,
		Body: append([]byte(nil), resp.Body...), CheckedAt: resp.CheckedAt,
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[rawURL] = clone
	return nil
}

// Touch records a 304 check time.
func (m *MemoryCache) Touch(_ context.Context, rawURL string, checkedAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if entry, ok := m.entries[rawURL]; ok {
		entry.CheckedAt = checkedAt
		m.entries[rawURL] = entry
	}
	return nil
}
