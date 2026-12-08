package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/cache"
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

var (
	errPlayerNotFound   = errors.New("player not found")
	errAnalysisNotFound = errors.New("analysis not found")
)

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

// analysisCacheKey is shared with the worker so a completed analysis is
// immediately readable through the cache.
func (s *Server) analysisCacheKey(username string) string {
	return cache.AnalysisKey(analysis.SchemaVersion, analysis.ScoringVersion,
		analysis.FeaturesVersion, username)
}

// loadAnalysis returns the serialised current-version analysis, using Redis as
// a read-through cache. Cache failures fail open to Postgres so read endpoints
// keep working without Redis.
func (s *Server) loadAnalysis(ctx context.Context, username string) ([]byte, error) {
	lower := strings.ToLower(username)
	key := s.analysisCacheKey(lower)
	if s.cache != nil {
		body, ok, err := s.cache.Get(ctx, key)
		if err != nil {
			s.log.WarnContext(ctx, "read analysis cache", slog.Any("error", err))
		} else if ok {
			return body, nil
		}
		missing, err := s.cache.Missing(ctx, key)
		if err != nil {
			s.log.WarnContext(ctx, "read analysis negative cache", slog.Any("error", err))
		} else if missing {
			return nil, errAnalysisNotFound
		}
	}

	// Coalesce concurrent misses for the same player into one store read. The
	// shared load must not inherit the first caller's cancellation, so give it
	// an independent deadline. DoChan lets a disconnected caller stop waiting
	// without cancelling the load for everyone else.
	ch := s.loads.DoChan(key, func() (any, error) {
		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		return s.loadAnalysisFromStore(loadCtx, key, lower)
	})
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-ch:
		if result.Err != nil {
			return nil, result.Err
		}
		body, ok := result.Val.([]byte)
		if !ok {
			return nil, fmt.Errorf("analysis load returned %T", result.Val)
		}
		return body, nil
	}
}

func (s *Server) loadAnalysisFromStore(ctx context.Context, key, lower string) ([]byte, error) {
	player, err := s.store.GetPlayerByUsername(ctx, lower)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, errPlayerNotFound
		}
		return nil, fmt.Errorf("load player: %w", err)
	}
	record, err := s.store.LatestAnalysis(ctx, player.ID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.markAnalysisMissing(ctx, key)
			return nil, errAnalysisNotFound
		}
		return nil, fmt.Errorf("load analysis: %w", err)
	}
	if record.SchemaVersion != analysis.SchemaVersion ||
		record.ScoringVersion != analysis.ScoringVersion ||
		record.FeaturesVersion != analysis.FeaturesVersion {
		s.markAnalysisMissing(ctx, key)
		return nil, errAnalysisNotFound
	}

	body := record.Result
	if s.cache != nil {
		// A conditional fill cannot clobber a card the worker published while
		// this request was reading Postgres.
		if err := s.cache.SetIfAbsent(ctx, key, body); err != nil {
			s.log.WarnContext(ctx, "write analysis cache", slog.Any("error", err))
		}
	}
	return body, nil
}

func (s *Server) markAnalysisMissing(ctx context.Context, key string) {
	if s.cache == nil {
		return
	}
	if err := s.cache.MarkMissing(ctx, key); err != nil {
		s.log.WarnContext(ctx, "mark analysis missing", slog.Any("error", err))
	}
}

// decorateAnalysis adds the response-only freshness fields without re-encoding
// the stored document, so every number stays exactly as the engine produced it.
func (s *Server) decorateAnalysis(ctx context.Context, username string, body []byte) ([]byte, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode stored analysis: %w", err)
	}

	stale := true
	if raw, ok := doc["as_of"]; ok {
		var asOf string
		if err := json.Unmarshal(raw, &asOf); err == nil {
			if parsed, err := time.Parse(time.RFC3339, asOf); err == nil {
				stale = s.clock().Sub(parsed) > s.cfg.StaleAfter
			}
		}
	}
	doc["stale"] = json.RawMessage(strconv.FormatBool(stale))

	if s.cooldowns != nil {
		ttl, err := s.cooldowns.TTL(ctx, cache.RefreshKey(username))
		if err != nil {
			s.log.WarnContext(ctx, "read refresh cooldown", slog.Any("error", err))
		}
		if ttl > 0 {
			until := s.clock().Add(ttl).UTC().Format(time.RFC3339)
			doc["can_refresh_at"] = json.RawMessage(strconv.Quote(until))
		}
	}
	if _, ok := doc["can_refresh_at"]; !ok {
		doc["can_refresh_at"] = json.RawMessage("null")
	}

	return json.Marshal(doc)
}

