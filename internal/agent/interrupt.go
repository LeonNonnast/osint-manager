package agent

import (
	"context"
	"sync"
)

// InterruptibleContext wraps context.WithCancel so the agent
// loop has a single, named handle for human-initiated aborts.
// The wrapper is a tiny value type on purpose — it does not own
// the parent context, it only adds a Cancel function the
// operator can call from a UI, an HTTP handler, or a CLI
// command.
//
// The wrapper is safe for concurrent use: the Cancel function
// is idempotent, and the first call wins so a flurry of cancel
// signals from the UI never produces a panic.
type InterruptibleContext struct {
	ctx     context.Context
	cancel  context.CancelFunc
	canceled bool
	mu      sync.Mutex
}

// NewInterruptibleContext derives a child context from parent
// that can be cancelled by calling the returned Cancel. The
// child inherits the parent's values and deadline; cancelling
// the child does not affect the parent.
//
// Returns the interruptible context, the Cancel function, and
// the underlying context the loop should use. The Cancel
// function must be called (eventually) to free resources — the
// caller can hand it to the operator directly, or store it in
// a supervisor for later reuse.
func NewInterruptibleContext(parent context.Context) (*InterruptibleContext, context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &InterruptibleContext{ctx: ctx, cancel: cancel}, ctx, cancel
}

// Context returns the context the loop should use for all
// blocking calls. The returned context is the same as the one
// returned by NewInterruptibleContext; the method exists so
// callers can pass the wrapper around without exposing the
// underlying context.
func (i *InterruptibleContext) Context() context.Context {
	return i.ctx
}

// Cancel marks the loop as interrupted. It is safe to call
// multiple times: only the first call triggers the underlying
// context cancellation. Subsequent calls are no-ops so a UI
// that fires "cancel" twice in a row does not panic.
//
// Returns true if this call actually cancelled the context,
// false if it had already been cancelled.
func (i *InterruptibleContext) Cancel() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.canceled {
		return false
	}
	i.canceled = true
	i.cancel()
	return true
}

// IsCancelled reports whether Cancel has been called. The loop
// can use it to decide whether to attribute the abort to a
// human (true) or to a context deadline (false). The method
// does not itself observe the parent context's deadline — it
// only tracks the wrapper's own Cancel.
func (i *InterruptibleContext) IsCancelled() bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.canceled
}

// ErrHumanInterruptCause is the standard helper for converting
// a context cancellation into ErrHumanInterrupted. The loop
// calls it after ctx.Err() to decide which sentinel to return.
//
// If the wrapper's IsCancelled reports true the loop blames
// the human (ErrHumanInterrupted). Otherwise the context
// cancellation is treated as a parent deadline or a different
// upstream cause and the loop returns ctx.Err() unchanged.
func (i *InterruptibleContext) ErrHumanInterruptCause(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if err := ctx.Err(); err == nil {
		return nil
	}
	if i.IsCancelled() {
		return ErrHumanInterrupted
	}
	return ctx.Err()
}
