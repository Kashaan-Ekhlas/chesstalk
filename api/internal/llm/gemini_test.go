package llm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, server *httptest.Server, mutate func(*GeminiConfig)) *Gemini {
	t.Helper()
	cfg := GeminiConfig{
		APIKey:     "test-key",
		Model:      "test-model",
		BaseURL:    server.URL,
		UserAgent:  "chesstalk/0.1 (contact: test@example.com)",
		HTTPClient: server.Client(),
		Timeout:    5 * time.Second,
		MaxRetries: 2,
		RetryBase:  time.Millisecond,
		Sleep:      func(context.Context, time.Duration) error { return nil },
	}
	if mutate != nil {
		mutate(&cfg)
	}
	client, err := NewGemini(cfg)
	if err != nil {
		t.Fatalf("NewGemini() error = %v", err)
	}
	return client
}

func completeBody(text string) string {
	payload, _ := json.Marshal(map[string]any{
		"candidates": []map[string]any{{
			"content":      map[string]any{"parts": []map[string]string{{"text": text}}},
			"finishReason": "STOP",
		}},
		"usageMetadata": map[string]int{
			"promptTokenCount": 10, "candidatesTokenCount": 5, "totalTokenCount": 15,
		},
	})
	return string(payload)
}

func TestGeminiCompleteSendsScopedRequest(t *testing.T) {
	var (
		gotPath   string
		gotHeader string
		gotAgent  string
		gotBody   map[string]any
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHeader = r.Header.Get("x-goog-api-key")
		gotAgent = r.Header.Get("User-Agent")
		if strings.Contains(r.URL.RawQuery, "key") {
			t.Errorf("api key leaked into query: %s", r.URL.RawQuery)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotBody)
		_, _ = io.WriteString(w, completeBody(`{"summary":"ok"}`))
	}))
	defer server.Close()

	temperature := 0.2
	client := testClient(t, server, nil)
	resp, err := client.Complete(context.Background(), Request{
		System:          "system rules",
		Messages:        []Message{{Role: RoleUser, Text: "hello"}},
		Temperature:     &temperature,
		MaxOutputTokens: 100,
		JSONSchema:      json.RawMessage(`{"type":"object"}`),
	})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if resp.Text != `{"summary":"ok"}` || resp.Usage.TotalTokens != 15 {
		t.Errorf("response = %+v", resp)
	}
	if gotHeader != "test-key" {
		t.Errorf("api key header = %q", gotHeader)
	}
	if gotAgent != "chesstalk/0.1 (contact: test@example.com)" {
		t.Errorf("user agent = %q", gotAgent)
	}
	if gotPath != "/v1beta/models/test-model:generateContent" {
		t.Errorf("path = %q", gotPath)
	}
	if gotBody["system_instruction"] == nil {
		t.Error("system instruction missing")
	}
	config, _ := gotBody["generationConfig"].(map[string]any)
	if config["responseMimeType"] != "application/json" || config["responseSchema"] == nil {
		t.Errorf("generation config = %+v", config)
	}
	if config["maxOutputTokens"] != float64(100) || config["temperature"] != 0.2 {
		t.Errorf("generation config values = %+v", config)
	}
}

func TestGeminiRetriesTransientStatus(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, completeBody("recovered"))
	}))
	defer server.Close()

	var waits []time.Duration
	client := testClient(t, server, func(cfg *GeminiConfig) {
		cfg.Sleep = func(_ context.Context, delay time.Duration) error {
			waits = append(waits, delay)
			return nil
		}
	})
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if resp.Text != "recovered" || attempts.Load() != 3 {
		t.Errorf("text = %q attempts = %d", resp.Text, attempts.Load())
	}
	if len(waits) != 2 {
		t.Errorf("waits = %v", waits)
	}
}

func TestGeminiHonoursRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, completeBody("ok"))
	}))
	defer server.Close()

	var waited time.Duration
	client := testClient(t, server, func(cfg *GeminiConfig) {
		cfg.Sleep = func(_ context.Context, delay time.Duration) error {
			waited = delay
			return nil
		}
	})
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if waited != 3*time.Second {
		t.Errorf("waited = %s, want 3s", waited)
	}
}

func TestGeminiDoesNotShortenRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, completeBody("ok"))
	}))
	defer server.Close()

	var waited time.Duration
	client := testClient(t, server, func(cfg *GeminiConfig) {
		cfg.Sleep = func(_ context.Context, delay time.Duration) error {
			waited = delay
			return nil
		}
	})
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatalf("Complete() error = %v", err)
	}
	if waited != 30*time.Second {
		t.Errorf("waited = %s, want 30s", waited)
	}
}

func TestGeminiDoesNotForwardAPIKeyOnRedirect(t *testing.T) {
	var targetHit atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHit.Store(true)
		if r.Header.Get("x-goog-api-key") != "" {
			t.Error("api key forwarded to redirect target")
		}
	}))
	defer target.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()

	client := testClient(t, origin, nil)
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("error = %v, want redirect status", err)
	}
	if targetHit.Load() {
		t.Error("redirect target was contacted")
	}
}

func TestGeminiNonRetryableStatus(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	client := testClient(t, server, nil)
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("error = %v", err)
	}
	if attempts.Load() != 1 {
		t.Errorf("attempts = %d, want 1", attempts.Load())
	}
}

