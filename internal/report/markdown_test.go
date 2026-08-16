package report

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestWrite_Populated(t *testing.T) {
	c := Case{
		Title:       "Test Case",
		Summary:     "A summary.",
		GeneratedAt: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
		Issues: []Issue{
			{ID: "I-1", Title: "Issue One", Status: "open", Severity: "high"},
		},
		Findings: []Finding{
			{Title: "F1", Description: "desc", Source: "src", OccurredAt: time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)},
		},
		Timeline: []TimelineEvent{
			{At: time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC), Event: "Started"},
		},
	}
	var buf bytes.Buffer
	if err := Write(&buf, c); err != nil {
		t.Fatalf("write: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "# Test Case") {
		t.Error("missing H1")
	}
	if !strings.Contains(out, "## Issues") {
		t.Error("missing Issues section")
	}
	if !strings.Contains(out, "## Findings") {
		t.Error("missing Findings section")
	}
	if !strings.Contains(out, "## Timeline") {
		t.Error("missing Timeline section")
	}
	if !strings.Contains(out, "2026-08-14 12:00:00 UTC") {
		t.Error("missing generated-at timestamp")
	}
}

func TestWrite_EmptySections(t *testing.T) {
	c := Case{
		Title:       "Empty Case",
		GeneratedAt: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
	}
	var buf bytes.Buffer
	if err := Write(&buf, c); err != nil {
		t.Fatalf("write: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "_No issues recorded._") {
		t.Error("missing empty issues note")
	}
	if !strings.Contains(out, "_No findings recorded._") {
		t.Error("missing empty findings note")
	}
	if !strings.Contains(out, "_No timeline events._") {
		t.Error("missing empty timeline note")
	}
}

func TestWrite_Deterministic(t *testing.T) {
	c := Case{
		Title:       "Determinism",
		GeneratedAt: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
		Issues: []Issue{
			{ID: "A", Title: "Alpha", Status: "open", Severity: "low"},
		},
	}
	var b1, b2 bytes.Buffer
	_ = Write(&b1, c)
	_ = Write(&b2, c)
	if b1.String() != b2.String() {
		t.Error("output is not deterministic")
	}
}

func TestWrite_PipeEscape(t *testing.T) {
	c := Case{
		Title:       "Pipe",
		GeneratedAt: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
		Issues: []Issue{
			{ID: "I|1", Title: "A | B", Status: "open", Severity: "high"},
		},
	}
	var buf bytes.Buffer
	_ = Write(&buf, c)
	if strings.Contains(buf.String(), "| A | B |") {
		t.Error("pipe not escaped")
	}
}

func TestWrite_NoTitle(t *testing.T) {
	c := Case{Title: " "}
	var buf bytes.Buffer
	if err := Write(&buf, c); err == nil {
		t.Error("expected error for empty title")
	}
}

func TestWrite_UTF8(t *testing.T) {
	c := Case{
		Title:       "Ümlauts and 🚀",
		GeneratedAt: time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC),
		Summary:     "Ärger mit Öl und Übung.",
	}
	var buf bytes.Buffer
	if err := Write(&buf, c); err != nil {
		t.Fatalf("write: %v", err)
	}
	if !strings.Contains(buf.String(), "Ümlauts") {
		t.Error("UTF-8 round-trip broken")
	}
}
