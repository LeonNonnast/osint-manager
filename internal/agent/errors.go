package agent

import "errors"

// Exported typed errors for identity-based assertion with errors.Is.
var (
	ErrAgentExists            = errors.New("agent already registered")
	ErrAgentNotFound          = errors.New("agent not found")
	ErrBudgetExceeded         = errors.New("budget: tool calls exceeded")
	ErrBudgetDurationExceeded = errors.New("budget: duration exceeded")
	ErrUnknownField           = errors.New("agent yaml: unknown field")
)
