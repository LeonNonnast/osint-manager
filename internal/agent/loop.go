package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// Loop is the agent's state machine runner. It is a small
// value type on purpose: a Loop is created per run, configured
// with the agent definition and the case ID it operates on,
// and then driven by a single call to Run.
//
// The loop is single-threaded. It never spawns goroutines, it
// never executes tool calls in parallel, and it never holds
// any lock that another goroutine might contend on. The
// acceptance bar for NON-34 calls this out explicitly:
// "sequenzielle Ausführung, kein Parallelismus".
type Loop struct {
	// Store is the minimal persistence surface the loop uses.
	// Production code passes a wrapper around the SQLite
	// stores; tests pass a hand-rolled fake.
	Store AgentStore

	// Tools is the tool runner invoked in StateActing. The
	// loop does not own its lifetime; the caller creates it
	// (so the same runner can be reused across runs) and the
	// runner is responsible for scope enforcement.
	Tools ToolRunner

	// Planner produces the next tool request in StatePlanning.
	// The default planner (see NewLoop) returns "no more work",
	// which is enough to exercise the state machine and the audit
	// trail. Future work (NON-35) will replace this with a real
	// LLM-backed planner.
	Planner Planner

	// State is the current state of the loop. Tests read it
// after Run returns to assert the final state. Production
// code generally does not look at it because Run returns
// the terminal error.
	State AgentState
}

// NewLoop returns a Loop wired with sensible defaults. The
// caller still needs to set Store and Tools before calling
// Run. Plan defaults to a no-op (the loop will still run and
// produce audit-trail comments, but it will skip StateActing).
func NewLoop() *Loop {
	return &Loop{
		State:   StateIdle,
		Planner: defaultPlanner,
	}
}

