package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Kashaan-Ekhlas/chesstalk/internal/analysis"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/coach"
	"github.com/Kashaan-Ekhlas/chesstalk/internal/llm"
)

const maxChatBodyBytes = 64 << 10

// chat streams a scoped coach answer over SSE. It is the only cost-bearing
// endpoint that streams; rate limits fail closed because a missing limiter
// would make LLM spend unmetered.
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "chat", s.cfg.RateLimitChatPerMinute, true) {
		return
	}
	username, ok := usernameParam(w, r)
	if !ok {
		return
	}
	timeClass, ok := timeClassParam(w, r)
	if !ok {
		return
	}
	if s.llm == nil {
		writeError(w, http.StatusServiceUnavailable, "coach_unavailable",
			"The coach is not configured on this instance. The stats-based insights still work.", nil)
		return
	}

	lower := strings.ToLower(username)
	if s.limiter != nil {
		result, err := s.limiter.Allow(r.Context(), "chat-player", lower, s.cfg.RateLimitChatPerMinute)
		if err != nil {
			s.log.WarnContext(r.Context(), "chat player limit", slog.Any("error", err))
			writeError(w, http.StatusServiceUnavailable, "rate_limiter_unavailable",
				"Rate limiting is unavailable; try again shortly.", nil)
			return
		}
		if !result.Allowed {
			retry := int(result.RetryAfter.Seconds() + 0.999)
			if retry < 1 {
				retry = 1
			}
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			writeError(w, http.StatusTooManyRequests, "rate_limited",
				"The coach is receiving too many questions. Try again shortly.",
				map[string]any{"retry_after_seconds": retry})
			return
		}
	}

	body, ok := decodeChatRequest(w, r)
	if !ok {
		return
	}

	raw, err := s.loadAnalysis(r.Context(), username, timeClass)
	if err != nil {
		if errors.Is(err, errPlayerNotFound) || errors.Is(err, errAnalysisNotFound) {
			writeError(w, http.StatusConflict, "analysis_not_found",
				"Analyse this player before asking the coach.", nil)
			return
		}
		s.log.ErrorContext(r.Context(), "load analysis for chat", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error",
			"Could not load this player's analysis.", nil)
		return
	}
	var current analysis.PlayerAnalysis
	if err := json.Unmarshal(raw, &current); err != nil {
		s.log.ErrorContext(r.Context(), "decode analysis for chat", slog.Any("error", err))
		writeError(w, http.StatusInternalServerError, "internal_error",
			"Could not read this player's analysis.", nil)
		return
	}

	request, err := coach.NewChat().BuildRequest(current, body.Messages)
	if err != nil {
		switch {
		case errors.Is(err, coach.ErrMessageTooLong), errors.Is(err, coach.ErrChatInputTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "chat_input_too_large",
				"Shorten the conversation and try again.", nil)
		case errors.Is(err, coach.ErrInvalidRole):
			writeError(w, http.StatusBadRequest, "invalid_role",
				"Messages must use the role user or assistant.", nil)
		default:
			writeError(w, http.StatusBadRequest, "invalid_chat",
				"Send at least one user message.", nil)
		}
		return
	}

	// Reserve budget only for a request that can actually reach the provider.
	// Invalid bodies must not consume the shared daily cap.
	if s.dailyCap != nil {
		allowed, err := s.dailyCap.Allow(r.Context())
		if err != nil {
			s.log.WarnContext(r.Context(), "llm daily cap check", slog.Any("error", err))
			writeError(w, http.StatusServiceUnavailable, "coach_unavailable",
				"The coach is taking a break. Try again later.", nil)
			return
		}
		if !allowed {
			now := s.clock()
			until := nextUTCMidnight(now)
			w.Header().Set("Retry-After", strconv.Itoa(int(until.Sub(now).Seconds())+1))
			writeError(w, http.StatusTooManyRequests, "daily_cap_reached",
				"The coach has reached today's request limit. Try again tomorrow.",
				map[string]any{"resets_at": until.Format(time.RFC3339)})
			return
		}
	}

	stream, err := s.llm.Stream(r.Context(), request)
	if err != nil {
		s.writeLLMError(w, r, err)
		return
	}
	s.streamChat(w, r, stream)
}

