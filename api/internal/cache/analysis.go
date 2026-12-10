package cache

import (
	"context"
	"strconv"
	"strings"
	"time"
)

// negativeTTL is how long a missing analysis is remembered. It is deliberately
// short: a queued analysis can finish seconds later.
const negativeTTL = 30 * time.Second

// AnalysisKey names one player's latest cached analysis (whatever time class
// it covers). Use AnalysisKeyForTimeClass when a request pinned a class.
func AnalysisKey(schema, scoring, features int, username string) string {
	return AnalysisKeyForTimeClass(schema, scoring, features, username, "")
}

// AnalysisKeyForTimeClass names a cached analysis for one explicit time class.
// An empty class means "latest"; the literal "all" keeps the key unambiguous.
func AnalysisKeyForTimeClass(schema, scoring, features int, username, timeClass string) string {
	class := strings.ToLower(strings.TrimSpace(timeClass))
	if class == "" {
		class = "all"
	}
	return "analysis:v" + strconv.Itoa(schema) +
		":s" + strconv.Itoa(scoring) +
		":f" + strconv.Itoa(features) +
		":" + strings.ToLower(strings.TrimSpace(username)) +
		":" + class
}

// Analyses is a read-through cache for serialised PlayerAnalysis documents.
type Analyses struct {
	r   *Redis
	ttl time.Duration
}

// NewAnalyses returns an analysis cache with the configured TTL.
func NewAnalyses(r *Redis, ttl time.Duration) *Analyses {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &Analyses{r: r, ttl: ttl}
}

// Get returns a cached analysis.
func (a *Analyses) Get(ctx context.Context, key string) (body []byte, ok bool, err error) {
	return a.r.Get(ctx, key)
}

// Set stores an analysis and clears any negative marker, so a just-finished
// job is readable immediately after the write.
func (a *Analyses) Set(ctx context.Context, key string, body []byte) error {
	if err := a.r.Set(ctx, key, body, a.ttl); err != nil {
		return err
	}
	return a.r.Delete(ctx, key+":miss")
}

// SetIfAbsent fills a cache miss without overwriting a value published by a
// worker in the meantime. Read-through fills use this so a slow API read can
// never replace a newer completed analysis.
func (a *Analyses) SetIfAbsent(ctx context.Context, key string, body []byte) error {
	ok, err := a.r.SetNX(ctx, key, body, a.ttl)
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	return a.r.Delete(ctx, key+":miss")
}

// Delete removes an analysis.
func (a *Analyses) Delete(ctx context.Context, key string) error {
	return a.r.Delete(ctx, key)
}

// MarkMissing remembers that no analysis exists for a short time.
func (a *Analyses) MarkMissing(ctx context.Context, key string) error {
	return a.r.Set(ctx, key+":miss", []byte{'1'}, negativeTTL)
}

// Missing reports whether a recent lookup found no analysis.
func (a *Analyses) Missing(ctx context.Context, key string) (bool, error) {
	return a.r.Exists(ctx, key+":miss")
}

// Limiter applies a fixed-window per-identity limit.
type Limiter struct {
	r      *Redis
	window time.Duration
}

// NewLimiter returns a limiter with the given window (normally one minute).
func NewLimiter(r *Redis, window time.Duration) *Limiter {
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{r: r, window: window}
}

// Allow counts one hit for bucket/identity and reports whether it is within
// limit.
func (l *Limiter) Allow(ctx context.Context, bucket, identity string, limit int) (Limit, error) {
	key := "rl:" + bucket + ":" + identity
	count, retryAfter, err := l.r.Increment(ctx, key, l.window)
	if err != nil {
		return Limit{}, err
	}
	if limit <= 0 {
		limit = 1
	}
	return Limit{
		Allowed:    count <= int64(limit),
		Remaining:  max(0, limit-int(count)),
		RetryAfter: retryAfter,
	}, nil
}

// Cooldowns stores per-player refresh cooldowns.
type Cooldowns struct {
	r *Redis
}

// NewCooldowns returns a cooldown store.
func NewCooldowns(r *Redis) *Cooldowns { return &Cooldowns{r: r} }

// Acquire claims the cooldown key if it is free.
func (c *Cooldowns) Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.r.SetNX(ctx, key, []byte{'1'}, ttl)
}

// TTL returns the remaining cooldown.
func (c *Cooldowns) TTL(ctx context.Context, key string) (time.Duration, error) {
	return c.r.TTL(ctx, key)
}

// Release clears the cooldown, used when the upstream check failed before the
// cooldown should count.
func (c *Cooldowns) Release(ctx context.Context, key string) error {
	return c.r.Delete(ctx, key)
}

// RefreshKey names a player's refresh cooldown.
func RefreshKey(username string) string {
	return "refresh:" + strings.ToLower(strings.TrimSpace(username))
}

// RefreshKeyForTimeClass scopes a cooldown to one time class. An empty class
// keeps the legacy per-player key used for the latest/automatic analysis.
func RefreshKeyForTimeClass(username, timeClass string) string {
	key := RefreshKey(username)
	class := strings.ToLower(strings.TrimSpace(timeClass))
	if class != "" {
		key += ":" + class
	}
	return key
}
