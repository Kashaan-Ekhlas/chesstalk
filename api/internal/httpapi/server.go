// Package httpapi exposes the REST API with the standard library router. It
// owns transport concerns only: decoding, validation, status mapping and
// streaming; domain work lives in the service packages.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/singleflight"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/llm"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// Store is the persistence subset used by the HTTP handlers. store.Store
// satisfies it; tests substitute a small fake.
type Store interface {
	Ping(ctx context.Context) error
	InsertFeedback(ctx context.Context, message string, rating *int) (int64, error)
	GetPlayerByUsername(ctx context.Context, username string) (store.Player, error)
	LatestAnalysis(ctx context.Context, playerID int64) (store.AnalysisRecord, error)
	LatestAnalysisForTimeClass(ctx context.Context, playerID int64, timeClass string) (store.AnalysisRecord, error)
	EnqueueJob(ctx context.Context, in store.EnqueueInput) (store.Job, error)
	GetJob(ctx context.Context, id int64) (store.Job, error)
}

// AnalysisCache is the read-through cache used by analysis and compare reads.
type AnalysisCache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	SetIfAbsent(ctx context.Context, key string, body []byte) error
	Delete(ctx context.Context, key string) error
	MarkMissing(ctx context.Context, key string) error
	Missing(ctx context.Context, key string) (bool, error)
}

// RateLimiter is the Redis-backed per-identity limiter.
type RateLimiter interface {
	Allow(ctx context.Context, bucket, identity string, limit int) (cache.Limit, error)
}

// Cooldowns stores per-player refresh cooldowns.
type Cooldowns interface {
	Acquire(ctx context.Context, key string, ttl time.Duration) (bool, error)
	TTL(ctx context.Context, key string) (time.Duration, error)
	Release(ctx context.Context, key string) error
}

// DailyCap is the shared LLM request budget.
type DailyCap interface {
	Allow(ctx context.Context) (bool, error)
}

// Streamer is the streaming provider surface needed by coach chat.
type Streamer interface {
	Stream(ctx context.Context, req llm.Request) (<-chan llm.Chunk, error)
}

// Upstream is the read subset of the Chess.com client needed by refresh.
// Analyze jobs use the pipeline's own upstream interface.
type Upstream interface {
	Player(ctx context.Context, username string) (chesscom.Player, error)
	Stats(ctx context.Context, username string) (chesscom.Stats, error)
	Archives(ctx context.Context, username string) (chesscom.Archives, error)
	MonthGames(ctx context.Context, username string, year, month int) (chesscom.MonthGames, error)
}

// Option customises the server with optional infrastructure.
type Option func(*Server)

// WithAnalysisCache enables read-through analysis caching.
func WithAnalysisCache(c AnalysisCache) Option { return func(s *Server) { s.cache = c } }

// WithRateLimiter enables per-IP rate limiting.
func WithRateLimiter(l RateLimiter) Option { return func(s *Server) { s.limiter = l } }

// WithCooldowns enables refresh cooldowns.
func WithCooldowns(c Cooldowns) Option { return func(s *Server) { s.cooldowns = c } }

// WithUpstream enables the refresh endpoint's conditional re-check.
func WithUpstream(u Upstream) Option { return func(s *Server) { s.upstream = u } }

// WithLLM enables the streaming coach chat.
func WithLLM(c Streamer) Option { return func(s *Server) { s.llm = c } }

// WithDailyCap enables the shared LLM request budget.
func WithDailyCap(c DailyCap) Option { return func(s *Server) { s.dailyCap = c } }

// Server wires the HTTP transport.
type Server struct {
	cfg       config.Config
	log       *slog.Logger
	store     Store
	cache     AnalysisCache
	limiter   RateLimiter
	cooldowns Cooldowns
	upstream  Upstream
	llm       Streamer
	dailyCap  DailyCap
	loads     singleflight.Group
	clock     func() time.Time
	handler   http.Handler
}

