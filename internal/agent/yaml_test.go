package agent

import (
	"errors"
	"testing"
)

func TestParseAgent_RoundTrip(t *testing.T) {
	raw := []byte(`name: test-agent
model: claude-sonnet
system_prompt: "be nice"
budget:
  max_tool_calls: 10
  max_duration_minutes: 5
tool_scope:
  - web_search
skills:
  - whois-analysis
`)
	a, err := ParseAgent(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if a.Name != "test-agent" {
		t.Errorf("name = %q, want test-agent", a.Name)
	}
	if a.Model != "claude-sonnet" {
		t.Errorf("model = %q, want claude-sonnet", a.Model)
	}
	if a.Budget.MaxToolCalls != 10 {
		t.Errorf("max_tool_calls = %d, want 10", a.Budget.MaxToolCalls)
	}
	if len(a.ToolScope) != 1 || a.ToolScope[0] != "web_search" {
		t.Errorf("tool_scope = %v", a.ToolScope)
	}
	if len(a.Skills) != 1 || a.Skills[0] != "whois-analysis" {
		t.Errorf("skills = %v", a.Skills)
	}
}

func TestParseAgent_UnknownField(t *testing.T) {
	raw := []byte(`name: bad
model: m
system_prompt: s
prompt_template: ignored
`)
	_, err := ParseAgent(raw)
	if err == nil {
		t.Fatal("expected error for unknown field")
	}
	if !errors.Is(err, ErrUnknownField) {
		t.Errorf("expected ErrUnknownField, got %v", err)
	}
}

func TestParseAgent_MissingName(t *testing.T) {
	raw := []byte(`model: m
system_prompt: s
`)
	_, err := ParseAgent(raw)
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrUnknownField) {
		// expected because "name" is missing — Validate catches it
		// but we should still get an error
	}
}

func TestParseAgent_NegativeBudget(t *testing.T) {
	raw := []byte(`name: bad
model: m
system_prompt: s
budget:
  max_tool_calls: -1
`)
	_, err := ParseAgent(raw)
	if err == nil {
		t.Fatal("expected error for negative budget")
	}
}

func TestParseAgent_EmptyFile(t *testing.T) {
	_, err := ParseAgent([]byte{})
	if err == nil {
		t.Fatal("expected error for empty file")
	}
}
