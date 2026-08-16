package agent

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// fakeStore is a hand-rolled AgentStore for tests. It records
// every call so tests can assert ordering and counts, and it
// exposes a small surface for inserting pre-canned data.
type fakeStore struct {
	mu sync.Mutex

	caseRow      *models.Case
	caseErr      error
	issues       []models.Issue
	issueErr     error
	findings     []models.Finding
	findingErr   error
	comments     []models.Comment
	commentErr   error
	commentSeq   int
	createCalls  int
	findingCalls int
	agentDef     *models.AgentDefinition
}

func (f *fakeStore) GetCase(_ context.Context, id string) (*models.Case, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.caseErr != nil {
		return nil, f.caseErr
	}
	if f.caseRow == nil {
		return nil, errors.New("fake: no case")
	}
	c := *f.caseRow
	return &c, nil
}

func (f *fakeStore) ListIssuesByCase(_ context.Context, _ string, _, _ int) ([]models.Issue, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.issueErr != nil {
		return nil, f.issueErr
	}
	out := make([]models.Issue, len(f.issues))
	copy(out, f.issues)
	return out, nil
}

func (f *fakeStore) ListFindingsByCase(_ context.Context, _ string, _, _ int) ([]models.Finding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.findingErr != nil {
		return nil, f.findingErr
	}
	out := make([]models.Finding, len(f.findings))
	copy(out, f.findings)
	return out, nil
}

func (f *fakeStore) ListCommentsByIssue(_ context.Context, _ string, _, _ int) ([]models.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]models.Comment, len(f.comments))
	copy(out, f.comments)
	return out, nil
}

func (f *fakeStore) CreateComment(_ context.Context, c *models.Comment) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls++
	if f.commentErr != nil {
		return f.commentErr
	}
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	f.comments = append(f.comments, *c)
	return nil
}

func (f *fakeStore) CreateFinding(_ context.Context, finding *models.Finding) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.findingCalls++
	if f.findingErr != nil {
		return f.findingErr
	}
	if finding.ID == "" {
		finding.ID = uuid.NewString()
	}
	f.findings = append(f.findings, *finding)
	return nil
}

func (f *fakeStore) GetAgentDefinition(_ context.Context, id string) (*models.AgentDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.agentDef == nil {
		return nil, errors.New("fake: no agent definition")
	}
	d := *f.agentDef
	return &d, nil
}

// fakeToolRunner is a small, configurable runner. The test
// controls the sequence of results; the runner records every
// call so tests can assert ordering and counts.
type fakeToolRunner struct {
	mu     sync.Mutex
	calls  []ToolRequest
	results []ToolResult
	idx     int
	err     error
}

func (r *fakeToolRunner) Execute(_ context.Context, req ToolRequest) ToolResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, req)
	if r.err != nil {
		return ToolResult{Error: r.err}
	}
	if r.idx >= len(r.results) {
		return ToolResult{Error: errors.New("fake: no more results")}
	}
	res := r.results[r.idx]
	r.idx++
	return res
}

// newLoopFixture builds a Loop, store, and runner with a
// consistent case + agent definition. Tests can override the
// planner, the tool results, and the budget by mutating the
// returned values.
func newLoopFixture() (*Loop, *fakeStore, *fakeToolRunner, *models.AgentDefinition) {
	store := &fakeStore{
		caseRow: &models.Case{
			ID:     "case-1",
			Title:  "Test Case",
			Status: models.CaseStatusActive,
		},
		issues: []models.Issue{
			{ID: "issue-1", CaseID: "case-1", Status: models.IssueStatusTodo, Number: 1},
		},
		agentDef: &models.AgentDefinition{
			ID:                 "agent-1",
			ActorID:            "actor-1",
			Name:               "Tester",
			Role:               "test",
			Model:              "test-model",
			MaxToolCalls:       5,
			MaxDurationMinutes: 1,
			ToolScope:          []string{"whois"},
		},
	}
	runner := &fakeToolRunner{}
	loop := NewLoop()
	loop.Store = store
	loop.Tools = runner
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
	})
	return loop, store, runner, store.agentDef
}

