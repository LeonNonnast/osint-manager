package report

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Write renders c as Markdown to w. It never panics on empty input: an empty
// case still produces a well-formed document with a header and "no items"
// notes so downstream tooling (PR comments, file diffs) stays stable.
//
// Determinism: the output is deterministic for the same input — no timestamps
// are generated internally. If a generated-at timestamp is desired, set
// c.GeneratedAt before calling Write.
func Write(w io.Writer, c Case) error {
	if w == nil {
		return errors.New("report: nil writer")
	}
	if strings.TrimSpace(c.Title) == "" {
		return errors.New("report: case title is required")
	}

	var b strings.Builder
	writeHeader(&b, c)
	writeSummary(&b, c)
	writeIssues(&b, c)
	writeFindings(&b, c)
	writeTimeline(&b, c)

	_, err := io.WriteString(w, b.String())
	return err
}

func writeHeader(b *strings.Builder, c Case) {
	fmt.Fprintf(b, "# %s\n\n", c.Title)
	if !c.GeneratedAt.IsZero() {
		fmt.Fprintf(b, "_Generated: %s_\n\n", c.GeneratedAt.UTC().Format("2006-01-02 15:04:05 UTC"))
	}
}

func writeSummary(b *strings.Builder, c Case) {
	if strings.TrimSpace(c.Summary) == "" {
		return
	}
	fmt.Fprintf(b, "## Summary\n\n%s\n\n", c.Summary)
}

func writeIssues(b *strings.Builder, c Case) {
	b.WriteString("## Issues\n\n")
	if len(c.Issues) == 0 {
		b.WriteString("_No issues recorded._\n\n")
		return
	}
	b.WriteString("| ID | Title | Status | Severity |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	for _, it := range c.Issues {
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n",
			esc(it.ID), esc(it.Title), esc(it.Status), esc(it.Severity))
	}
	b.WriteString("\n")
}

func writeFindings(b *strings.Builder, c Case) {
	b.WriteString("## Findings\n\n")
	if len(c.Findings) == 0 {
		b.WriteString("_No findings recorded._\n\n")
		return
	}
	for i, f := range c.Findings {
		fmt.Fprintf(b, "### %d. %s\n\n", i+1, f.Title)
		if f.Source != "" {
			fmt.Fprintf(b, "_Source: %s_\n\n", f.Source)
		}
		if f.Description != "" {
			fmt.Fprintf(b, "%s\n\n", f.Description)
		}
	}
}

func writeTimeline(b *strings.Builder, c Case) {
	b.WriteString("## Timeline\n\n")
	if len(c.Timeline) == 0 {
		b.WriteString("_No timeline events._\n\n")
		return
	}
	events := append([]TimelineEvent(nil), c.Timeline...)
	sort.SliceStable(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	b.WriteString("| When | Event |\n")
	b.WriteString("| --- | --- |\n")
	for _, e := range events {
		fmt.Fprintf(b, "| %s | %s |\n", e.At.UTC().Format("2006-01-02 15:04:05 UTC"), esc(e.Event))
	}
	b.WriteString("\n")
}

// esc escapes pipe characters that would otherwise break Markdown table cells.
func esc(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}
