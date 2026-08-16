// Package agent implements the OSINT Case Manager's agent loop: the
// state machine, the budget controller, the interruptible runner,
// and the read-only case-overview chat mode.
//
// The package is deliberately self-contained. It depends on the
// pkg/models domain types and a small AgentStore interface that the
// concrete SQLite stores satisfy, but it never imports a transport
// or a UI library. Everything that happens in the loop is written
// back to the store as comments and findings so the audit trail
// captures the same information humans see in the UI.
package agent

import "errors"

// ErrBudgetExhausted is returned by Loop.Run when the per-run
// tool-call budget has been fully consumed. It is also returned
// from BudgetController methods when a caller ignores CanCallTool
// and tries to spend tool calls that are no longer available.
var ErrBudgetExhausted = errors.New("agent: tool-call budget exhausted")

// ErrMaxDurationReached is returned by Loop.Run when the
// per-run wall-clock budget has elapsed. The loop checks the
// duration before every tool call so a long-running tool cannot
// push the agent past its deadline.
var ErrMaxDurationReached = errors.New("agent: max duration reached")

// ErrHumanInterrupted is returned by Loop.Run when a human
// operator cancels the interruptible context. The loop bails out
// at the next step boundary and reports the cancellation in a
// system comment so the audit trail records the abort.
var ErrHumanInterrupted = errors.New("agent: human interrupt")

// ErrGoalReached is returned by Loop.Run when the agent decides
// the goal is satisfied before the budget runs out. It is the
// happy-path terminal condition and the only error the loop
// returns that is not a failure.
var ErrGoalReached = errors.New("agent: goal reached")

// ErrInvalidTransition is returned by Transition when the
// requested (state, event) pair is not part of the state
// machine. It is a programming error, not a runtime condition,
// and indicates a misconfigured agent definition.
var ErrInvalidTransition = errors.New("agent: invalid state transition")

// ErrToolNotAllowed is returned when a tool is invoked outside
// the agent's ToolScope whitelist. The loop catches it, records
// a system comment, and aborts the run with the original error
// wrapped so operators can see which tool tripped the guard.
var ErrToolNotAllowed = errors.New("agent: tool not in scope")
