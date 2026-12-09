package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DefaultBaseURL is the Gemini REST root.
const DefaultBaseURL = "https://generativelanguage.googleapis.com"

const (
	maxResponseBytes = 8 << 20
	maxErrorBytes    = 4 << 10
	maxRetryWait     = 5 * time.Second
)

// GeminiConfig configures the REST client. Tests override BaseURL, HTTPClient,
// RetryBase and Sleep to avoid real network calls and long waits.
type GeminiConfig struct {
	APIKey     string
	Model      string
	BaseURL    string
	UserAgent  string
	HTTPClient *http.Client
	Timeout    time.Duration
	MaxRetries int
	RetryBase  time.Duration
	Sleep      func(context.Context, time.Duration) error
	Log        *slog.Logger
}

// Gemini is a plain net/http client for the Gemini generateContent API.
type Gemini struct {
	apiKey     string
	model      string
	baseURL    string
	userAgent  string
	http       *http.Client
	timeout    time.Duration
	maxRetries int
	retryBase  time.Duration
	sleep      func(context.Context, time.Duration) error
	log        *slog.Logger
}

// NewGemini validates the configuration and returns a client. The API key is
// held only in memory and sent in the x-goog-api-key header.
func NewGemini(cfg GeminiConfig) (*Gemini, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("gemini api key is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("gemini model is required")
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("gemini base url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("gemini base url must be http or https")
	}
	if parsed.Hostname() == "" {
		return nil, errors.New("gemini base url must include a host")
	}
	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("gemini base url must use https unless the host is loopback")
	}
	if cfg.MaxRetries < 0 {
		return nil, errors.New("gemini max retries must not be negative")
	}
	if cfg.RetryBase <= 0 {
		cfg.RetryBase = 500 * time.Millisecond
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	baseClient := &http.Client{}
	if cfg.HTTPClient != nil {
		baseClient = cfg.HTTPClient
	}
	// Never follow a redirect: the API key is a custom header, so a cross-origin
	// or HTTPS-to-HTTP redirect could expose it. A 3xx is returned as HTTPError.
	client := *baseClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	cfg.HTTPClient = &client
	if cfg.Sleep == nil {
		cfg.Sleep = sleepContext
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Gemini{
		apiKey: cfg.APIKey, model: cfg.Model, baseURL: base,
		userAgent: cfg.UserAgent, http: cfg.HTTPClient, timeout: cfg.Timeout,
		maxRetries: cfg.MaxRetries, retryBase: cfg.RetryBase,
		sleep: cfg.Sleep, log: cfg.Log,
	}, nil
}

// Complete sends one non-streamed request.
func (g *Gemini) Complete(ctx context.Context, req Request) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()

	body, err := g.requestBody(req)
	if err != nil {
		return Response{}, err
	}
	resp, err := g.post(ctx, g.methodURL("generateContent", ""), body)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return Response{}, fmt.Errorf("read gemini response: %w", err)
	}
	parsed, err := decodeGemini(payload)
	if err != nil {
		return Response{}, err
	}
	g.logUsage(ctx, parsed, "complete")
	return toResponse(parsed)
}

// Stream sends a streaming request and forwards text deltas. The request is
// started synchronously so status errors are returned as normal errors; the
// channel is closed after a final error (if any).
func (g *Gemini) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	parentCtx := ctx
	streamCtx, cancel := context.WithTimeout(ctx, g.timeout)

	body, err := g.requestBody(req)
	if err != nil {
		cancel()
		return nil, err
	}
	//nolint:bodyclose // ownership passes to the stream goroutine below
	resp, err := g.post(streamCtx, g.methodURL("streamGenerateContent", "alt=sse"), body)
	if err != nil {
		cancel()
		return nil, err
	}

	emitter := newChunkEmitter(parentCtx, g.timeout)
	go func() {
		defer func() { _ = resp.Body.Close() }()
		defer cancel()
		g.readStream(parentCtx, streamCtx, resp.Body, emitter)
		emitter.close()
	}()
	return emitter.out, nil
}

