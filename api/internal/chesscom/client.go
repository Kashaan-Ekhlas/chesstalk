package chesscom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/contact"
)

const (
	defaultMaxRetries      = 3
	defaultRetryBase       = 750 * time.Millisecond
	defaultMaxRetryAfter   = 2 * time.Minute
	defaultMaxResponseSize = 64 << 20
)

var (
	usernameRE = regexp.MustCompile(`^[A-Za-z0-9_-]{1,50}$`)
	titleRE    = regexp.MustCompile(`^[A-Z]{1,3}$`)
	countryRE  = regexp.MustCompile(`^[A-Z]{2}$`)
)

// ValidateUsername rejects anything that is not a plausible Chess.com username.
// Callers must still use url.PathEscape when building URLs.
func ValidateUsername(username string) error {
	if !usernameRE.MatchString(username) {
		return fmt.Errorf("invalid chess.com username %q", username)
	}
	return nil
}

// CachedResponse is a stored upstream body with validators.
type CachedResponse struct {
	ETag         string
	LastModified string
	Body         []byte
	CheckedAt    time.Time
}

// Cache stores conditional-GET metadata. Implementations must be safe for
// concurrent use.
type Cache interface {
	Get(ctx context.Context, rawURL string) (CachedResponse, bool, error)
	Put(ctx context.Context, rawURL string, resp CachedResponse) error
	Touch(ctx context.Context, rawURL string, checkedAt time.Time) error
}

// Config configures a Client. Zero values are replaced with safe defaults.
type Config struct {
	BaseURL          string
	UserAgent        string
	HTTPClient       *http.Client
	Cache            Cache
	MaxRetries       int
	RetryBase        time.Duration
	MaxRetryAfter    time.Duration
	MaxResponseBytes int64
	Sleep            func(context.Context, time.Duration) error
	Clock            func() time.Time
	Log              *slog.Logger
	// Limiter optionally shares the process-wide serial request limiter. When
	// nil, the client creates its own size-1 limiter.
	Limiter *Limiter
}

// Client is a polite, serial Chess.com Published-Data API client.
type Client struct {
	baseURL          string
	userAgent        string
	http             *http.Client
	cache            Cache
	maxRetries       int
	retryBase        time.Duration
	maxRetryAfter    time.Duration
	maxResponseBytes int64
	sleep            func(context.Context, time.Duration) error
	clock            func() time.Time
	log              *slog.Logger
	limiter          *Limiter

	cooldownMu    sync.Mutex
	cooldownUntil time.Time
}

// Limiter serialises upstream requests. Share one instance across every client
// in a process to preserve the one-request-at-a-time rule.
type Limiter struct {
	sem chan struct{}
}

// NewLimiter returns a size-1 upstream request limiter.
func NewLimiter() *Limiter { return &Limiter{sem: make(chan struct{}, 1)} }

func (l *Limiter) acquire(ctx context.Context) error {
	if l == nil {
		return nil
	}
	select {
	case l.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *Limiter) release() {
	if l != nil {
		<-l.sem
	}
}

// New validates cfg and returns a client with a one-request serial limiter.
func New(cfg Config) (*Client, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.chess.com/pub"
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid CHESSCOM_BASE_URL %q", cfg.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("CHESSCOM_BASE_URL scheme must be http or https")
	}
	if err := contact.ValidateUserAgent(cfg.UserAgent); err != nil {
		return nil, err
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{
			Timeout: 60 * time.Second,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				MaxIdleConns:          4,
				MaxIdleConnsPerHost:   1,
				IdleConnTimeout:       60 * time.Second,
				TLSHandshakeTimeout:   10 * time.Second,
				ResponseHeaderTimeout: 30 * time.Second,
			},
		}
	} else {
		clone := *hc
		hc = &clone
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	maxRetries := cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = defaultMaxRetries
	}
	retryBase := cfg.RetryBase
	if retryBase <= 0 {
		retryBase = defaultRetryBase
	}
	maxAfter := cfg.MaxRetryAfter
	if maxAfter <= 0 {
		maxAfter = defaultMaxRetryAfter
	}
	maxBody := cfg.MaxResponseBytes
	if maxBody <= 0 {
		maxBody = defaultMaxResponseSize
	}
	sleep := cfg.Sleep
	if sleep == nil {
		sleep = sleepContext
	}
	clock := cfg.Clock
	if clock == nil {
		clock = time.Now
	}
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	limiter := cfg.Limiter
	if limiter == nil {
		limiter = NewLimiter()
	}
	return &Client{
		baseURL:          base,
		userAgent:        cfg.UserAgent,
		http:             hc,
		cache:            cfg.Cache,
		maxRetries:       maxRetries,
		retryBase:        retryBase,
		maxRetryAfter:    maxAfter,
		maxResponseBytes: maxBody,
		sleep:            sleep,
		clock:            clock,
		log:              log,
		limiter:          limiter,
	}, nil
}

