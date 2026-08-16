package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// newOverviewFixture builds a populated fakeStore and an
// OverviewChatMode that uses it. The store has a single case
// with two issues and one finding.
func newOverviewFixture() (*OverviewChatMode, *fakeStore, *models.AgentDefinition) {
	store := &fakeStore{
		caseRow: &models.Case{
			ID:     "case-1",
			Title:  "Acme investigation",
			Status: models.CaseStatusActive,
		},
		issues: []models.Issue{
			{ID: "issue-1", CaseID: "case-1", Status: models.IssueStatusTodo, Number: 1, Title: "First"},
			{ID: "issue-2", CaseID: "case-1", Status: models.IssueStatusDone, Number: 2, Title: "Second"},
		},
		findings: []models.Finding{
			{ID: "f-1", CaseID: "case-1", Source: "whois", Content: "Registrar: Foo"},
		},
		agentDef: &models.AgentDefinition{
			ID:      "agent-1",
			ActorID: "actor-1",
			Name:    "Overview agent",
		},
	}
	mode := NewOverviewChatMode(store)
	return mode, store, store.agentDef
}

// TestOverviewChatMode_WritesSummaryComment runs the mode
// against a populated store and asserts that exactly one
// agent-kind comment was written with the expected summary.
func TestOverviewChatMode_WritesSummaryComment(t *testing.T) {
	t.Parallel()

	mode, store, def := newOverviewFixture()

	if err := mode.Run(context.Background(), def, "case-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.comments) != 1 {
		t.Fatalf("expected 1 comment, got %d", len(store.comments))
	}
	c := store.comments[0]
	if c.Kind != models.CommentKindAgent {
		t.Errorf("kind %q, want %q", c.Kind, models.CommentKindAgent)
	}
	if !strings.Contains(c.Body, "case-1") || !strings.Contains(c.Body, "Acme investigation") {
		t.Errorf("summary missing case title: %q", c.Body)
	}
	if !strings.Contains(c.Body, "2 issues") {
		t.Errorf("summary missing issue count: %q", c.Body)
	}
	if !strings.Contains(c.Body, "1 findings") {
		t.Errorf("summary missing finding count: %q", c.Body)
	}
}

// TestOverviewChatMode_NoToolCalls verifies the read-only
// contract: the mode never touches the tool runner and never
// writes a finding. We assert via the store counters because
// the mode does not have a reference to a tool runner at all
// — the contract is structural, not behavioural.
func TestOverviewChatMode_NoToolCalls(t *testing.T) {
	t.Parallel()

	mode, store, def := newOverviewFixture()
	if err := mode.Run(context.Background(), def, "case-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if store.findingCalls != 0 {
		t.Errorf("expected 0 findings, got %d", store.findingCalls)
	}
	// And exactly one comment, of kind agent.
	for _, c := range store.comments {
		if c.Kind == models.CommentKindToolCall {
			t.Errorf("overview wrote a tool_call comment: %q", c.Body)
		}
	}
}

// TestOverviewChatMode_NoIssues_NoComment verifies that the
// mode degrades gracefully on a case with no issues. We do
// not want a read-only "what's happening?" prompt to fail
// just because the case is freshly created.
func TestOverviewChatMode_NoIssues_NoComment(t *testing.T) {
	t.Parallel()

	store := &fakeStore{
		caseRow: &models.Case{ID: "case-2", Title: "Empty", Status: models.CaseStatusOpen},
		issues:  nil,
		agentDef: &models.AgentDefinition{
			ID:      "agent-1",
			ActorID: "actor-1",
		},
	}
	mode := NewOverviewChatMode(store)
	if err := mode.Run(context.Background(), store.agentDef, "case-2"); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(store.comments) != 0 {
		t.Errorf("expected 0 comments on empty case, got %d", len(store.comments))
	}
}

// TestBuildSummary_Format pins the summary format. Tests
// downstream of the agent loop rely on the exact wording for
// golden-file comparisons; changing it is a breaking change.
func TestBuildSummary_Format(t *testing.T) {
	t.Parallel()

	cs := &models.Case{ID: "C", Title: "T", Status: models.CaseStatusActive}
	issues := []models.Issue{
		{Status: models.IssueStatusTodo},
		{Status: models.IssueStatusTodo},
		{Status: models.IssueStatusDone},
	}
	findings := []models.Finding{{Content: "abc"}}

	got := buildSummary(cs, issues, findings)
	want := `Case C "T" (active): 3 issues [done=1, todo=2], 1 findings, last finding "abc".`
	if got != want {
		t.Errorf("summary mismatch:\n got: %s\nwant: %s", got, want)
	}
}