func (g *Gemini) readStream(parentCtx, streamCtx context.Context, body io.Reader, out *chunkEmitter) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), maxResponseBytes)

	var (
		emitted  bool
		terminal bool
		lastMeta geminiResponse
	)
	for scanner.Scan() {
		if streamCtx.Err() != nil {
			g.finishInterrupted(parentCtx, streamCtx, out, streamCtx.Err())
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			terminal = true
			continue
		}
		parsed, err := decodeGemini([]byte(payload))
		if err != nil {
			out.send(Chunk{Err: err})
			return
		}
		lastMeta = parsed
		if reason := blockedReason(parsed); reason != "" {
			out.send(Chunk{Err: fmt.Errorf("%w: %s", ErrBlocked, reason)})
			return
		}
		for _, candidate := range parsed.Candidates {
			if candidate.FinishReason != "" {
				terminal = true
			}
			for _, part := range candidate.Content.Parts {
				if part.Text == "" {
					continue
				}
				emitted = true
				out.send(Chunk{Text: part.Text})
			}
			if candidate.FinishReason == "MAX_TOKENS" {
				out.send(Chunk{Err: ErrTruncated})
				return
			}
		}
	}
	if parentCtx.Err() != nil {
		return
	}
	if err := scanner.Err(); err != nil {
		g.finishInterrupted(parentCtx, streamCtx, out, err)
		return
	}
	if !terminal {
		if !emitted {
			out.send(Chunk{Err: ErrEmpty})
		} else {
			out.send(Chunk{Err: fmt.Errorf("%w: stream ended before a finish reason", ErrTruncated)})
		}
		return
	}
	if !emitted {
		out.send(Chunk{Err: ErrEmpty})
		return
	}
	g.logUsage(streamCtx, lastMeta, "stream")
}

// finishInterrupted reports a timeout or read failure as a terminal error.
// Caller cancellation stays silent, and the final send is bounded so a
// consumer that stopped reading cannot leak the goroutine.
func (g *Gemini) finishInterrupted(parentCtx, streamCtx context.Context, out *chunkEmitter, readErr error) {
	if parentCtx.Err() != nil {
		return
	}
	if errors.Is(streamCtx.Err(), context.DeadlineExceeded) {
		out.send(Chunk{Err: fmt.Errorf("%w: stream deadline exceeded", ErrTruncated)})
		return
	}
	if readErr == nil {
		readErr = errors.New("stream interrupted")
	}
	out.send(Chunk{Err: fmt.Errorf("read gemini stream: %w", readErr)})
}

func (g *Gemini) requestBody(req Request) ([]byte, error) {
	contents := make([]geminiContent, 0, len(req.Messages))
	for _, message := range req.Messages {
		role := "user"
		if message.Role == RoleModel {
			role = "model"
		}
		contents = append(contents, geminiContent{
			Role:  role,
			Parts: []geminiPart{{Text: message.Text}},
		})
	}
	payload := geminiRequest{
		Contents: contents,
		GenerationConfig: geminiGenerationConfig{
			Temperature:     req.Temperature,
			MaxOutputTokens: req.MaxOutputTokens,
			ResponseMIMEType: func() string {
				if len(req.JSONSchema) > 0 {
					return "application/json"
				}
				return ""
			}(),
			ResponseSchema: req.JSONSchema,
		},
	}
	if strings.TrimSpace(req.System) != "" {
		payload.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: req.System}},
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal gemini request: %w", err)
	}
	return body, nil
}

func (g *Gemini) methodURL(method, query string) string {
	base := g.baseURL
	if !strings.HasSuffix(base, "/v1beta") {
		base += "/v1beta"
	}
	target := base + "/models/" + url.PathEscape(g.model) + ":" + method
	if query != "" {
		target += "?" + query
	}
	return target
}

// post performs the request with bounded retries on 429 and 5xx. The API key
// is sent as a header, never in the URL or logs.
func (g *Gemini) post(ctx context.Context, target string, body []byte) (*http.Response, error) {
	attempts := g.maxRetries + 1
	var lastErr error
	for attempt := range attempts {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("build gemini request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-goog-api-key", g.apiKey)
		if g.userAgent != "" {
			req.Header.Set("User-Agent", g.userAgent)
		}

		resp, err := g.http.Do(req)
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt+1 < attempts {
				if err := g.wait(ctx, attempt, 0); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("gemini request: %w", err)
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return resp, nil
		}

		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxErrorBytes))
		_ = resp.Body.Close()
		lastErr = &HTTPError{StatusCode: resp.StatusCode, RetryAfter: retryAfter}
		if !RetryableStatus(resp.StatusCode) || attempt+1 >= attempts {
			return nil, lastErr
		}
		g.log.WarnContext(ctx, "retrying gemini request",
			slog.Int("status", resp.StatusCode), slog.Int("attempt", attempt+1))
		if err := g.wait(ctx, attempt, retryAfter); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

func (g *Gemini) wait(ctx context.Context, attempt int, retryAfter time.Duration) error {
	delay := g.retryBase << attempt
	if delay > maxRetryWait {
		delay = maxRetryWait
	}
	// Do not shorten a provider-requested delay. The request context still
	// bounds the wait, and an expired deadline returns instead of retrying.
	if retryAfter > delay {
		delay = retryAfter
	}
	return g.sleep(ctx, delay)
}

