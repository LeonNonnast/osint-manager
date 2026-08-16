// Package report produces Markdown reports from Case data.
package report

import "time"

// Issue is a minimal issue representation sufficient for report rendering.
// The real Case Workflow package will satisfy this shape; we keep report
// decoupled so tests can build cases directly.
type Issue struct {
	ID       string
	Title    string
	Status   string
	Severity string
}

// Finding is an individual observation recorded during a case.
type Finding struct {
	Title       string
	Description string
	Source      string
	OccurredAt  time.Time
}

// TimelineEvent is a chronological entry in the case timeline.
type TimelineEvent struct {
	At    time.Time
	Event string
}

// Case is the input shape for a report. It deliberately contains only what
// the report needs — no agent or skill internals.
type Case struct {
	Title       string
	Summary     string
	Issues      []Issue
	Findings    []Finding
	Timeline    []TimelineEvent
	GeneratedAt time.Time
}
