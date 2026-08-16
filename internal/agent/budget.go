package agent

import (
	"fmt"
	"time"
)

// Budget limits a single agent run. Zero values mean "unlimited" for that
// dimension; callers may use Validate to enforce a minimum policy.
type Budget struct {
	MaxToolCalls       int `yaml:"max_tool_calls"       json:"max_tool_calls"`
	MaxDurationMinutes int `yaml:"max_duration_minutes" json:"max_duration_minutes"`
}

// Validate ensures the budget is internally consistent. Negative limits are
// always rejected; a fully-zero budget is allowed (no enforcement) so that
// developer "smoke test" agents can opt out.
func (b Budget) Validate() error {
	if b.MaxToolCalls < 0 {
		return fmt.Errorf("budget: max_tool_calls must be >= 0")
	}
	if b.MaxDurationMinutes < 0 {
		return fmt.Errorf("budget: max_duration_minutes must be >= 0")
	}
	return nil
}

// EnforceBudget reports an error if either limit is exceeded. `calls` is the
// number of tool invocations so far; `elapsed` is the wall-clock duration of
// the run. The first exceeded limit wins; we don't double-report.
func (b Budget) EnforceBudget(calls int, elapsed time.Duration) error {
	if b.MaxToolCalls > 0 && calls > b.MaxToolCalls {
		return fmt.Errorf("%w: tool calls %d > limit %d", ErrBudgetExceeded, calls, b.MaxToolCalls)
	}
	if b.MaxDurationMinutes > 0 {
		limit := time.Duration(b.MaxDurationMinutes) * time.Minute
		if elapsed > limit {
			return fmt.Errorf("%w: elapsed %s > limit %s", ErrBudgetDurationExceeded, elapsed.Truncate(time.Second), limit)
		}
	}
	return nil
}
