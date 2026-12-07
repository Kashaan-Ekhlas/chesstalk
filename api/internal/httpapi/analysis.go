package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/chesscom"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/jobs"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/store"
)

// jobView is the public representation of a background job.
type jobView struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	Status      string          `json:"status"`
	Attempts    int             `json:"attempts"`
	MaxAttempts int             `json:"max_attempts"`
	Progress    json.RawMessage `json:"progress"`
	Result      json.RawMessage `json:"result,omitempty"`
	Error       string          `json:"error,omitempty"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
}

func toJobView(job store.Job) jobView {
	view := jobView{
		ID: job.ID, Kind: job.Kind, Status: job.Status,
		Attempts: job.Attempts, MaxAttempts: job.MaxAttempts,
		Progress:  job.Progress,
		CreatedAt: job.CreatedAt.UTC().Format(timeLayout),
		UpdatedAt: job.UpdatedAt.UTC().Format(timeLayout),
	}
	if len(view.Progress) == 0 {
		view.Progress = json.RawMessage(`{}`)
	}
	if len(job.Result) > 0 && job.Status == store.JobSucceeded {
		view.Result = job.Result
	}
	if job.LastError != nil {
		view.Error = *job.LastError
	}
	return view
}

const timeLayout = "2006-01-02T15:04:05Z07:00"

// usernameParam validates and returns the case-preserving username path value.
func usernameParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	username := strings.TrimSpace(r.PathValue("username"))
	if err := chesscom.ValidateUsername(username); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_username",
			"Usernames contain 2 to 25 letters, digits, underscores or hyphens.", nil)
		return "", false
	}
	return username, true
}

// analyze returns a current analysis or enqueues one. A request is idempotent:
// the dedupe key returns the existing queued/running job for the same player.
func (s *Server) analyze(w http.ResponseWriter, r *http.Request) {
	username, ok := usernameParam(w, r)
	if !ok {
		return
	}
	lower := strings.ToLower(username)

	player, err := s.store.GetPlayerByUsername(r.Context(), lower)
	switch {
	case err == nil:
		record, latestErr := s.store.LatestAnalysis(r.Context(), player.ID)
		if latestErr == nil &&
			record.ScoringVersion == analysis.ScoringVersion &&
			record.FeaturesVersion == analysis.FeaturesVersion {
			writeRawJSON(w, http.StatusOK, record.Result)
			return
		}
		if latestErr != nil && !errors.Is(latestErr, store.ErrNotFound) {
			s.log.ErrorContext(r.Context(), "load latest analysis", "error", latestErr)
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
			return
		}
	case errors.Is(err, store.ErrNotFound):
		// First analysis for this player.
	default:
		s.log.ErrorContext(r.Context(), "load player", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the player.", nil)
		return
	}

	payload, err := json.Marshal(jobs.AnalyzePayload{Username: username})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not queue the analysis.", nil)
		return
	}
	dedupe := "analyze:" + lower
	job, err := s.store.EnqueueJob(r.Context(), store.EnqueueInput{
		Kind:        jobs.KindAnalyze,
		Payload:     payload,
		DedupeKey:   &dedupe,
		MaxAttempts: s.cfg.JobMaxAttempts,
	})
	if err != nil {
		s.log.ErrorContext(r.Context(), "enqueue analysis", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not queue the analysis.", nil)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobView(job))
}

// jobStatus returns the status and progress of a job.
func (s *Server) jobStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_job_id", "Job ids are positive integers.", nil)
		return
	}
	job, err := s.store.GetJob(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "job_not_found", "That job does not exist.", nil)
			return
		}
		s.log.ErrorContext(r.Context(), "get job", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the job.", nil)
		return
	}
	writeJSON(w, http.StatusOK, toJobView(job))
}

// latestAnalysis returns the newest stored analysis for a player.
func (s *Server) latestAnalysis(w http.ResponseWriter, r *http.Request) {
	username, ok := usernameParam(w, r)
	if !ok {
		return
	}
	player, err := s.store.GetPlayerByUsername(r.Context(), strings.ToLower(username))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "player_not_found", "That player has not been analysed yet.", nil)
			return
		}
		s.log.ErrorContext(r.Context(), "load player", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the player.", nil)
		return
	}
	record, err := s.store.LatestAnalysis(r.Context(), player.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "analysis_not_found", "That player has not been analysed yet.", nil)
			return
		}
		s.log.ErrorContext(r.Context(), "load analysis", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
		return
	}
	writeRawJSON(w, http.StatusOK, record.Result)
}

func writeRawJSON(w http.ResponseWriter, status int, body json.RawMessage) {
	if len(body) == 0 {
		body = json.RawMessage(`{}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		slog.Default().Error("write raw json response", slog.Any("error", err))
	}
}
