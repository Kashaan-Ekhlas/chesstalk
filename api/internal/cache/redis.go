// Package cache implements the Redis read-through analysis cache, per-IP rate
// limits and refresh cooldowns. All cache failures are returned to the caller;
// the HTTP layer decides whether a given route fails open or closed.
package cache

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Limit is the outcome of one rate-limit check.
type Limit struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

// Redis owns a go-redis client.
type Redis struct {
	client *redis.Client
}

// OpenRedis parses a Redis URL and returns a client. It does not connect;
// callers ping if they want an eager health check.
func OpenRedis(rawURL string) (*Redis, error) {
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse redis url: %w", err)
	}
	return &Redis{client: redis.NewClient(opts)}, nil
}

// NewRedis wraps an existing client (used by tests).
func NewRedis(client *redis.Client) *Redis { return &Redis{client: client} }

// Close releases the client.
func (r *Redis) Close() error { return r.client.Close() }

// Ping checks connectivity.
func (r *Redis) Ping(ctx context.Context) error {
	if err := r.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

// Get returns a cached value, reporting whether it was present.
func (r *Redis) Get(ctx context.Context, key string) (body []byte, ok bool, err error) {
	value, err := r.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get %q: %w", key, err)
	}
	return value, true, nil
}

// Set stores a value with a TTL. A non-positive TTL stores without expiry.
func (r *Redis) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if err := r.client.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("set %q: %w", key, err)
	}
	return nil
}

// SetNX stores a value only when the key is absent.
func (r *Redis) SetNX(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	ok, err := r.client.SetNX(ctx, key, value, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("setnx %q: %w", key, err)
	}
	return ok, nil
}

// Delete removes keys.
func (r *Redis) Delete(ctx context.Context, keys ...string) error {
	if err := r.client.Del(ctx, keys...).Err(); err != nil {
		return fmt.Errorf("delete keys: %w", err)
	}
	return nil
}

// TTL returns the remaining lifetime; zero means the key is absent.
func (r *Redis) TTL(ctx context.Context, key string) (time.Duration, error) {
	ttl, err := r.client.TTL(ctx, key).Result()
	if err != nil {
		return 0, fmt.Errorf("ttl %q: %w", key, err)
	}
	if ttl < 0 {
		return 0, nil
	}
	return ttl, nil
}

// Exists reports whether a key is present.
func (r *Redis) Exists(ctx context.Context, key string) (bool, error) {
	n, err := r.client.Exists(ctx, key).Result()
	if err != nil {
		return false, fmt.Errorf("exists %q: %w", key, err)
	}
	return n > 0, nil
}

var incrementScript = redis.NewScript(`
local n = redis.call('INCR', KEYS[1])
local ttl = redis.call('PTTL', KEYS[1])
if ttl < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[1])
  ttl = tonumber(ARGV[1])
end
return {n, ttl}
`)

// Increment counts one hit in a fixed window and returns the count and the
// remaining window. The script is atomic, so a key can never be incremented
// without a TTL.
func (r *Redis) Increment(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	values, err := incrementScript.Run(ctx, r.client, []string{key}, window.Milliseconds()).Slice()
	if err != nil {
		return 0, 0, fmt.Errorf("increment %q: %w", key, err)
	}
	if len(values) != 2 {
		return 0, 0, fmt.Errorf("increment %q: unexpected reply", key)
	}
	count, ok := values[0].(int64)
	if !ok {
		return 0, 0, fmt.Errorf("increment %q: count is %T", key, values[0])
	}
	ttlMS, ok := values[1].(int64)
	if !ok {
		return 0, 0, fmt.Errorf("increment %q: ttl is %T", key, values[1])
	}
	if ttlMS < 0 {
		// A key without a TTL is not useful for a limiter; treat the window as
		// expired rather than letting it block forever.
		return count, 0, nil
	}
	return count, time.Duration(ttlMS) * time.Millisecond, nil
}