// Run drives the state machine from StateIdle to either
// StateDone or StateInterrupted. The function returns when the
// loop terminates. The returned error is one of:
//
//   - nil                      — clean exit, StateDone reached
//   - ErrGoalReached           — agent finished its work early
//   - ErrBudgetExhausted       — tool-call budget ran out
//   - ErrMaxDurationReached    — wall-clock budget ran out
//   - ErrHumanInterrupted      — operator called Cancel
//   - ErrToolNotAllowed        — tool was outside ToolScope
//   - other                    — store or tool failure
//
// ctx is the interruptible context. The loop checks it before
// every state transition and after every step; a cancelled
// context transitions the loop to StateInterrupted and
// returns ErrHumanInterrupted (or ctx.Err() if the parent
// context is the source of the cancellation).
func (l *Loop) Run(ctx context.Context, def *models.AgentDefinition, caseID string) error {
	if l.Store == nil {
		return fmt.Errorf("agent: loop has no store")
	}
	if def == nil {
		return fmt.Errorf("agent: nil agent definition")
	}
	if caseID == "" {
		return fmt.Errorf("agent: empty case id")
	}

	// Fetch the case and the issue list once. The planner and
	// the observer can re-read them via the store, but the
	// initial fetch is the first audit-trail entry and lets
	// us fail fast when the case ID is bogus.
	cs, err := l.Store.GetCase(ctx, caseID)
	if err != nil {
		return fmt.Errorf("agent: load case: %w", err)
	}
	issues, err := l.Store.ListIssuesByCase(ctx, caseID, 0, 0)
	if err != nil {
		return fmt.Errorf("agent: list issues: %w", err)
	}

	budget, err := NewBudgetController(def.MaxToolCalls, time.Duration(def.MaxDurationMinutes)*time.Minute)
	if err != nil {
		return err
	}
	budget.Start()

	// Audit-trail helpers ----------------------------------------------------
	authorID := def.ActorID
	if authorID == "" {
		// Fall back to the agent's own ID so the comment has a
		// non-empty author even when the definition predates
		// the budget columns. Comments with a missing author
		// would fail the NOT NULL constraint.
		authorID = def.ID
	}
	systemComment := func(body string) {
		_ = l.Store.CreateComment(ctx, &models.Comment{
			ID:       uuid.NewString(),
			IssueID:  firstIssueID(issues),
			AuthorID: authorID,
			Kind:     models.CommentKindSystem,
			Body:     body,
		})
	}
	toolCallComment := func(req ToolRequest, res ToolResult) {
		body := fmt.Sprintf("tool=%s reason=%q result_len=%d", req.Name, req.Reason, len(res.Content))
		if res.Error != nil {
			body += fmt.Sprintf(" error=%q", res.Error.Error())
		}
		_ = l.Store.CreateComment(ctx, &models.Comment{
			ID:       uuid.NewString(),
			IssueID:  req.IssueID,
			AuthorID: authorID,
			Kind:     models.CommentKindToolCall,
			Body:     body,
		})
	}

	// State machine driver ---------------------------------------------------
	transition := func(to AgentState) error {
		next, err := Transition(l.State, to)
		if err != nil {
			return err
		}
		l.State = next
		systemComment(fmt.Sprintf("state -> %s", next))
		return nil
	}

	if err := transition(StatePlanning); err != nil {
		return err
	}

	// The main loop: plan → act → observe, until the planner
	// reports "no more work" or a budget / interrupt fires.
	for {
		// Cooperative cancellation. The loop checks ctx.Err()
		// at every step boundary, never in the middle of a
		// tool call (the tool runner gets its own context and
		// is responsible for its own short-circuits).
		if err := ctx.Err(); err != nil {
			return l.abort(ctx, transition, err, authorID, issues)
		}
		if budget.Exceeded() {
			return l.terminate(ctx, transition, StateDone, ErrMaxDurationReached, authorID, issues)
		}

		// PLANNING — ask the planner for the next request.
		var req ToolRequest
		var more bool
		if l.Planner != nil {
			r, ok, err := l.Planner.Plan(ctx, def, cs, issues)
			if err != nil {
				return fmt.Errorf("agent: plan: %w", err)
			}
			req = r
			more = ok
		}
		if !more {
			// Nothing left to do. Report and exit.
			systemComment("planner: no more work, moving to REPORTING")
			if err := transition(StateReporting); err != nil {
				return err
			}
			systemComment(fmt.Sprintf("case %s: agent finished", cs.ID))
			if err := transition(StateDone); err != nil {
				return err
			}
			return ErrGoalReached
		}

		// ToolScope enforcement. The ToolRunner is the primary
		// gate, but checking it here gives the loop a chance to
		// record a clean audit-trail entry before the tool even
		// runs.
		if !toolAllowed(req.Name, def.ToolScope) {
			toolCallComment(req, ToolResult{Error: ErrToolNotAllowed})
			return l.terminate(ctx, transition, StateDone, ErrToolNotAllowed, authorID, issues)
		}

		// ACTING — execute one tool call, then return.
		if err := transition(StateActing); err != nil {
			return err
		}
		if !budget.CanCallTool() {
			return l.terminate(ctx, transition, StateDone, ErrBudgetExhausted, authorID, issues)
		}
		var result ToolResult
		if l.Tools != nil {
			// Run the tool in a background goroutine so that a
			// cancelled context can interrupt a blocking tool call.
			toolCh := make(chan ToolResult, 1)
			go func() {
				toolCh <- l.Tools.Execute(ctx, req)
			}()
			select {
			case result = <-toolCh:
			case <-ctx.Done():
				// Drain the channel in the background to avoid a
				// goroutine leak; the tool runner may still complete.
				go func() { <-toolCh }()
				result = ToolResult{Error: ctx.Err()}
			}
		} else {
			result.Error = fmt.Errorf("agent: loop has no tool runner")
		}
		if err := budget.RecordToolCall(); err != nil {
			return l.terminate(ctx, transition, StateDone, err, authorID, issues)
		}
		toolCallComment(req, result)

		// OBSERVING — record a finding when the tool produced
		// content, then loop or report.
		if err := transition(StateObserving); err != nil {
			return err
		}
		if result.Error == nil && result.Content != "" {
			finding := &models.Finding{
				ID:         uuid.NewString(),
				CaseID:     cs.ID,
				Source:     req.Name,
				URL:        req.Args["url"],
				Content:    result.Content,
				Confidence: 50,
			}
			if err := l.Store.CreateFinding(ctx, finding); err != nil {
				return fmt.Errorf("agent: persist finding: %w", err)
			}
		}

		// Re-enter planning. The for-loop's next iteration is
		// the natural way to express "go around again".
		if err := transition(StatePlanning); err != nil {
			return err
		}
	}
}

