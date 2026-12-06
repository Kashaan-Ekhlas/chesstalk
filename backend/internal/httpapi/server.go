// Package httpapi exposes the REST API with the standard library router. It
// owns transport concerns only: decoding, validation, status mapping and
// streaming; domain work lives in the service packages.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/config"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// Store is the persistence subset used by the HTTP handlers. store.Store
// satisfies it; tests substitute a small fake.
type Store interface {
	Ping(ctx context.Context) error
	InsertFeedback(ctx context.Context, message string, rating *int) (int64, error)
	GetPlayerByUsername(ctx context.Context, username string) (store.Player, error)
	LatestAnalysis(ctx context.Context, playerID int64) (store.AnalysisRecord, error)
	EnqueueJob(ctx context.Context, in store.EnqueueInput) (store.Job, error)
	GetJob(ctx context.Context, id int64) (store.Job, error)
}

// Server wires the HTTP transport.
type Server struct {
	cfg     config.Config
	log     *slog.Logger
	store   Store
	clock   func() time.Time
	handler http.Handler
}

// New constructs the server and its route table.
func New(cfg config.Config, log *slog.Logger, st Store) *Server {
	s := &Server{cfg: cfg, log: log, store: st, clock: time.Now}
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
	mux.HandleFunc("GET /api/v1/players/{username}/analysis", s.latestAnalysis)
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.jobStatus)

	h := envelopeRoutingErrors(mux)
	h = timeoutMiddleware(30*time.Second, h)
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
