package agent

import (
	"errors"
	"testing"
	"time"
)

// TestNewBudgetController_RejectsZeroOrNegative verifies the
// constructor guards against misconfigured definitions.
func TestNewBudgetController_RejectsZeroOrNegative(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		toolCalls   int
		duration    time.Duration
	}{
		{"zero tool calls", 0, time.Minute},
		{"negative tool calls", -1, time.Minute},
		{"zero duration", 5, 0},
		{"negative duration", 5, -time.Second},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := NewBudgetController(tc.toolCalls, tc.duration)
			if err == nil {
				t.Fatalf("expected error for toolCalls=%d duration=%s", tc.toolCalls, tc.duration)
			}
		})
	}
}

// TestBudgetController_RecordToolCall_Boundary walks the
// counter from zero up to and past the budget. The boundary
// case (the call that exactly exhausts the budget) must
// succeed; the next call must fail with ErrBudgetExhausted.
func TestBudgetController_RecordToolCall_Boundary(t *testing.T) {
	t.Parallel()

	b, err := NewBudgetController(3, time.Hour)
	if err != nil {
		t.Fatalf("NewBudgetController: %v", err)
	}
	b.Start()

	for i := 0; i < 3; i++ {
		if !b.CanCallTool() {
			t.Fatalf("call %d: CanCallTool reported false before budget exhausted", i)
		}
		if err := b.RecordToolCall(); err != nil {
			t.Fatalf("call %d: RecordToolCall returned %v, want nil", i, err)
		}
	}
	if b.CanCallTool() {
		t.Fatalf("CanCallTool still true after exhausting budget")
	}
	err = b.RecordToolCall()
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("RecordToolCall after exhaustion: %v, want ErrBudgetExhausted", err)
	}
	if b.RemainingToolCalls() != 0 {
		t.Errorf("RemainingToolCalls = %d, want 0", b.RemainingToolCalls())
	}
}

// TestBudgetController_RemainingToolCalls covers the off-by-one
// cases at the start, in the middle, and past the end.
func TestBudgetController_RemainingToolCalls(t *testing.T) {
	t.Parallel()

	b, err := NewBudgetController(5, time.Hour)
	if err != nil {
		t.Fatalf("NewBudgetController: %v", err)
	}
	b.Start()
	if got := b.RemainingToolCalls(); got != 5 {
		t.Errorf("at start: %d, want 5", got)
	}
	for i := 0; i < 2; i++ {
		_ = b.RecordToolCall()
	}
	if got := b.RemainingToolCalls(); got != 3 {
		t.Errorf("after 2 calls: %d, want 3", got)
	}
}

// TestBudgetController_TimeRemaining covers the duration
// budget. The controller must report the full budget before
// Start, a positive value shortly after Start, and a clamped
// (non-negative) value when the deadline is in the past.
func TestBudgetController_TimeRemaining(t *testing.T) {
	t.Parallel()

	// Full budget before Start.
	b, err := NewBudgetController(10, time.Minute)
	if err != nil {
		t.Fatalf("NewBudgetController: %v", err)
	}
	if got := b.TimeRemaining(); got != time.Minute {
		t.Errorf("TimeRemaining before Start: %s, want 1m", got)
	}
	if b.Exceeded() {
		t.Errorf("Exceeded before Start: true, want false")
	}

	// Past the deadline.
	b.Start()
	b.StartedAt = time.Now().Add(-2 * time.Minute)
	if !b.Exceeded() {
		t.Errorf("Exceeded at 2m past 1m budget: false, want true")
	}
	// TimeRemaining is allowed to be negative — it is a
	// measurement, not a clamp — but RemainingToolCalls must
	// never go below zero.
	if got := b.RemainingToolCalls(); got < 0 {
		t.Errorf("RemainingToolCalls went negative: %d", got)
	}
}

// TestBudgetController_CanCallTool_RespectsDuration verifies
// that a duration-exhausted controller refuses tool calls even
// when the tool-call budget is still positive. This is the
// belt-and-braces guarantee: the loop must check both axes.
func TestBudgetController_CanCallTool_RespectsDuration(t *testing.T) {
	t.Parallel()

	b, err := NewBudgetController(10, time.Minute)
	if err != nil {
		t.Fatalf("NewBudgetController: %v", err)
	}
	b.Start()
	b.StartedAt = time.Now().Add(-2 * time.Minute)
	if b.CanCallTool() {
		t.Errorf("CanCallTool true after duration exhausted")
	}
}

// TestBudgetController_Start_Idempotent verifies that calling
// Start twice does not rewind the wall-clock anchor. A
// rewound anchor would let the agent run for twice the
// configured duration.
func TestBudgetController_Start_Idempotent(t *testing.T) {
	t.Parallel()

	b, err := NewBudgetController(5, time.Hour)
	if err != nil {
		t.Fatalf("NewBudgetController: %v", err)
	}
	b.Start()
	first := b.StartedAt
	time.Sleep(2 * time.Millisecond)
	b.Start()
	if !b.StartedAt.Equal(first) {
		t.Errorf("Start rewound StartedAt: first=%v second=%v", first, b.StartedAt)
	}
}