func (s *Server) writeAnalysis(w http.ResponseWriter, r *http.Request, username string, status int) {
	body, err := s.loadAnalysis(r.Context(), username)
	if err != nil {
		s.writeAnalysisError(w, r, err)
		return
	}
	decorated, err := s.decorateAnalysis(r.Context(), username, body)
	if err != nil {
		s.log.ErrorContext(r.Context(), "decorate analysis", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
		return
	}
	writeRawJSON(w, status, decorated)
}

func (s *Server) writeAnalysisError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errPlayerNotFound):
		writeError(w, http.StatusNotFound, "player_not_found", "That player has not been analysed yet.", nil)
	case errors.Is(err, errAnalysisNotFound):
		writeError(w, http.StatusNotFound, "analysis_not_found", "That player has not been analysed yet.", nil)
	default:
		s.log.ErrorContext(r.Context(), "load analysis", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
	}
}

// enqueueAnalyze adds an analyze job, deduplicated per player.
func (s *Server) enqueueAnalyze(ctx context.Context, username string) (store.Job, error) {
	lower := strings.ToLower(username)
	payload, err := json.Marshal(jobs.AnalyzePayload{Username: username})
	if err != nil {
		return store.Job{}, fmt.Errorf("marshal analyze payload: %w", err)
	}
	dedupe := "analyze:" + lower
	job, err := s.store.EnqueueJob(ctx, store.EnqueueInput{
		Kind:        jobs.KindAnalyze,
		Payload:     payload,
		DedupeKey:   &dedupe,
		MaxAttempts: s.cfg.JobMaxAttempts,
	})
	if err != nil {
		return store.Job{}, fmt.Errorf("enqueue analyze: %w", err)
	}
	return job, nil
}