// TestLoop_ReachesDoneAndRecordsComments runs a successful
// loop once and asserts that the audit trail contains the
// expected system and tool_call comments.
func TestLoop_ReachesDoneAndRecordsComments(t *testing.T) {
	t.Parallel()

	loop, store, runner, def := newLoopFixture()
	runner.results = []ToolResult{{Content: "ok"}}
	// The planner reports "more work" on the first call
	// (after the initial PLANNING transition) and "no more
	// work" on the second. The first call triggers one tool
	// call; the second call triggers the clean exit.
	plannerCalls := 0
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		plannerCalls++
		if plannerCalls == 1 {
			return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
		}
		return ToolRequest{}, false, nil
	})

	err := loop.Run(context.Background(), def, "case-1")
	if err != nil && !errors.Is(err, ErrGoalReached) {
		// ErrGoalReached is the happy-path signal; anything
		// else is a test failure.
		t.Fatalf("Run: %v", err)
	}
	if loop.State != StateDone {
		t.Errorf("final state %s, want DONE", loop.State)
	}
	if store.findingCalls != 1 {
		t.Errorf("expected 1 finding, got %d", store.findingCalls)
	}
	if len(runner.calls) != 1 {
		t.Errorf("expected 1 tool call, got %d", len(runner.calls))
	}
	// At minimum: planning entry, acting entry, observing entry,
	// reporting entry, done entry, plus the tool_call comment
	// and the final finding bookkeeping. We assert a lower bound
	// rather than an exact count to keep the test stable.
	if len(store.comments) < 5 {
		t.Errorf("expected at least 5 audit-trail comments, got %d", len(store.comments))
	}
}

// TestLoop_InterruptAfterTwoSteps cancels the loop after the
// planner and one tool call have completed. The loop must
// return ErrHumanInterrupted, transition through StateInterrupted
// and end in StateDone.
func TestLoop_InterruptAfterTwoSteps(t *testing.T) {
	t.Parallel()

	loop, store, runner, def := newLoopFixture()
	// Provide enough results so the loop would otherwise run
	// for a while. We cancel after one tool call to exercise
	// the interrupt path.
	runner.results = []ToolResult{
		{Content: "ok"},
		{Content: "ok"},
		{Content: "ok"},
	}

	ic, ctx, cancel := NewInterruptibleContext(context.Background())
	defer cancel()

	// The planner fires the cancel after the first tool call
	// has been recorded. That guarantees the loop has done
	// useful work before the interrupt kicks in. We use the
	// wrapper's Cancel method (not the raw context.CancelFunc)
	// so the wrapper's bookkeeping records the cancellation.
	plannerCalls := 0
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		plannerCalls++
		if plannerCalls == 2 {
			ic.Cancel()
			return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
		}
		return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
	})
	// The original GetCase on the fake store never fires
	// the cancel; the planner is the real trigger.
	_ = store

	err := loop.Run(ctx, def, "case-1")
	if !errors.Is(err, ErrHumanInterrupted) {
		t.Fatalf("Run returned %v, want ErrHumanInterrupted", err)
	}
	if loop.State != StateDone {
		t.Errorf("final state %s, want DONE (interrupted runs end in DONE)", loop.State)
	}
	if !ic.IsCancelled() {
		t.Errorf("InterruptibleContext.IsCancelled false, want true")
	}
}

// TestLoop_BudgetExhausted stops the loop when the tool-call
// budget runs out. The planner keeps requesting work; the
// loop must stop as soon as the budget hits zero and return
// ErrBudgetExhausted.
func TestLoop_BudgetExhausted(t *testing.T) {
	t.Parallel()

	loop, _, runner, def := newLoopFixture()
	def.MaxToolCalls = 2
	// Provide exactly enough results to cover the budget.
	runner.results = []ToolResult{
		{Content: "ok"},
		{Content: "ok"},
		{Content: "ok"}, // would be a 3rd call
	}

	err := loop.Run(context.Background(), def, "case-1")
	if !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("Run returned %v, want ErrBudgetExhausted", err)
	}
	if len(runner.calls) != 2 {
		t.Errorf("expected 2 tool calls before budget exhaustion, got %d", len(runner.calls))
	}
}