func decodeChatRequest(w http.ResponseWriter, r *http.Request) (coach.ChatRequest, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxChatBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var body coach.ChatRequest
	if err := decoder.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "chat_input_too_large",
				"Shorten the conversation and try again.", nil)
			return coach.ChatRequest{}, false
		}
		writeError(w, http.StatusBadRequest, "invalid_json",
			"Send a JSON body with a messages array.", nil)
		return coach.ChatRequest{}, false
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "chat_input_too_large",
				"Shorten the conversation and try again.", nil)
			return coach.ChatRequest{}, false
		}
		writeError(w, http.StatusBadRequest, "invalid_json",
			"Send exactly one JSON object.", nil)
		return coach.ChatRequest{}, false
	}
	return body, true
}

// writeLLMError maps pre-stream provider failures to JSON envelopes. Once SSE
// headers are sent, errors are delivered as an SSE event instead.
func (s *Server) writeLLMError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, llm.ErrBlocked) {
		writeError(w, http.StatusUnprocessableEntity, "content_blocked",
			"The coach could not answer that. Try rephrasing your question.", nil)
		return
	}
	var httpErr *llm.HTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusTooManyRequests {
		retry := int(httpErr.RetryAfter.Seconds() + 0.999)
		if retry > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
		}
		writeError(w, http.StatusTooManyRequests, "coach_busy",
			"The coach is at its limit right now. Try again shortly.", nil)
		return
	}
	s.log.ErrorContext(r.Context(), "coach completion failed", slog.Any("error", err))
	writeError(w, http.StatusBadGateway, "coach_error",
		"The coach is unavailable right now. Try again shortly.", nil)
}

func (s *Server) streamChat(w http.ResponseWriter, r *http.Request, stream <-chan llm.Chunk) {
	header := w.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache, no-transform")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	controller := http.NewResponseController(w)
	_ = controller.Flush()
	if _, err := io.WriteString(w, ": connected\n\n"); err != nil {
		return
	}
	_ = controller.Flush()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			if errors.Is(r.Context().Err(), context.DeadlineExceeded) {
				_ = writeSSE(w, "error", map[string]string{
					"code":    "coach_timeout",
					"message": "The coach took too long. Try a shorter question.",
				})
				_ = writeSSE(w, "done", map[string]bool{"done": true})
				_ = controller.Flush()
			}
			return
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
		case chunk, ok := <-stream:
			if !ok {
				_ = writeSSE(w, "done", map[string]bool{"done": true})
				_ = controller.Flush()
				return
			}
			if chunk.Err != nil {
				code, message := chatStreamFailure(chunk.Err)
				_ = writeSSE(w, "error", map[string]string{"code": code, "message": message})
				_ = writeSSE(w, "done", map[string]bool{"done": true})
				_ = controller.Flush()
				return
			}
			if chunk.Text == "" {
				continue
			}
			if err := writeSSE(w, "delta", map[string]string{"text": chunk.Text}); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
		}
	}
}

func chatStreamFailure(err error) (code, message string) {
	switch {
	case errors.Is(err, llm.ErrBlocked):
		return "content_blocked", "The coach could not finish that answer. Try rephrasing."
	case errors.Is(err, llm.ErrTruncated):
		return "answer_truncated", "The coach ran out of room. Ask a shorter question."
	case errors.Is(err, llm.ErrEmpty):
		return "empty_answer", "The coach had nothing to add. Try rephrasing."
	default:
		return "coach_error", "The coach lost the thread. Try again shortly."
	}
}

func writeSSE(w io.Writer, event string, payload any) error {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, encoded); err != nil {
		return err
	}
	return nil
}

func nextUTCMidnight(now time.Time) time.Time {
	utc := now.UTC()
	return time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, 1)
}
