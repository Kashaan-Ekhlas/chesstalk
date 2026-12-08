// Package llm defines the provider-neutral client used for insight generation
// and coach chat. The only production implementation talks to the Google
// Gemini REST API; tests use a scripted fake.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Role identifies who produced a chat message.
type Role string

// Roles understood by every implementation.
const (
	RoleUser  Role = "user"
	RoleModel Role = "model"
)

// Message is one conversation turn.
type Message struct {
	Role Role
	Text string
}

// Request is a bounded, provider-neutral completion request.
type Request struct {
	// System is trusted, application-written instruction text. Untrusted
	// player data must be carried in Messages, never here.
	System     string
	Messages   []Message
	JSONSchema json.RawMessage
	// Temperature is a pointer so zero is a meaningful value.
	Temperature     *float64
	MaxOutputTokens int
}

// Usage reports token counts when the provider supplies them.
type Usage struct {
	PromptTokens int
	OutputTokens int
	TotalTokens  int
}

// Response is a non-streamed completion.
type Response struct {
	Text         string
	Model        string
	FinishReason string
	Usage        Usage
}

// Chunk is one streamed delta. A non-nil Err terminates the stream; the
// channel is always closed afterwards.
type Chunk struct {
	Text string
	Err  error
}

// Client is implemented by the Gemini client and the test fake.
type Client interface {
	Complete(ctx context.Context, req Request) (Response, error)
	Stream(ctx context.Context, req Request) (<-chan Chunk, error)
}

// ErrBlocked means the provider refused the prompt or completion for safety
// reasons. Callers fall back to deterministic text.
var ErrBlocked = errors.New("llm response blocked")

// ErrEmpty means the provider returned no usable text.
var ErrEmpty = errors.New("llm returned no text")

// ErrTruncated means the completion hit the output limit.
var ErrTruncated = errors.New("llm response was truncated")

// HTTPError is a non-retryable provider response.
type HTTPError struct {
	StatusCode int
	RetryAfter time.Duration
}

func (e *HTTPError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("llm status %d (retry after %s)", e.StatusCode, e.RetryAfter)
	}
	return fmt.Sprintf("llm status %d", e.StatusCode)
}

// RetryableStatus reports whether a provider status should be retried.
func RetryableStatus(code int) bool {
	return code == http.StatusTooManyRequests || code >= 500
}