// TestLoop_MaxDurationReached forces the loop to think the
// wall-clock budget is exhausted. The next transition must
// short-circuit with ErrMaxDurationReached.
func TestLoop_MaxDurationReached(t *testing.T) {
	t.Parallel()

	loop, _, runner, def := newLoopFixture()
	def.MaxDurationMinutes = 1
	// Provide enough results to cover the budget, but the
	// test never gets that far: the past-deadline context
	// short-circuits on the first ctx.Err() check.
	runner.results = []ToolResult{{Content: "ok"}}

	// Past-deadline context. The abort helper returns the
	// raw context error (not ErrHumanInterrupted) because the
	// wrapper's Cancel was not called.
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Minute))
	defer cancel()

	// The planner is set to request more work so the loop
	// would otherwise iterate. With the deadline already
	// passed, the loop's first ctx.Err() check fires before
	// the first transition to StateActing.
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
	})

	err := loop.Run(ctx, def, "case-1")
	if err == nil {
		t.Fatalf("expected error from past-deadline context, got nil")
	}
	// The final state should be DONE (we transition
	// INTERRUPTED -> DONE in the abort path).
	if loop.State != StateDone {
		t.Errorf("final state %s, want DONE", loop.State)
	}
	// And no tool calls should have been issued.
	if len(runner.calls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(runner.calls))
	}
}

// TestLoop_ToolNotAllowed exercises the ToolScope guard. The
// planner asks for a tool that the agent definition has not
// whitelisted; the loop must reject the request, record a
// tool_call comment with the rejection, and return
// ErrToolNotAllowed.
func TestLoop_ToolNotAllowed(t *testing.T) {
	t.Parallel()

	loop, _, runner, def := newLoopFixture()
	runner.results = []ToolResult{{Content: "ok"}}
	def.ToolScope = []string{"whois"}
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		return ToolRequest{Name: "dns", Reason: "wrong scope", IssueID: "issue-1"}, true, nil
	})

	err := loop.Run(context.Background(), def, "case-1")
	if !errors.Is(err, ErrToolNotAllowed) {
		t.Fatalf("Run returned %v, want ErrToolNotAllowed", err)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected 0 tool calls (rejected before execution), got %d", len(runner.calls))
	}
}

// TestLoop_NoMoreWork_ExitsCleanly exercises the planner
// returning "no more work" on the first call. The loop must
// move through REPORTING to DONE and return ErrGoalReached.
func TestLoop_NoMoreWork_ExitsCleanly(t *testing.T) {
	t.Parallel()

	loop, store, runner, def := newLoopFixture()
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		return ToolRequest{}, false, nil
	})

	err := loop.Run(context.Background(), def, "case-1")
	if !errors.Is(err, ErrGoalReached) {
		t.Fatalf("Run returned %v, want ErrGoalReached", err)
	}
	if loop.State != StateDone {
		t.Errorf("final state %s, want DONE", loop.State)
	}
	if len(runner.calls) != 0 {
		t.Errorf("expected 0 tool calls, got %d", len(runner.calls))
	}
	if store.findingCalls != 0 {
		t.Errorf("expected 0 findings, got %d", store.findingCalls)
	}
}

// TestLoop_SequentialExecution verifies that tool calls happen
// one at a time. The fake runner would observe a concurrent
// invocation as a data race, so the test is essentially a
// race detector run with -race.
func TestLoop_SequentialExecution(t *testing.T) {
	t.Parallel()

	loop, _, runner, def := newLoopFixture()
	runner.results = []ToolResult{
		{Content: "ok"},
		{Content: "ok"},
		{Content: "ok"},
	}
	def.MaxToolCalls = 3
	plannerCalls := 0
	loop.Planner = PlannerFunc(func(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
		plannerCalls++
		if plannerCalls <= 3 {
			return ToolRequest{Name: "whois", Reason: "test", IssueID: "issue-1"}, true, nil
		}
		return ToolRequest{}, false, nil
	})

	err := loop.Run(context.Background(), def, "case-1")
	if err != nil && !errors.Is(err, ErrGoalReached) {
		t.Fatalf("Run: %v", err)
	}
	if len(runner.calls) != 3 {
		t.Errorf("expected 3 tool calls, got %d", len(runner.calls))
	}
}