// analyze returns a current analysis or enqueues one. A request is idempotent:
// the dedupe key returns the existing queued/running job for the same player.
func (s *Server) analyze(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "analyze", s.cfg.RateLimitStrictPerMinute, true) {
		return
	}
	username, ok := usernameParam(w, r)
	if !ok {
		return
	}

	body, err := s.loadAnalysis(r.Context(), username)
	switch {
	case err == nil:
		decorated, decErr := s.decorateAnalysis(r.Context(), username, body)
		if decErr != nil {
			s.log.ErrorContext(r.Context(), "decorate analysis", slog.Any("error", decErr))
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
			return
		}
		writeRawJSON(w, http.StatusOK, decorated)
		return
	case errors.Is(err, errPlayerNotFound), errors.Is(err, errAnalysisNotFound):
		// First analysis, a stale version, or a player whose analysis was purged.
	default:
		s.log.ErrorContext(r.Context(), "load analysis", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the analysis.", nil)
		return
	}

	job, err := s.enqueueAnalyze(r.Context(), username)
	if err != nil {
		s.log.ErrorContext(r.Context(), "enqueue analysis", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not queue the analysis.", nil)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobView(job))
}

// refresh conditionally re-checks upstream data. It avoids re-scoring and LLM
// work when no new games exist, and enforces a per-player cooldown.
func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "refresh", s.cfg.RateLimitStrictPerMinute, true) {
		return
	}
	username, ok := usernameParam(w, r)
	if !ok {
		return
	}
	if s.upstream == nil {
		writeError(w, http.StatusServiceUnavailable, "refresh_unavailable",
			"Refresh is not configured on this instance.", nil)
		return
	}

	lower := strings.ToLower(username)
	cooldownKey := cache.RefreshKey(lower)
	cooldown := s.cfg.RefreshCooldown
	if cooldown <= 0 {
		cooldown = time.Hour
	}
	acquired := false
	keepCooldown := false
	var refreshUntil time.Time
	if s.cooldowns != nil {
		refreshUntil = s.clock().UTC().Add(cooldown)
		var err error
		acquired, err = s.cooldowns.Acquire(r.Context(), cooldownKey, cooldown)
		if err != nil {
			s.log.WarnContext(r.Context(), "acquire refresh cooldown", slog.Any("error", err))
			writeError(w, http.StatusServiceUnavailable, "rate_limiter_unavailable",
				"Refresh cooldown storage is unavailable; try again shortly.", nil)
			return
		}
		if !acquired {
			s.writeCooldown(w, r, cooldownKey)
			return
		}
		defer func(ctx context.Context) {
			if acquired && !keepCooldown {
				if err := s.cooldowns.Release(context.WithoutCancel(ctx), cooldownKey); err != nil {
					s.log.WarnContext(ctx, "release refresh cooldown", slog.Any("error", err))
				}
			}
		}(r.Context())
	}

	profile, err := s.upstream.Player(r.Context(), username)
	if err != nil {
		s.writeUpstreamError(w, r, err)
		return
	}
	// Stats and the archive list are cheap conditional checks: they keep the
	// local view of a player fresh and detect a closed or renamed account.
	if _, err := s.upstream.Stats(r.Context(), username); err != nil {
		s.writeUpstreamError(w, r, err)
		return
	}
	if _, err := s.upstream.Archives(r.Context(), username); err != nil {
		s.writeUpstreamError(w, r, err)
		return
	}

	needsAnalysis := true
	player, err := s.store.GetPlayerByUsername(r.Context(), lower)
	switch {
	case err == nil:
		record, recErr := s.store.LatestAnalysis(r.Context(), player.ID)
		switch {
		case recErr == nil:
			if record.SchemaVersion == analysis.SchemaVersion &&
				record.ScoringVersion == analysis.ScoringVersion &&
				record.FeaturesVersion == analysis.FeaturesVersion {
				needsAnalysis, err = s.hasNewGames(r.Context(), username, record)
				if err != nil {
					s.writeUpstreamError(w, r, err)
					return
				}
			}
		case errors.Is(recErr, store.ErrNotFound):
			// No published card yet; enqueue one.
		default:
			s.log.ErrorContext(r.Context(), "load analysis for refresh", slog.Any("error", recErr))
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not check the current analysis.", nil)
			return
		}
	case errors.Is(err, store.ErrNotFound):
		// First analysis; enqueue it.
	default:
		s.log.ErrorContext(r.Context(), "load player for refresh", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error", "Could not load the player.", nil)
		return
	}

	now := s.clock().UTC()
	if needsAnalysis {
		job, err := s.enqueueAnalyze(r.Context(), username)
		if err != nil {
			s.log.ErrorContext(r.Context(), "enqueue refresh", slog.Any("error", err))
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not queue the refresh.", nil)
			return
		}
		keepCooldown = true
		writeJSON(w, http.StatusAccepted, toJobView(job))
		return
	}

	keepCooldown = true
	response := map[string]any{
		"status":     "up_to_date",
		"checked_at": now.Format(time.RFC3339),
		"username":   profile.Username,
	}
	if s.cooldowns != nil {
		response["can_refresh_at"] = refreshUntil.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, response)
}

// hasNewGames reports whether an eligible game exists after the published
// card's coverage (data_through or the window end). Comparing coverage rather
// than stored fact URLs means a fact saved by a job whose analysis insert
// failed still counts as unpublished data. A gap longer than maxRefreshMonths
// is assumed to contain new data without further requests, so a returning
// player is never wrongly reported as up to date.
func (s *Server) hasNewGames(ctx context.Context, username string, record store.AnalysisRecord) (bool, error) {
	now := s.clock().UTC()
	startYear, startMonth := s.analysisStartMonth(record, now)
	var window analysis.Window
	_ = json.Unmarshal(record.Window, &window)
	months := (now.Year()-startYear)*12 + int(now.Month()) - startMonth + 1
	if months <= 0 {
		months = 1
	}
	const maxRefreshMonths = 3
	if months > maxRefreshMonths {
		return true, nil
	}
	coverage := coverageEnd(record)
	if coverage.IsZero() {
		return true, nil
	}

	year, month := startYear, startMonth
	for range months {
		games, err := s.upstream.MonthGames(ctx, username, year, month)
		if err != nil {
			return false, err
		}
		for i := range games.Games {
			game := &games.Games[i]
			// Only the analysed time class and supported chess games can become
			// facts; variants, unrated games and games without PGN never do, so
			// they must not look like unanalysed data.
			if window.TimeClass != "" && game.TimeClass != window.TimeClass {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(game.Rules), "chess") {
				continue
			}
			if game.Rated != nil && !*game.Rated {
				continue
			}
			if strings.TrimSpace(game.PGN) == "" {
				continue
			}
			if game.EndTime == 0 {
				return true, nil
			}
			if time.Unix(game.EndTime, 0).UTC().After(coverage) {
				return true, nil
			}
		}
		year, month = nextMonth(year, month)
	}
	return false, nil
}

// coverageEnd returns the exclusive upper bound of games already covered by a
// published card. data_through is the exact latest fact; a date-only window is
// extended to the next midnight so the whole stored day counts as covered.
func coverageEnd(record store.AnalysisRecord) time.Time {
	if record.DataThrough != nil {
		return record.DataThrough.UTC()
	}
	var window analysis.Window
	if err := json.Unmarshal(record.Window, &window); err != nil {
		return time.Time{}
	}
	if to, err := time.Parse(time.RFC3339, window.To); err == nil {
		return to
	}
	if to, err := time.Parse("2006-01-02", window.To); err == nil {
		return to.AddDate(0, 0, 1)
	}
	return time.Time{}
}

// analysisStartMonth returns the month of the latest game the stored analysis
// covered. Both a full timestamp and a date-only window are accepted; an
// unreadable window falls back to the current month.
func (s *Server) analysisStartMonth(record store.AnalysisRecord, now time.Time) (year, month int) {
	var window analysis.Window
	if err := json.Unmarshal(record.Window, &window); err == nil {
		for _, layout := range []string{time.RFC3339, "2006-01-02"} {
			to, err := time.Parse(layout, window.To)
			if err == nil {
				return to.Year(), int(to.Month())
			}
		}
	}
	if record.DataThrough != nil {
		return record.DataThrough.Year(), int(record.DataThrough.Month())
	}
	return now.Year(), int(now.Month())
}

func nextMonth(year, month int) (nextYear, nextMonth int) {
	if month >= 12 {
		return year + 1, 1
	}
	return year, month + 1
}

func (s *Server) writeCooldown(w http.ResponseWriter, r *http.Request, key string) {
	ttl, err := s.cooldowns.TTL(r.Context(), key)
	if err != nil {
		s.log.WarnContext(r.Context(), "read refresh cooldown", slog.Any("error", err))
	}
	if ttl <= 0 {
		ttl = s.cfg.RefreshCooldown
	}
	if ttl <= 0 {
		ttl = time.Hour
	}
	retry := int(ttl.Seconds())
	if retry < 1 {
		retry = 1
	}
	until := s.clock().Add(ttl).UTC().Format(time.RFC3339)
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	writeError(w, http.StatusTooManyRequests, "refresh_cooldown",
		"This player was refreshed recently; try again later.",
		map[string]any{"can_refresh_at": until, "retry_after_seconds": retry})
}

func (s *Server) writeUpstreamError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, chesscom.ErrPlayerNotFound):
		writeError(w, http.StatusNotFound, "player_not_found", "Chess.com does not know that player.", nil)
	case errors.Is(err, chesscom.ErrGone):
		writeError(w, http.StatusGone, "account_closed", "That Chess.com account is closed.", nil)
	case errors.Is(err, chesscom.ErrRateLimited):
		var limitErr *chesscom.RateLimitError
		if errors.As(err, &limitErr) && limitErr.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int(limitErr.RetryAfter.Seconds())))
		}
		writeError(w, http.StatusServiceUnavailable, "upstream_unavailable",
			"Chess.com is rate limiting us; try again shortly.", nil)
	default:
		s.log.ErrorContext(r.Context(), "upstream refresh", slog.Any("error", err))
		writeError(w, http.StatusBadGateway, "upstream_error", "Could not reach Chess.com.", nil)
	}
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
		s.log.ErrorContext(r.Context(), "get job", slog.Any("error", err))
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
	s.writeAnalysis(w, r, username, http.StatusOK)
}