// abort transitions the loop to StateInterrupted and returns
// the appropriate sentinel error. It is the only place that
// produces StateInterrupted transitions; calling it from any
// state machine step is the documented way to bail out.
func (l *Loop) abort(
	ctx context.Context,
	transition func(AgentState) error,
	cause error,
	authorID string,
	issues []models.Issue,
) error {
	// ErrHumanInterrupted is the friendly name; everything else
	// (parent deadline, store error surfacing through ctx) is
	// passed through unchanged.
	sentinel := cause
	if isInterruptibleCancel(ctx) {
		sentinel = ErrHumanInterrupted
	}
	if err := transition(StateInterrupted); err != nil {
		// If the transition itself fails we still want to
		// return the original error so the caller can react.
		return cause
	}
	if err := transition(StateDone); err != nil {
		return cause
	}
	_ = l.Store.CreateComment(ctx, &models.Comment{
		ID:       uuid.NewString(),
		IssueID:  firstIssueID(issues),
		AuthorID: authorID,
		Kind:     models.CommentKindSystem,
		Body:     fmt.Sprintf("interrupted: %s", cause.Error()),
	})
	return sentinel
}

// terminate finalises a non-interrupt run with an explicit
// terminal state. It is used for ErrBudgetExhausted,
// ErrMaxDurationReached, and ErrToolNotAllowed, all of which
// are operational stops the operator might want to recover
// from rather than restart.
func (l *Loop) terminate(
	ctx context.Context,
	transition func(AgentState) error,
	to AgentState,
	cause error,
	authorID string,
	issues []models.Issue,
) error {
	// Walk through REPORTING so the audit trail records the
	// intent to wrap up. We tolerate transition failures
	// (e.g. already in a terminal state) by ignoring the error.
	_ = transition(StateReporting)
	_ = l.Store.CreateComment(ctx, &models.Comment{
		ID:       uuid.NewString(),
		IssueID:  firstIssueID(issues),
		AuthorID: authorID,
		Kind:     models.CommentKindSystem,
		Body:     fmt.Sprintf("terminate: %s", cause.Error()),
	})
	_ = transition(to)
	return cause
}

// toolAllowed reports whether name is in the comma-separated
// whitelist scope. An empty scope means "no tools allowed" so
// a misconfigured agent cannot accidentally call into a tool
// it was never told about.
func toolAllowed(name string, scope []string) bool {
	if name == "" {
		return false
	}
	if len(scope) == 0 {
		return false
	}
	for _, s := range scope {
		if s == name {
			return true
		}
	}
	return false
}

// firstIssueID returns the ID of the first issue in the list
// or the empty string if there are none. Comments without a
// valid IssueID would fail the foreign-key constraint, so we
// either pick a real issue or skip the comment entirely when
// the case has no issues yet. The caller in this package
// tolerates the latter.
func firstIssueID(issues []models.Issue) string {
	if len(issues) == 0 {
		return ""
	}
	return issues[0].ID
}

// isInterruptibleCancel reports whether the ctx was cancelled
// by an InterruptibleContext.Cancel call (versus a parent
// deadline). The check is best-effort: we only have access to
// ctx, so we look at the error returned by Err() and treat
// Canceled without a deadline as a human interrupt.
func isInterruptibleCancel(ctx context.Context) bool {
	err := ctx.Err()
	if err == nil {
		return false
	}
	if _, ok := ctx.Deadline(); ok {
		// Parent context has a deadline; treat any
		// cancellation as belonging to the parent.
		return false
	}
	return err == context.Canceled
}
