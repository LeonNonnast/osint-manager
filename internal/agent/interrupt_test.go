package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestNewInterruptibleContext_Basics verifies the wrapper
// returns a non-nil context and a non-nil Cancel function
// that can be invoked without panicking.
func TestNewInterruptibleContext_Basics(t *testing.T) {
	t.Parallel()

	ic, ctx, cancel := NewInterruptibleContext(context.Background())
	if ic == nil {
		t.Fatal("nil InterruptibleContext")
	}
	if ctx == nil {
		t.Fatal("nil context")
	}
	if cancel == nil {
		t.Fatal("nil cancel function")
	}
	defer cancel()
	if ctx.Err() != nil {
		t.Errorf("fresh context already has error: %v", ctx.Err())
	}
}

// TestInterruptibleContext_Cancel_Idempotent verifies that
// multiple Cancel calls do not panic and only the first one
// reports "cancelled" via the boolean return.
func TestInterruptibleContext_Cancel_Idempotent(t *testing.T) {
	t.Parallel()

	ic, ctx, cancel := NewInterruptibleContext(context.Background())
	defer cancel()

	if !ic.Cancel() {
		t.Errorf("first Cancel returned false, want true")
	}
	if ic.Cancel() {
		t.Errorf("second Cancel returned true, want false")
	}
	if ic.Cancel() {
		t.Errorf("third Cancel returned true, want false")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Errorf("ctx.Err() = %v, want context.Canceled", ctx.Err())
	}
	if !ic.IsCancelled() {
		t.Errorf("IsCancelled false after Cancel")
	}
}

// TestInterruptibleContext_ErrHumanInterruptCause verifies
// that the wrapper distinguishes a human cancel from a
// parent deadline. The loop uses this distinction to choose
// between ErrHumanInterrupted and the raw ctx.Err().
func TestInterruptibleContext_ErrHumanInterruptCause(t *testing.T) {
	t.Parallel()

	t.Run("human cancel", func(t *testing.T) {
		t.Parallel()
		ic, ctx, cancel := NewInterruptibleContext(context.Background())
		defer cancel()
		ic.Cancel()
		err := ic.ErrHumanInterruptCause(ctx)
		if !errors.Is(err, ErrHumanInterrupted) {
			t.Errorf("err = %v, want ErrHumanInterrupted", err)
		}
	})
	t.Run("parent deadline", func(t *testing.T) {
		t.Parallel()
		_, _, cancel := NewInterruptibleContext(context.Background())
		defer cancel()
		// The wrapper's Cancel has not been called. We
		// simulate a parent deadline by replacing the
		// context with one that has already expired.
		deadlineCtx, dcancel := context.WithDeadline(context.Background(), deadlineInPast(t))
		defer dcancel()
		// Bind the wrapper to the expired parent.
		ic2, ctx2, cancel2 := NewInterruptibleContext(deadlineCtx)
		defer cancel2()
		err := ic2.ErrHumanInterruptCause(ctx2)
		if errors.Is(err, ErrHumanInterrupted) {
			t.Errorf("err = %v, want parent deadline error, not ErrHumanInterrupted", err)
		}
	})
	t.Run("no cancellation", func(t *testing.T) {
		t.Parallel()
		ic, ctx, cancel := NewInterruptibleContext(context.Background())
		defer cancel()
		if err := ic.ErrHumanInterruptCause(ctx); err != nil {
			t.Errorf("err = %v, want nil", err)
		}
	})
}

// deadlineInPast returns a time.Time one minute in the past.
// Used to construct a context that is already past its
// deadline.
func deadlineInPast(t *testing.T) (past time.Time) {
	t.Helper()
	return time.Now().Add(-time.Minute)
}
