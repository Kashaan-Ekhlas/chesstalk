package llm

import (
	"context"
	"sync"
)

// Fake is a scriptable Client for tests. It records every request and calls
// the supplied function; when no function is set it returns a safe empty
// response so a forgotten script fails loudly rather than panicking.
type Fake struct {
	mu        sync.Mutex
	requests  []Request
	completes int
	streams   int

	CompleteFn func(ctx context.Context, req Request, call int) (Response, error)
	StreamFn   func(ctx context.Context, req Request, call int) (<-chan Chunk, error)
}

// Complete records the request and delegates to CompleteFn.
func (f *Fake) Complete(ctx context.Context, req Request) (Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.completes++
	call := f.completes
	fn := f.CompleteFn
	f.mu.Unlock()
	if fn == nil {
		return Response{}, ErrEmpty
	}
	return fn(ctx, req, call)
}

// Stream records the request and delegates to StreamFn.
func (f *Fake) Stream(ctx context.Context, req Request) (<-chan Chunk, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.streams++
	call := f.streams
	fn := f.StreamFn
	f.mu.Unlock()
	if fn == nil {
		return nil, ErrEmpty
	}
	return fn(ctx, req, call)
}

// Requests returns a copy of the requests seen so far.
func (f *Fake) Requests() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.requests...)
}

// Calls returns how many Complete and Stream calls were made.
func (f *Fake) Calls() (complete, stream int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.completes, f.streams
}

// StaticChunks returns a StreamFn that emits the provided text deltas and
// closes the channel.
func StaticChunks(deltas ...string) func(context.Context, Request, int) (<-chan Chunk, error) {
	return func(ctx context.Context, _ Request, _ int) (<-chan Chunk, error) {
		ch := make(chan Chunk, len(deltas)+1)
		go func() {
			defer close(ch)
			for _, delta := range deltas {
				select {
				case <-ctx.Done():
					return
				case ch <- Chunk{Text: delta}:
				}
			}
		}()
		return ch, nil
	}
}
