package agent

import (
	"fmt"
	"time"
)

// BudgetController enforces the per-run tool-call and wall-clock
// limits configured on AgentDefinition. The controller is the
// single source of truth for "is the agent allowed to do another
// tool call?"; the loop queries it before every step and
// short-circuits when the answer is no.
//
// The controller is intentionally not goroutine-safe. The agent
// loop runs single-threaded by design (NON-34 acceptance bar:
// "sequenzielle Ausführung, kein Parallelismus"), and adding a
// mutex would only hide bugs.
type BudgetController struct {
	// ToolCallBudget is the maximum number of tool calls the
	// agent may issue before ErrBudgetExhausted fires. It is
	// sourced from AgentDefinition.MaxToolCalls and is always
	// positive — a non-positive budget is rejected at
	// construction so misconfigured definitions fail fast.
	ToolCallBudget int

	// DurationBudget is the maximum wall-clock time the agent
	// may spend before ErrMaxDurationReached fires. A zero or
	// negative duration is rejected at construction.
	DurationBudget time.Duration

	// UsedToolCalls is the number of tool calls the agent has
	// already issued. Starts at zero, incremented by
	// RecordToolCall.
	UsedToolCalls int

	// StartedAt is the wall-clock anchor for the duration
	// budget. The controller uses it to compute TimeRemaining
	// and Exceeded on every check. Zero means "not yet
	// started"; the loop calls Start once before the first
	// step.
	StartedAt time.Time
}

// NewBudgetController builds a controller from the agent
// definition. It returns an error when the budget values are
// nonsensical (zero, negative) because the agent loop cannot run
// without a positive budget. The error wraps ErrInvalidTransition
// — no, it doesn't, because the budget lives outside the state
// machine — instead it returns a plain error with a clear
// message so callers can log it directly.
func NewBudgetController(maxToolCalls int, maxDuration time.Duration) (*BudgetController, error) {
	if maxToolCalls <= 0 {
		return nil, fmt.Errorf("agent: budget requires max_tool_calls > 0, got %d", maxToolCalls)
	}
	if maxDuration <= 0 {
		return nil, fmt.Errorf("agent: budget requires max_duration_minutes > 0, got %s", maxDuration)
	}
	return &BudgetController{
		ToolCallBudget: maxToolCalls,
		DurationBudget: maxDuration,
		UsedToolCalls:  0,
		StartedAt:      time.Time{},
	}, nil
}

// Start records the wall-clock anchor for the duration budget.
// The loop calls Start exactly once before the first step. It is
// safe to call on a fresh controller; calling it twice is
// detected and ignored to keep the audit trail honest.
func (b *BudgetController) Start() {
	if b.StartedAt.IsZero() {
		b.StartedAt = time.Now()
	}
}

// CanCallTool reports whether the agent may issue another tool
// call. The check is conservative: it considers both the
// per-run tool-call budget and the per-run duration budget, so
// the answer is false as soon as either limit is reached.
func (b *BudgetController) CanCallTool() bool {
	if b.UsedToolCalls >= b.ToolCallBudget {
		return false
	}
	if b.Exceeded() {
		return false
	}
	return true
}

// RecordToolCall increments the tool-call counter. The loop
// calls it exactly once per tool call, after the tool returns
// successfully — failures count too, because the budget measures
// "attempts the agent made" rather than "successful results".
//
// Returns ErrBudgetExhausted if the counter would overshoot the
// budget; callers should check CanCallTool first and treat the
// error as a defensive backstop.
func (b *BudgetController) RecordToolCall() error {
	if b.UsedToolCalls >= b.ToolCallBudget {
		return ErrBudgetExhausted
	}
	b.UsedToolCalls++
	return nil
}

// TimeRemaining returns the wall-clock budget left at the
// moment of the call. A negative value means the duration
// budget is already exhausted. Returns the full budget when the
// controller has not been started yet.
func (b *BudgetController) TimeRemaining() time.Duration {
	if b.StartedAt.IsZero() {
		return b.DurationBudget
	}
	elapsed := time.Since(b.StartedAt)
	remaining := b.DurationBudget - elapsed
	return remaining
}

// Exceeded reports whether the wall-clock budget is already
// exhausted. The loop checks it before every tool call so a
// slow tool cannot sneak past the deadline.
func (b *BudgetController) Exceeded() bool {
	if b.StartedAt.IsZero() {
		return false
	}
	return time.Since(b.StartedAt) > b.DurationBudget
}

// RemainingToolCalls returns the number of tool calls left in
// the budget. Convenience for system comments and tests.
func (b *BudgetController) RemainingToolCalls() int {
	r := b.ToolCallBudget - b.UsedToolCalls
	if r < 0 {
		return 0
	}
	return r
}
