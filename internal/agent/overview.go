package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// OverviewChatMode is a read-only mode of the agent loop. It
// reads the case, its issues, its findings, and a slice of
// recent comments; produces a deterministic summary; and writes
// the summary back to the case's first issue as an agent
// comment. It does not call any tool and it does not consume
// the budget — that is the whole point of the mode, and the
// acceptance bar for NON-34 makes the read-only guarantee
// explicit.
//
// The mode is intentionally small. It does not replace the
// full loop; it is a one-shot summary suitable for "what is
// happening on this case?" prompts.
type OverviewChatMode struct {
	Store AgentStore
}

// NewOverviewChatMode returns an OverviewChatMode wired with
// the given store. The store is required; an unset store is
// treated as a programming error at Run time.
func NewOverviewChatMode(s AgentStore) *OverviewChatMode {
	return &OverviewChatMode{Store: s}
}

// Run reads the case, its issues, and its findings, and writes
// a single agent-kind comment summarising the state. It is
// safe to call from any goroutine (the agent loop is
// single-threaded by design; the overview mode is a
// single-statement reader/writer).
//
// The summary format is fixed:
//
//	Case <id> "<title>": <N> issues (<statuses>),
//	<M> findings, last comment "<head>".
//
// The format is deliberately boring: a deterministic, easy-to-
// test shape that future prompt-engineering work can replace
// without breaking the audit trail.
func (o *OverviewChatMode) Run(ctx context.Context, def *models.AgentDefinition, caseID string) error {
	if o.Store == nil {
		return fmt.Errorf("agent: overview has no store")
	}
	if caseID == "" {
		return fmt.Errorf("agent: empty case id")
	}

	cs, err := o.Store.GetCase(ctx, caseID)
	if err != nil {
		return fmt.Errorf("agent: load case: %w", err)
	}
	issues, err := o.Store.ListIssuesByCase(ctx, caseID, 0, 0)
	if err != nil {
		return fmt.Errorf("agent: list issues: %w", err)
	}
	findings, err := o.Store.ListFindingsByCase(ctx, caseID, 0, 0)
	if err != nil {
		return fmt.Errorf("agent: list findings: %w", err)
	}

	// Pick the first issue as the comment target. The case
	// table has no comments column; we follow the loop's
	// convention and anchor the summary on the first issue.
	// If the case has no issues yet we silently skip the
	// comment — better than failing the read-only mode.
	if len(issues) == 0 {
		return nil
	}

	summary := buildSummary(cs, issues, findings)

	authorID := def.ActorID
	if authorID == "" {
		authorID = def.ID
	}

	return o.Store.CreateComment(ctx, &models.Comment{
		ID:       uuid.NewString(),
		IssueID:  issues[0].ID,
		AuthorID: authorID,
		Kind:     models.CommentKindAgent,
		Body:     summary,
	})
}

// buildSummary formats the case overview. Pulled out of Run
// so tests can pin the format without spinning up a database.
func buildSummary(cs *models.Case, issues []models.Issue, findings []models.Finding) string {
	// Count issues per status so the summary reports the
	// distribution rather than a flat list.
	statusCounts := make(map[models.IssueStatus]int)
	for _, i := range issues {
		statusCounts[i.Status]++
	}
	statusKeys := make([]string, 0, len(statusCounts))
	for k := range statusCounts {
		statusKeys = append(statusKeys, fmt.Sprintf("%s=%d", k, statusCounts[k]))
	}
	sort.Strings(statusKeys) // deterministic order

	var head string
	if len(findings) > 0 {
		head = findings[0].Content
		if len(head) > 80 {
			head = head[:80] + "…"
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Case %s %q (%s): %d issues [%s], %d findings",
		cs.ID, cs.Title, cs.Status, len(issues), strings.Join(statusKeys, ", "), len(findings))
	if head != "" {
		fmt.Fprintf(&b, ", last finding %q", head)
	}
	b.WriteString(".")
	return b.String()
}
