package chesscom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, base string, cache Cache, sleep func(context.Context, time.Duration) error) *Client {
	t.Helper()
	now := time.Now()
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	slept := func(ctx context.Context, d time.Duration) error {
		if sleep != nil {
			if err := sleep(ctx, d); err != nil {
				return err
			}
		}
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
		return nil
	}
	c, err := New(Config{
		BaseURL:    base,
		UserAgent:  "chesstalk-test (contact: test@example.test)",
		Cache:      cache,
		RetryBase:  time.Millisecond,
		Sleep:      slept,
		Clock:      clock,
		MaxRetries: 3,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return c
}

func TestPlayerSetsContactUserAgent(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{"username":"erik","player_id":1,"status":"basic","extra":"ignored"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, nil)
	p, err := c.Player(context.Background(), "erik")
	if err != nil {
		t.Fatalf("Player() error = %v", err)
	}
	if p.Username != "erik" || p.PlayerID != 1 {
		t.Errorf("player = %+v", p)
	}
	if gotUA != "chesstalk-test (contact: test@example.test)" {
		t.Errorf("User-Agent = %q", gotUA)
	}
}

func TestSerialRequests(t *testing.T) {
	var active, maxActive atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := active.Add(1)
		for {
			old := maxActive.Load()
			if now <= old || maxActive.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(15 * time.Millisecond)
		active.Add(-1)
		_, _ = w.Write([]byte(`{"username":"x","status":"basic"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, nil)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, err := c.Player(context.Background(), fmt.Sprintf("user%d", i)); err != nil {
				t.Errorf("Player() error = %v", err)
			}
		}(i)
	}
	wg.Wait()
	if got := maxActive.Load(); got != 1 {
		t.Errorf("max concurrent upstream requests = %d, want 1", got)
	}
}

func TestConditionalGET(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`{"username":"erik","status":"basic"}`))
	}))
	defer srv.Close()

	cache := NewMemoryCache()
	c := newTestClient(t, srv.URL, cache, nil)
	if _, err := c.Player(context.Background(), "erik"); err != nil {
		t.Fatalf("first Player() error = %v", err)
	}
	p, err := c.Player(context.Background(), "erik")
	if err != nil {
		t.Fatalf("second Player() error = %v", err)
	}
	if p.Username != "erik" {
		t.Errorf("cached player = %+v", p)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestRateLimitHonoursRetryAfter(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"username":"erik","status":"basic"}`))
	}))
	defer srv.Close()

	var slept []time.Duration
	c := newTestClient(t, srv.URL, nil, func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	})
	if _, err := c.Player(context.Background(), "erik"); err != nil {
		t.Fatalf("Player() error = %v", err)
	}
	if len(slept) != 1 || slept[0] != 2*time.Second {
		t.Errorf("slept = %v, want [2s]", slept)
	}
}

func TestRateLimitExhaustedReturnsTypedError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, func(context.Context, time.Duration) error { return nil })
	_, err := c.Player(context.Background(), "erik")
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("error = %v, want ErrRateLimited", err)
	}
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.RetryAfter != time.Second {
		t.Errorf("rate limit error = %#v", rl)
	}
}

func TestServerErrorRetries(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"username":"erik"}`))
	}))
	defer srv.Close()

	var sleeps atomic.Int32
	c := newTestClient(t, srv.URL, nil, func(context.Context, time.Duration) error {
		sleeps.Add(1)
		return nil
	})
	if _, err := c.Player(context.Background(), "erik"); err != nil {
		t.Fatalf("Player() error = %v", err)
	}
	if got := sleeps.Load(); got != 2 {
		t.Errorf("sleeps = %d, want 2", got)
	}
}

func TestNotFoundAndGone(t *testing.T) {
	tests := []struct {
		status int
		want   error
	}{
		{http.StatusNotFound, ErrPlayerNotFound},
		{http.StatusGone, ErrGone},
	}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			c := newTestClient(t, srv.URL, nil, nil)
			_, err := c.Player(context.Background(), "erik")
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestRedirectFollowedOnce(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/player/erik" {
			http.Redirect(w, r, "/player/erik2", http.StatusMovedPermanently)
			return
		}
		_, _ = w.Write([]byte(`{"username":"erik2"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, nil)
	p, err := c.Player(context.Background(), "erik")
	if err != nil {
		t.Fatalf("Player() error = %v", err)
	}
	if p.Username != "erik2" {
		t.Errorf("username = %q", p.Username)
	}
}

func TestCrossHostRedirectRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.test/steal", http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, nil)
	_, err := c.Player(context.Background(), "erik")
	if !errors.Is(err, ErrBadResponse) {
		t.Fatalf("error = %v, want ErrBadResponse", err)
	}
}

func TestMalformedJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"username":`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL, nil, nil)
	_, err := c.Player(context.Background(), "erik")
	if !errors.Is(err, ErrBadResponse) {
		t.Fatalf("error = %v, want ErrBadResponse", err)
	}
}

func TestContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	c := newTestClient(t, srv.URL, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Player(ctx, "erik")
	if err == nil {
		t.Fatal("expected context error")
	}
	if time.Since(start) > time.Second {
		t.Errorf("cancellation took %v", time.Since(start))
	}
}

func TestUsernameValidationAndEscape(t *testing.T) {
	for _, bad := range []string{"", "a/b", "a b", "a?b", "a#b", string(make([]byte, 60))} {
		if err := ValidateUsername(bad); err == nil {
			t.Errorf("ValidateUsername(%q) = nil, want error", bad)
		}
	}
	if err := ValidateUsername("Magnus_Carlsen-1"); err != nil {
		t.Errorf("valid username rejected: %v", err)
	}
}

func TestParseArchive(t *testing.T) {
	c := newTestClient(t, "https://api.chess.com/pub", nil, nil)
	year, month, err := c.ParseArchive("https://api.chess.com/pub/player/erik/games/2024/01")
	if err != nil || year != 2024 || month != 1 {
		t.Fatalf("ParseArchive = %d/%d, %v", year, month, err)
	}
	if _, _, err := c.ParseArchive("https://evil.test/2024/01"); err == nil {
		t.Error("cross-host archive accepted")
	}
	if _, _, err := c.ParseArchive("https://api.chess.com/pub/player/erik/games/2024/13"); err == nil {
		t.Error("invalid month accepted")
	}
}

func TestRealShapedFixtures(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
		if err != nil {
			t.Fatalf("read fixture %s: %v", name, err)
		}
		return b
	}
	var p Player
	if err := json.Unmarshal(read("player_erik.json"), &p); err != nil {
		t.Fatalf("player fixture: %v", err)
	}
	if p.Username == "" || p.PlayerID == 0 || p.CountryCode() == "" {
		t.Errorf("player fixture parsed unexpectedly: %+v", p)
	}
	var s Stats
	if err := json.Unmarshal(read("stats_erik.json"), &s); err != nil {
		t.Fatalf("stats fixture: %v", err)
	}
	if s.ChessBlitz == nil || s.ChessBlitz.Record.Win+s.ChessBlitz.Record.Loss+s.ChessBlitz.Record.Draw == 0 {
		t.Errorf("blitz stats missing in fixture")
	}
	var a Archives
	if err := json.Unmarshal(read("archives_erik.json"), &a); err != nil {
		t.Fatalf("archives fixture: %v", err)
	}
	if len(a.Archives) == 0 {
		t.Error("archives fixture empty")
	}
	var m MonthGames
	if err := json.Unmarshal(read("month_erik_2014_01.json"), &m); err != nil {
		t.Fatalf("month fixture: %v", err)
	}
	if len(m.Games) == 0 || m.Games[0].PGN == "" {
		t.Error("month fixture has no games or PGNs")
	}
}

func TestClientRequiresContactUserAgent(t *testing.T) {
	if _, err := New(Config{BaseURL: "https://api.chess.com/pub", UserAgent: "chesstalk/0.1"}); err == nil {
		t.Fatal("New() accepted a User-Agent without contact information")
	}
}

func TestServerErrorHonoursRetryAfter(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"username":"erik"}`))
	}))
	defer srv.Close()

	var slept []time.Duration
	c := newTestClient(t, srv.URL, nil, func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	})
	if _, err := c.Player(context.Background(), "erik"); err != nil {
		t.Fatalf("Player() error = %v", err)
	}
	if len(slept) != 1 || slept[0] != 2*time.Second {
		t.Errorf("slept = %v, want [2s]", slept)
	}
}

func TestSuppliedHTTPClientDoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
		_, _ = w.Write([]byte(`{"username":"evil"}`))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()

	client, err := New(Config{
		BaseURL:    source.URL,
		UserAgent:  "chesstalk-test (contact: test@example.test)",
		HTTPClient: &http.Client{},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Player(context.Background(), "erik")
	if !errors.Is(err, ErrBadResponse) {
		t.Fatalf("error = %v, want ErrBadResponse", err)
	}
	if got := redirected.Load(); got != 0 {
		t.Fatalf("cross-host target requests = %d, want 0", got)
	}
}

func TestSharedLimiterSerialisesMultipleClients(t *testing.T) {
	var active, maxActive atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		now := active.Add(1)
		for {
			old := maxActive.Load()
			if now <= old || maxActive.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		active.Add(-1)
		_, _ = w.Write([]byte(`{"username":"x"}`))
	}))
	defer srv.Close()

	limiter := NewLimiter()
	makeClient := func() *Client {
		c, err := New(Config{
			BaseURL:    srv.URL,
			UserAgent:  "chesstalk-test (contact: test@example.test)",
			Limiter:    limiter,
			RetryBase:  time.Millisecond,
			MaxRetries: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a, b := makeClient(), makeClient()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if _, err := a.Player(context.Background(), "one"); err != nil {
			t.Errorf("client a: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		if _, err := b.Player(context.Background(), "two"); err != nil {
			t.Errorf("client b: %v", err)
		}
	}()
	wg.Wait()
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent requests = %d, want 1", got)
	}
}

func TestPlayerEndpointsValidateUsernameBeforeRequest(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv.URL, nil, nil)
	if _, err := c.Player(context.Background(), "a/b"); err == nil {
		t.Error("Player() accepted an invalid username")
	}
	if _, err := c.Stats(context.Background(), "a/b"); err == nil {
		t.Error("Stats() accepted an invalid username")
	}
	if _, err := c.Archives(context.Background(), "a/b"); err == nil {
		t.Error("Archives() accepted an invalid username")
	}
	if got := requests.Load(); got != 0 {
		t.Errorf("invalid usernames caused %d requests, want 0", got)
	}
}

func TestRetryAfterLongerThanMaximumIsNotShortened(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "300")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	var slept []time.Duration
	c := newTestClient(t, srv.URL, nil, func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		return nil
	})
	_, err := c.Player(context.Background(), "erik")
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("error = %v, want RateLimitError", err)
	}
	if rl.RetryAfter != 5*time.Minute {
		t.Errorf("RetryAfter = %v, want 5m", rl.RetryAfter)
	}
	if len(slept) != 0 {
		t.Errorf("slept = %v, want none before the full Retry-After", slept)
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("requests = %d, want 1 (no early retry)", got)
	}
}

func TestRateLimitCooldownAppliesToNextCall(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) <= 2 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"username":"erik"}`))
	}))
	defer srv.Close()

	now := time.Now()
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	var slept []time.Duration
	sleep := func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
		return nil
	}
	c, err := New(Config{
		BaseURL:    srv.URL,
		UserAgent:  "chesstalk-test (contact: test@example.test)",
		RetryBase:  time.Millisecond,
		MaxRetries: 1,
		Clock:      clock,
		Sleep:      sleep,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Player(context.Background(), "erik"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("first call error = %v, want rate limited", err)
	}
	if _, err := c.Player(context.Background(), "erik"); err != nil {
		t.Fatalf("second call error = %v", err)
	}
	if len(slept) != 2 || slept[0] != 2*time.Second || slept[1] != 2*time.Second {
		t.Errorf("slept = %v, want [2s 2s] (retry and shared cooldown)", slept)
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}
