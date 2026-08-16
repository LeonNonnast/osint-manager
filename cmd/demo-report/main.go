// Command demo-report is the end-to-end smoke test: it loads an agent and a
// skill from the on-disk examples, registers them in a store, builds a demo
// Case, and writes the resulting Markdown report to stdout.
//
//	go run ./cmd/demo-report
package main

import (
	"fmt"
	"os"
	"time"

	"github.com/osint-case-manager/internal/agent"
	"github.com/osint-case-manager/internal/report"
	"github.com/osint-case-manager/internal/skill"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "demo-report:", err)
		os.Exit(1)
	}
}

func run() error {
	// 1) Load agent definition.
	a, err := agent.LoadAgentFile("examples/agents/osint-default.yaml")
	if err != nil {
		return fmt.Errorf("load agent: %w", err)
	}
	fmt.Printf("loaded agent: %s\n", a.Name)

	// 2) Load a skill referenced by the agent.
	if len(a.Skills) == 0 {
		return fmt.Errorf("agent %q declares no skills", a.Name)
	}
	sk, err := skill.LoadFile("examples/skills/" + a.Skills[0] + ".md")
	if err != nil {
		return fmt.Errorf("load skill: %w", err)
	}
	fmt.Printf("loaded skill: %s\n", sk.Identity())

	// 3) Register the agent in the store.
	store := agent.NewStore()
	if err := store.Register(a); err != nil {
		return fmt.Errorf("register: %w", err)
	}

	// 4) Exercise the budget. A real run would feed live counters in here.
	if err := a.Budget.EnforceBudget(1, 30*time.Second); err != nil {
		return fmt.Errorf("budget: %w", err)
	}
	fmt.Println("budget check: ok")

	// 5) Build a demo Case and emit the report.
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	c := report.Case{
		Title:       "OSINT investigation: example target",
		Summary:     "Demo case built by `demo-report` to prove the report pipeline.",
		GeneratedAt: now,
		Issues: []report.Issue{
			{ID: "NON-40", Title: "Agent Definitions, Skills \u0026 Report Export", Status: "in_progress", Severity: "high"},
		},
		Findings: []report.Finding{
			{
				Title:       sk.Identity(),
				Description: sk.Prompt,
				Source:      "examples/skills/" + a.Skills[0] + ".md",
				OccurredAt:  now,
			},
		},
		Timeline: []report.TimelineEvent{
			{At: now.Add(-2 * time.Hour), Event: "Case opened"},
			{At: now, Event: "Skill " + sk.Identity() + " applied"},
		},
	}
	return report.Write(os.Stdout, c)
}
