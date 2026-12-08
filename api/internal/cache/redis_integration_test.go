//go:build integration

package cache

import (
	"context"
	"os"
	"testing"
	"time"
)

func testRedis(t *testing.T) *Redis {
	t.Helper()
	raw := os.Getenv("TEST_REDIS_URL")
	if raw == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	ctx := context.Background()
	r, err := OpenRedis(raw)
	if err != nil {
		t.Fatalf("open redis: %v", err)
	}
	if err := r.Ping(ctx); err != nil {
		t.Fatalf("ping redis: %v", err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestRedisAnalysisCacheRoundTrip(t *testing.T) {
	r := testRedis(t)
	ctx := context.Background()
	c := NewAnalyses(r, time.Minute)
	key := AnalysisKey(1, 2, 3, "IntegrationUser")
	_ = c.Delete(ctx, key)

	body := []byte(`{"card":{"ovr":50}}`)
	if err := c.Set(ctx, key, body); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	got, ok, err := c.Get(ctx, key)
	if err != nil || !ok || string(got) != string(body) {
		t.Fatalf("Get() = %q %v %v", got, ok, err)
	}
	if err := c.MarkMissing(ctx, key); err != nil {
		t.Fatal(err)
	}
	missing, err := c.Missing(ctx, key)
	if err != nil || !missing {
		t.Fatalf("Missing() = %v %v", missing, err)
	}
	if err := c.Set(ctx, key, body); err != nil {
		t.Fatalf("Set() after miss error = %v", err)
	}
	missing, err = c.Missing(ctx, key)
	if err != nil || missing {
		t.Fatalf("missing marker survived Set: %v %v", missing, err)
	}
	_ = c.Delete(ctx, key)
	_ = c.Delete(ctx, key+":miss")
}

func TestRedisAnalysisCacheSetIfAbsent(t *testing.T) {
	r := testRedis(t)
	ctx := context.Background()
	c := NewAnalyses(r, time.Minute)
	key := AnalysisKey(1, 2, 3, "SetIfAbsentUser")
	_ = c.Delete(ctx, key)

	if err := c.Set(ctx, key, []byte("published")); err != nil {
		t.Fatal(err)
	}
	if err := c.SetIfAbsent(ctx, key, []byte("read-through")); err != nil {
		t.Fatal(err)
	}
	got, ok, err := c.Get(ctx, key)
	if err != nil || !ok || string(got) != "published" {
		t.Fatalf("Get() = %q %v %v, want published value", got, ok, err)
	}
	_ = c.Delete(ctx, key)
}

func TestRedisDailyCap(t *testing.T) {
	r := testRedis(t)
	ctx := context.Background()
	fixed := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	cap := NewDailyCap(r, 2)
	cap.now = func() time.Time { return fixed }
	key := "llm:requests:2026-12-08"
	_ = r.Delete(ctx, key)
	t.Cleanup(func() { _ = r.Delete(ctx, key) })

	for i := 1; i <= 3; i++ {
		allowed, err := cap.Allow(ctx)
		if err != nil {
			t.Fatalf("Allow() %d error = %v", i, err)
		}
		if want := i <= 2; allowed != want {
			t.Errorf("Allow() %d = %v, want %v", i, allowed, want)
		}
	}

	unlimited := NewDailyCap(r, 0)
	if allowed, err := unlimited.Allow(ctx); err != nil || !allowed {
		t.Errorf("unlimited Allow() = %v %v", allowed, err)
	}
}

func TestRedisLimiterFixedWindow(t *testing.T) {
	r := testRedis(t)
	ctx := context.Background()
	l := NewLimiter(r, time.Minute)
	identity := "itest-" + time.Now().Format("150405.000000000")
	_ = r.Delete(ctx, "rl:itest:"+identity)

	first, err := l.Allow(ctx, "itest", identity, 2)
	if err != nil || !first.Allowed || first.Remaining != 1 {
		t.Fatalf("first = %+v %v", first, err)
	}
	second, err := l.Allow(ctx, "itest", identity, 2)
	if err != nil || !second.Allowed || second.Remaining != 0 {
		t.Fatalf("second = %+v %v", second, err)
	}
	third, err := l.Allow(ctx, "itest", identity, 2)
	if err != nil || third.Allowed || third.RetryAfter <= 0 {
		t.Fatalf("third = %+v %v", third, err)
	}
	_ = r.Delete(ctx, "rl:itest:"+identity)
}

func TestRedisCooldownAcquireAndRelease(t *testing.T) {
	r := testRedis(t)
	ctx := context.Background()
	c := NewCooldowns(r)
	key := RefreshKey("IntegrationUser")
	_ = c.Release(ctx, key)

	ok, err := c.Acquire(ctx, key, time.Minute)
	if err != nil || !ok {
		t.Fatalf("Acquire() = %v %v", ok, err)
	}
	again, err := c.Acquire(ctx, key, time.Minute)
	if err != nil || again {
		t.Fatalf("second Acquire() = %v %v", again, err)
	}
	ttl, err := c.TTL(ctx, key)
	if err != nil || ttl <= 0 || ttl > time.Minute {
		t.Fatalf("TTL() = %v %v", ttl, err)
	}
	if err := c.Release(ctx, key); err != nil {
		t.Fatal(err)
	}
	ttl, err = c.TTL(ctx, key)
	if err != nil || ttl != 0 {
		t.Fatalf("TTL after release = %v %v", ttl, err)
	}
}