// Player fetches /player/{username}.
func (c *Client) Player(ctx context.Context, username string) (Player, error) {
	if err := ValidateUsername(username); err != nil {
		return Player{}, err
	}
	var out Player
	if err := c.getJSON(ctx, c.playerURL(username), &out); err != nil {
		return Player{}, err
	}
	return out, nil
}

// Stats fetches /player/{username}/stats.
func (c *Client) Stats(ctx context.Context, username string) (Stats, error) {
	if err := ValidateUsername(username); err != nil {
		return Stats{}, err
	}
	var out Stats
	if err := c.getJSON(ctx, c.playerURL(username)+"/stats", &out); err != nil {
		return Stats{}, err
	}
	return out, nil
}

// Archives fetches /player/{username}/games/archives.
func (c *Client) Archives(ctx context.Context, username string) (Archives, error) {
	if err := ValidateUsername(username); err != nil {
		return Archives{}, err
	}
	var out Archives
	if err := c.getJSON(ctx, c.playerURL(username)+"/games/archives", &out); err != nil {
		return Archives{}, err
	}
	return out, nil
}

// MonthGames fetches /player/{username}/games/{YYYY}/{MM}.
func (c *Client) MonthGames(ctx context.Context, username string, year, month int) (MonthGames, error) {
	rawURL, err := c.monthURL(username, year, month)
	if err != nil {
		return MonthGames{}, err
	}
	var out MonthGames
	if err := c.getJSON(ctx, rawURL, &out); err != nil {
		return MonthGames{}, err
	}
	return out, nil
}

// TitledPlayers fetches /titled/{title} for calibration discovery.
func (c *Client) TitledPlayers(ctx context.Context, title string) (TitledPlayers, error) {
	title = strings.ToUpper(strings.TrimSpace(title))
	if !titleRE.MatchString(title) {
		return TitledPlayers{}, fmt.Errorf("invalid title %q", title)
	}
	var out TitledPlayers
	if err := c.getJSON(ctx, c.baseURL+"/titled/"+url.PathEscape(title), &out); err != nil {
		return TitledPlayers{}, err
	}
	return out, nil
}

// CountryPlayers fetches /country/{iso}/players for calibration discovery.
func (c *Client) CountryPlayers(ctx context.Context, iso string) (CountryPlayers, error) {
	iso = strings.ToUpper(strings.TrimSpace(iso))
	if !countryRE.MatchString(iso) {
		return CountryPlayers{}, fmt.Errorf("invalid country code %q", iso)
	}
	var out CountryPlayers
	if err := c.getJSON(ctx, c.baseURL+"/country/"+url.PathEscape(iso)+"/players", &out); err != nil {
		return CountryPlayers{}, err
	}
	return out, nil
}

// LeaderboardEntry is one row in /leaderboards.
type LeaderboardEntry struct {
	PlayerID int64  `json:"player_id"`
	Username string `json:"username"`
	Score    int    `json:"score"`
	Rank     int    `json:"rank"`
	Country  string `json:"country"`
	Title    string `json:"title"`
}

// Leaderboards is a map of leaderboard name to entries.
type Leaderboards map[string][]LeaderboardEntry