// compare returns two current analyses. A missing side is named explicitly so
// the client can offer to analyse that player.
func (s *Server) compare(w http.ResponseWriter, r *http.Request) {
	a := strings.TrimSpace(r.URL.Query().Get("a"))
	b := strings.TrimSpace(r.URL.Query().Get("b"))
	sides := []struct {
		key      string
		username string
	}{{"a", a}, {"b", b}}
	for _, side := range sides {
		if err := chesscom.ValidateUsername(side.username); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_username",
				"Both a and b must be valid usernames.", map[string]any{"parameter": side.key})
			return
		}
	}
	if strings.EqualFold(a, b) {
		writeError(w, http.StatusBadRequest, "same_player", "Choose two different players to compare.", nil)
		return
	}

	bodies := make(map[string]json.RawMessage, 2)
	missing := make([]string, 0, 2)
	for _, side := range sides {
		body, err := s.loadAnalysis(r.Context(), side.username)
		if err != nil {
			if errors.Is(err, errPlayerNotFound) || errors.Is(err, errAnalysisNotFound) {
				missing = append(missing, side.key)
				continue
			}
			s.log.ErrorContext(r.Context(), "load comparison", slog.Any("error", err))
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load both analyses.", nil)
			return
		}
		decorated, err := s.decorateAnalysis(r.Context(), side.username, body)
		if err != nil {
			s.log.ErrorContext(r.Context(), "decorate comparison", slog.Any("error", err))
			writeError(w, http.StatusInternalServerError, "internal_error", "Could not load both analyses.", nil)
			return
		}
		bodies[side.key] = decorated
	}
	if len(missing) > 0 {
		writeError(w, http.StatusConflict, "analysis_not_found",
			"One or both players have not been analysed yet.",
			map[string]any{"missing": missing})
		return
	}
	writeJSON(w, http.StatusOK, bodies)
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