// New constructs the server and its route table.
func New(cfg config.Config, log *slog.Logger, st Store, opts ...Option) *Server {
	s := &Server{cfg: cfg, log: log, store: st, clock: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	s.handler = s.routes()
	return s
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /readyz", s.ready)

	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("POST /api/v1/feedback", s.feedback)
	mux.HandleFunc("POST /api/v1/players/{username}/analyze", s.analyze)
	mux.HandleFunc("POST /api/v1/players/{username}/refresh", s.refresh)
	mux.HandleFunc("GET /api/v1/players/{username}/analysis", s.latestAnalysis)
	mux.HandleFunc("POST /api/v1/players/{username}/chat", s.chat)
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.jobStatus)
	mux.HandleFunc("GET /api/v1/compare", s.compare)

	h := envelopeRoutingErrors(mux)
	h = s.rateLimitPOST(h)
	h = timeoutMiddlewareFor(func(r *http.Request) time.Duration {
		// Chat streams tokens, so it needs headroom beyond a normal request.
		if strings.HasSuffix(r.URL.Path, "/chat") {
			return 2 * time.Minute
		}
		return 30 * time.Second
	}, h)
	h = securityHeaders(h)
	h = cors(s.cfg.CORSOrigins, h)
	h = accessLog(s.log, h)
	h = recoverPanic(s.log, h)
	h = requestID(h)
	return h
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": s.clock().UTC().Format(time.RFC3339)})
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.Ping(ctx); err != nil {
		s.log.WarnContext(ctx, "readiness check failed", slog.Any("error", err))
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status": "degraded",
			"checks": map[string]string{"postgres": "down"},
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"checks": map[string]string{"postgres": "up"},
	})
}

// rateLimitPOST applies the general per-IP POST limit. Read routes are not
// limited here. A limiter failure fails open for the generic bucket; the
// stricter analyze/refresh/chat checks decide their own failure policy.
func (s *Server) rateLimitPOST(next http.Handler) http.Handler {
	if s.limiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !s.allow(w, r, "post", s.cfg.RateLimitPerMinute, false) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allow applies one limit. failClosed controls what happens when Redis is
// unavailable: LLM-cost and upstream-triggering routes refuse rather than run
// unmetered.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, bucket string, limit int, failClosed bool) bool {
	if limit <= 0 || s.limiter == nil {
		if failClosed {
			writeError(w, http.StatusServiceUnavailable, "rate_limiter_unavailable",
				"Rate limiting is unavailable; try again shortly.", nil)
			return false
		}
		return true
	}
	result, err := s.limiter.Allow(r.Context(), bucket, clientIP(r), limit)
	if err != nil {
		s.log.WarnContext(r.Context(), "rate limiter unavailable",
			slog.String("bucket", bucket), slog.Any("error", err))
		if failClosed {
			writeError(w, http.StatusServiceUnavailable, "rate_limiter_unavailable",
				"Rate limiting is unavailable; try again shortly.", nil)
			return false
		}
		return true
	}
	if result.Allowed {
		return true
	}
	retry := int(result.RetryAfter.Seconds())
	if retry < 1 {
		retry = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	writeError(w, http.StatusTooManyRequests, "rate_limited",
		"Too many requests; slow down and try again.", map[string]any{"retry_after_seconds": retry})
	return false
}

// feedbackRequest is the demo feedback payload.
type feedbackRequest struct {
	Message string `json:"message"`
	Rating  *int   `json:"rating"`
}

func (s *Server) feedback(w http.ResponseWriter, r *http.Request) {
	defer func() { _ = r.Body.Close() }()
	var req feedbackRequest
	if err := readJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "Send a JSON object with a message.", nil)
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" || utf8.RuneCountInString(req.Message) > 1000 || len(req.Message) > 4000 {
		writeError(w, http.StatusUnprocessableEntity, "invalid_message", "Message must be between 1 and 1000 characters.", nil)
		return
	}
	if req.Rating != nil && (*req.Rating < 1 || *req.Rating > 5) {
		writeError(w, http.StatusUnprocessableEntity, "invalid_rating", "Rating must be between 1 and 5.", nil)
		return
	}
	if _, err := s.store.InsertFeedback(r.Context(), req.Message, req.Rating); err != nil {
		s.log.ErrorContext(r.Context(), "insert feedback", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not save feedback.", nil)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "saved"})
}
