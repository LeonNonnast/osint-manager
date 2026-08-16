package agent

import "context"

// ToolRequest is what the planner hands to the tool runner in
// StateActing. It carries the tool identifier, the structured
// arguments the tool expects, and a free-form reason the agent
// uses in the audit trail.
type ToolRequest struct {
	Name    string            // tool identifier (e.g. "whois", "dns")
	Args    map[string]string // flat string-to-string arguments
	Reason  string            // human-readable "why we are calling this"
	IssueID string            // issue that triggered the call (audit)
}

// ToolResult is what the runner hands back. The loop reads
// Content for the observer and Error for the audit trail.
type ToolResult struct {
	Content string
	Error   error
}

// ToolRunner executes one tool call at a time. The agent loop
// holds one ToolRunner for the duration of a run; the runner
// is responsible for serialising its own work and rejecting
// tools outside the agent's ToolScope.
//
// The interface is intentionally narrow: a single Execute
// method that takes a context (so the loop can interrupt) and
// a request. Returning a sentinel error such as ErrToolNotAllowed
// signals the loop that the request was rejected before the
// tool was invoked; the loop records it and aborts the run.
type ToolRunner interface {
	Execute(ctx context.Context, req ToolRequest) ToolResult
}