func TestGeminiRetryExhaustion(t *testing.T) {
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer server.Close()

	client := testClient(t, server, func(cfg *GeminiConfig) { cfg.MaxRetries = 1 })
	_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusBadGateway {
		t.Fatalf("error = %v", err)
	}
	if attempts.Load() != 2 {
		t.Errorf("attempts = %d, want 2", attempts.Load())
	}
}

func TestGeminiBlockedAndEmptyResponses(t *testing.T) {
	cases := []struct {
		name string
		body string
		want error
	}{
		{"prompt feedback", `{"promptFeedback":{"blockReason":"SAFETY"}}`, ErrBlocked},
		{"safety finish", `{"candidates":[{"finishReason":"SAFETY"}]}`, ErrBlocked},
		{"max tokens", `{"candidates":[{"content":{"parts":[{"text":"partial"}]},"finishReason":"MAX_TOKENS"}]}`, ErrTruncated},
		{"no candidates", `{"candidates":[]}`, ErrEmpty},
		{"empty text", `{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}]}`, ErrEmpty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			client := testClient(t, server, nil)
			_, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestGeminiStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("alt") != "sse" {
			t.Errorf("alt = %q", r.URL.Query().Get("alt"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"Hel"}]}}]}`+"\n\n")
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"lo"}]},"finishReason":"STOP"}],"usageMetadata":{"totalTokenCount":15}}`+"\n\n")
	}))
	defer server.Close()

	client := testClient(t, server, nil)
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	var text strings.Builder
	for chunk := range stream {
		if chunk.Err != nil {
			t.Fatalf("chunk error = %v", chunk.Err)
		}
		text.WriteString(chunk.Text)
	}
	if text.String() != "Hello" {
		t.Errorf("text = %q, want Hello", text.String())
	}
}

func TestGeminiStreamStopsWhenConsumerAbandons(t *testing.T) {
	delta := `data: {"candidates":[{"content":{"parts":[{"text":"x"}]}}]}` + "\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Error("test server cannot flush")
			return
		}
		for range 5 {
			_, _ = io.WriteString(w, delta)
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	client := testClient(t, server, func(cfg *GeminiConfig) {
		cfg.Timeout = 120 * time.Millisecond
	})
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	if _, ok := <-stream; !ok {
		t.Fatal("stream closed before delivering a delta")
	}
	// Abandon the channel past the configured delivery bound; the emitter must
	// release its goroutine instead of blocking forever.
	time.Sleep(350 * time.Millisecond)
	select {
	case _, ok := <-stream:
		if ok {
			t.Error("stream delivered another chunk after the delivery bound")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("emitter leaked after the consumer stopped reading")
	}
}

func TestGeminiStreamKeepsTerminalErrorWhenConsumerPauses(t *testing.T) {
	delta := `data: {"candidates":[{"content":{"parts":[{"text":"x"}]}}]}` + "\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat(delta, 16))
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[]},"finishReason":"MAX_TOKENS"}]}`+"\n\n")
	}))
	defer server.Close()

	client := testClient(t, server, nil)
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	// Pause longer than the old terminal-send timeout with the delta buffer full.
	time.Sleep(1100 * time.Millisecond)
	var got error
	for chunk := range stream {
		if chunk.Err != nil {
			got = chunk.Err
		}
	}
	if !errors.Is(got, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", got)
	}
}

func TestGeminiStreamRequiresFinishReason(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"cut"}]}}]}`+"\n\n")
	}))
	defer server.Close()

	client := testClient(t, server, nil)
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	var got error
	for chunk := range stream {
		if chunk.Err != nil {
			got = chunk.Err
		}
	}
	if !errors.Is(got, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", got)
	}
}

func TestGeminiStreamTimeoutIsTerminalError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"one"}]}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	client := testClient(t, server, func(cfg *GeminiConfig) { cfg.Timeout = 100 * time.Millisecond })
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	var got error
	for chunk := range stream {
		if chunk.Err != nil {
			got = chunk.Err
		}
	}
	if !errors.Is(got, ErrTruncated) {
		t.Fatalf("error = %v, want ErrTruncated", got)
	}
}

func TestGeminiStreamBlocked(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `data: {"promptFeedback":{"blockReason":"SAFETY"}}`+"\n\n")
	}))
	defer server.Close()

	client := testClient(t, server, nil)
	stream, err := client.Stream(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	var got error
	for chunk := range stream {
		if chunk.Err != nil {
			got = chunk.Err
		}
	}
	if !errors.Is(got, ErrBlocked) {
		t.Fatalf("error = %v, want ErrBlocked", got)
	}
}

func TestGeminiStreamCancellation(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"candidates":[{"content":{"parts":[{"text":"one"}]}}]}`+"\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	client := testClient(t, server, nil)
	stream, err := client.Stream(ctx, Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	<-started
	<-stream // one delta
	cancel()
	for range stream {
	}
}

func TestGeminiValidation(t *testing.T) {
	if _, err := NewGemini(GeminiConfig{}); err == nil {
		t.Error("empty config accepted")
	}
	if _, err := NewGemini(GeminiConfig{APIKey: "k", Model: "m", BaseURL: "ftp://example.com"}); err == nil {
		t.Error("ftp base accepted")
	}
	if _, err := NewGemini(GeminiConfig{APIKey: "k", Model: "m", BaseURL: "https:///v1"}); err == nil {
		t.Error("base without host accepted")
	}
	if _, err := NewGemini(GeminiConfig{APIKey: "k", Model: "m", BaseURL: "http://example.com"}); err == nil {
		t.Error("remote plain-http base accepted")
	}
}