type geminiRequest struct {
	SystemInstruction *geminiContent         `json:"system_instruction,omitempty"`
	Contents          []geminiContent        `json:"contents"`
	GenerationConfig  geminiGenerationConfig `json:"generationConfig"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiGenerationConfig struct {
	Temperature      *float64        `json:"temperature,omitempty"`
	MaxOutputTokens  int             `json:"maxOutputTokens,omitempty"`
	ResponseMIMEType string          `json:"responseMimeType,omitempty"`
	ResponseSchema   json.RawMessage `json:"responseSchema,omitempty"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
		TotalTokenCount      int `json:"totalTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

func decodeGemini(payload []byte) (geminiResponse, error) {
	var parsed geminiResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return geminiResponse{}, fmt.Errorf("decode gemini response: %w", err)
	}
	return parsed, nil
}

func toResponse(parsed geminiResponse) (Response, error) {
	if reason := blockedReason(parsed); reason != "" {
		return Response{}, fmt.Errorf("%w: %s", ErrBlocked, reason)
	}
	if len(parsed.Candidates) == 0 {
		return Response{}, ErrEmpty
	}
	var text strings.Builder
	finish := ""
	for _, candidate := range parsed.Candidates {
		finish = candidate.FinishReason
		if candidate.FinishReason == "MAX_TOKENS" {
			return Response{}, ErrTruncated
		}
		for _, part := range candidate.Content.Parts {
			text.WriteString(part.Text)
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return Response{}, ErrEmpty
	}
	return Response{
		Text:         text.String(),
		Model:        parsed.ModelVersion,
		FinishReason: finish,
		Usage: Usage{
			PromptTokens: parsed.UsageMetadata.PromptTokenCount,
			OutputTokens: parsed.UsageMetadata.CandidatesTokenCount,
			TotalTokens:  parsed.UsageMetadata.TotalTokenCount,
		},
	}, nil
}

func blockedReason(parsed geminiResponse) string {
	if parsed.PromptFeedback.BlockReason != "" {
		return "prompt:" + parsed.PromptFeedback.BlockReason
	}
	for _, candidate := range parsed.Candidates {
		switch candidate.FinishReason {
		case "SAFETY", "RECITATION", "BLOCKLIST", "PROHIBITED_CONTENT", "SPII":
			return "finish:" + candidate.FinishReason
		}
	}
	return ""
}

func (g *Gemini) logUsage(ctx context.Context, parsed geminiResponse, mode string) {
	usage := parsed.UsageMetadata
	g.log.InfoContext(ctx, "llm request",
		slog.String("mode", mode),
		slog.String("model", g.model),
		slog.Int("prompt_tokens", usage.PromptTokenCount),
		slog.Int("output_tokens", usage.CandidatesTokenCount),
		slog.Int("total_tokens", usage.TotalTokenCount))
}

func parseRetryAfter(value string) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(value); err == nil {
		if delay := time.Until(when); delay > 0 {
			return delay
		}
	}
	return 0
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// chunkEmitter decouples SSE parsing from a slow consumer with an internal
// queue. A terminal error is never dropped because the output channel was full.
// The request context and a per-delivery bound keep the goroutine from leaking
// when a caller abandons the channel without cancelling.
type chunkEmitter struct {
	ctx     context.Context
	out     chan Chunk
	wake    chan struct{}
	timeout time.Duration
	mu      sync.Mutex
	queue   []Chunk
	closed  bool
}

func newChunkEmitter(ctx context.Context, timeout time.Duration) *chunkEmitter {
	e := &chunkEmitter{
		ctx:     ctx,
		out:     make(chan Chunk),
		wake:    make(chan struct{}, 1),
		timeout: timeout,
	}
	go e.run()
	return e
}

func (e *chunkEmitter) send(chunk Chunk) {
	e.mu.Lock()
	if !e.closed {
		e.queue = append(e.queue, chunk)
	}
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *chunkEmitter) close() {
	e.mu.Lock()
	e.closed = true
	e.mu.Unlock()
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *chunkEmitter) run() {
	defer close(e.out)
	for {
		chunk, ok := e.next()
		if !ok {
			return
		}
		if !e.deliver(chunk) {
			return
		}
		if chunk.Err != nil {
			return
		}
	}
}

// deliver waits for the consumer, caller cancellation, or the delivery bound.
// A paused consumer still receives queued chunks (including a terminal error)
// as long as it resumes before the bound.
func (e *chunkEmitter) deliver(chunk Chunk) bool {
	if e.timeout <= 0 {
		select {
		case e.out <- chunk:
			return true
		case <-e.ctx.Done():
			return false
		}
	}
	timer := time.NewTimer(e.timeout)
	defer timer.Stop()
	select {
	case e.out <- chunk:
		return true
	case <-e.ctx.Done():
		return false
	case <-timer.C:
		return false
	}
}

func (e *chunkEmitter) next() (Chunk, bool) {
	for {
		e.mu.Lock()
		if len(e.queue) > 0 {
			chunk := e.queue[0]
			e.queue = e.queue[1:]
			e.mu.Unlock()
			return chunk, true
		}
		closed := e.closed
		e.mu.Unlock()
		if closed {
			return Chunk{}, false
		}
		select {
		case <-e.wake:
		case <-e.ctx.Done():
			return Chunk{}, false
		}
	}
}