// Leaderboards fetches /leaderboards for calibration discovery.
func (c *Client) Leaderboards(ctx context.Context) (Leaderboards, error) {
	var out Leaderboards
	if err := c.getJSON(ctx, c.baseURL+"/leaderboards", &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ParseArchive validates a monthly archive URL returned by the API and extracts
// its year and month. It refuses cross-host URLs to prevent SSRF through
// untrusted response data.
func (c *Client) ParseArchive(raw string) (year, month int, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return 0, 0, fmt.Errorf("parse archive url: %w", err)
	}
	base, _ := url.Parse(c.baseURL)
	if u.Scheme != base.Scheme || u.Host != base.Host {
		return 0, 0, fmt.Errorf("archive url host %q is not the configured PubAPI host", u.Host)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return 0, 0, errors.New("archive url has no year/month")
	}
	year, err = strconv.Atoi(parts[len(parts)-2])
	if err != nil {
		return 0, 0, fmt.Errorf("archive year: %w", err)
	}
	month, err = strconv.Atoi(parts[len(parts)-1])
	if err != nil {
		return 0, 0, fmt.Errorf("archive month: %w", err)
	}
	if year < 2007 || year > 2100 || month < 1 || month > 12 {
		return 0, 0, fmt.Errorf("archive date %04d/%02d out of range", year, month)
	}
	return year, month, nil
}

func (c *Client) playerURL(username string) string {
	return c.baseURL + "/player/" + url.PathEscape(strings.ToLower(username))
}

func (c *Client) monthURL(username string, year, month int) (string, error) {
	if err := ValidateUsername(username); err != nil {
		return "", err
	}
	if year < 2007 || year > 2100 || month < 1 || month > 12 {
		return "", fmt.Errorf("invalid month %04d/%02d", year, month)
	}
	return fmt.Sprintf("%s/games/%04d/%02d", c.playerURL(username), year, month), nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string, dst any) error {
	body, err := c.get(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("%w: decode %s: %w", ErrBadResponse, rawURL, err)
	}
	return nil
}

func (c *Client) get(ctx context.Context, endpoint string) ([]byte, error) {
	var cached CachedResponse
	var hasCached bool
	if c.cache != nil {
		var err error
		cached, hasCached, err = c.cache.Get(ctx, endpoint)
		if err != nil {
			c.log.WarnContext(ctx, "read upstream cache failed", slog.String("url", endpoint), slog.Any("error", err))
		}
	}

	current := endpoint
	followedRedirect := false
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if err := c.waitCooldown(ctx); err != nil {
			return nil, err
		}
		resp, body, err := c.doOnce(ctx, current, cached, hasCached && current == endpoint) //nolint:bodyclose // doOnce always closes the body
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if attempt < c.maxRetries {
				if err := c.sleep(ctx, c.backoff(attempt)); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("fetch %s: %w", endpoint, err)
		}

		switch {
		case resp.StatusCode == http.StatusOK:
			c.storeCache(ctx, endpoint, resp, body)
			return body, nil
		case resp.StatusCode == http.StatusNotModified:
			if !hasCached {
				return nil, fmt.Errorf("%w: 304 for uncached %s", ErrBadResponse, endpoint)
			}
			if c.cache != nil {
				if err := c.cache.Touch(ctx, endpoint, c.clock().UTC()); err != nil {
					c.log.WarnContext(ctx, "touch upstream cache failed", slog.String("url", endpoint), slog.Any("error", err))
				}
			}
			return cached.Body, nil
		case isRedirect(resp.StatusCode):
			if followedRedirect {
				return nil, fmt.Errorf("%w: too many redirects for %s", ErrBadResponse, endpoint)
			}
			next, err := c.resolveRedirect(current, resp.Header.Get("Location"))
			if err != nil {
				return nil, err
			}
			c.log.InfoContext(ctx, "following upstream redirect", slog.String("from", current), slog.String("to", next))
			current = next
			followedRedirect = true
			attempt--
		case resp.StatusCode == http.StatusNotFound:
			return nil, fmt.Errorf("%w: %s", ErrPlayerNotFound, endpoint)
		case resp.StatusCode == http.StatusGone:
			return nil, fmt.Errorf("%w: %s", ErrGone, endpoint)
		case resp.StatusCode == http.StatusTooManyRequests:
			retryAfter := c.parseRetryAfter(resp.Header.Get("Retry-After"))
			delay := retryAfter
			if delay <= 0 {
				delay = c.backoff(attempt)
			}
			c.setCooldown(delay)
			if attempt < c.maxRetries && (retryAfter <= 0 || retryAfter <= c.maxRetryAfter) {
				c.log.WarnContext(ctx, "upstream rate limited, backing off",
					slog.String("url", endpoint), slog.Duration("delay", delay))
				if err := c.sleep(ctx, delay); err != nil {
					return nil, err
				}
				continue
			}
			return nil, &RateLimitError{RetryAfter: retryAfter}
		case resp.StatusCode >= 500:
			retryAfter := c.parseRetryAfter(resp.Header.Get("Retry-After"))
			if retryAfter > 0 {
				c.setCooldown(retryAfter)
			}
			if attempt < c.maxRetries && (retryAfter <= 0 || retryAfter <= c.maxRetryAfter) {
				delay := retryAfter
				if delay <= 0 {
					delay = c.backoff(attempt)
				}
				c.log.WarnContext(ctx, "upstream server error, retrying",
					slog.String("url", endpoint), slog.Int("status", resp.StatusCode), slog.Duration("delay", delay))
				if err := c.sleep(ctx, delay); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("%w: status %d from %s", ErrBadResponse, resp.StatusCode, endpoint)
		default:
			return nil, fmt.Errorf("%w: unexpected status %d from %s", ErrBadResponse, resp.StatusCode, endpoint)
		}
	}
	return nil, fmt.Errorf("%w: retries exhausted for %s", ErrBadResponse, endpoint)
}

func (c *Client) doOnce(ctx context.Context, rawURL string, cached CachedResponse, useConditional bool) (*http.Response, []byte, error) {
	if err := c.limiter.acquire(ctx); err != nil {
		return nil, nil, err
	}
	defer c.limiter.release()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
	if err != nil {
		return nil, nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	if useConditional {
		if cached.ETag != "" {
			req.Header.Set("If-None-Match", cached.ETag)
		}
		if cached.LastModified != "" {
			req.Header.Set("If-Modified-Since", cached.LastModified)
		}
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}()

	limited := io.LimitReader(resp.Body, c.maxResponseBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, nil, fmt.Errorf("read response body: %w", err)
	}
	if int64(len(body)) > c.maxResponseBytes {
		return nil, nil, fmt.Errorf("%w: response exceeds %d bytes", ErrBadResponse, c.maxResponseBytes)
	}
	return resp, body, nil
}

func (c *Client) waitCooldown(ctx context.Context) error {
	c.cooldownMu.Lock()
	until := c.cooldownUntil
	c.cooldownMu.Unlock()
	if until.IsZero() {
		return nil
	}
	remaining := until.Sub(c.clock())
	if remaining <= 0 {
		return nil
	}
	return c.sleep(ctx, remaining)
}

func (c *Client) setCooldown(d time.Duration) {
	if d <= 0 {
		return
	}
	until := c.clock().Add(d)
	c.cooldownMu.Lock()
	defer c.cooldownMu.Unlock()
	if until.After(c.cooldownUntil) {
		c.cooldownUntil = until
	}
}

func (c *Client) storeCache(ctx context.Context, endpoint string, resp *http.Response, body []byte) {
	if c.cache == nil {
		return
	}
	entry := CachedResponse{
		ETag:         resp.Header.Get("ETag"),
		LastModified: resp.Header.Get("Last-Modified"),
		Body:         body,
		CheckedAt:    c.clock().UTC(),
	}
	if err := c.cache.Put(ctx, endpoint, entry); err != nil {
		c.log.WarnContext(ctx, "write upstream cache failed", slog.String("url", endpoint), slog.Any("error", err))
	}
}

func (c *Client) resolveRedirect(from, location string) (string, error) {
	if location == "" {
		return "", fmt.Errorf("%w: redirect without Location", ErrBadResponse)
	}
	base, err := url.Parse(from)
	if err != nil {
		return "", fmt.Errorf("parse redirect base: %w", err)
	}
	ref, err := url.Parse(location)
	if err != nil {
		return "", fmt.Errorf("parse redirect location: %w", err)
	}
	target := base.ResolveReference(ref)
	allowed, _ := url.Parse(c.baseURL)
	if target.Scheme != allowed.Scheme || target.Host != allowed.Host {
		return "", fmt.Errorf("%w: refusing cross-host redirect to %s", ErrBadResponse, target.Host)
	}
	return target.String(), nil
}

func (c *Client) parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if secs, err := strconv.Atoi(value); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(value); err == nil {
		d := t.Sub(c.clock())
		if d < 0 {
			return 0
		}
		return d
	}
	return 0
}

func (c *Client) backoff(attempt int) time.Duration {
	d := c.retryBase << attempt
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	jitter := time.Duration(rand.Int64N(int64(d/2)+1)) - d/4
	d += jitter
	if d < 0 {
		d = 0
	}
	return d
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
