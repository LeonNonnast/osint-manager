package prompt_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
	"github.com/leonnonnast/osint-case-manager/internal/llm/prompt"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// TestBuildEmpty confirms the builder is safe to call with no
// inputs: the resulting prompt has no system, no messages, no
// tools, and an empty model name. This is the floor of the
// contract; everything else is additive.
func TestBuildEmpty(t *testing.T) {
	t.Parallel()
	p, err := prompt.New("").Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if p.System != "" {
		t.Errorf("System = %q, want empty", p.System)
	}
	if len(p.Messages) != 0 {
		t.Errorf("Messages len = %d, want 0", len(p.Messages))
	}
	if len(p.Tools) != 0 {
		t.Errorf("Tools len = %d, want 0", len(p.Tools))
	}
}

// TestBuildSystemPromptOnly checks the simplest non-empty case:
// a system prompt with no case context and no messages. The
// resulting prompt must carry the system verbatim.
func TestBuildSystemPromptOnly(t *testing.T) {
	t.Parallel()
	p, err := prompt.New("You are an analyst.").Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if p.System != "You are an analyst." {
		t.Errorf("System = %q, want %q", p.System, "You are an analyst.")
	}
}

// TestBuildWithCaseContext verifies the case context block
// appears in the system prompt, captures every documented
// field, and is deterministic when WithNow is supplied.
func TestBuildWithCaseContext(t *testing.T) {
	t.Parallel()
	fixed := time.Date(2026, 8, 14, 10, 0, 0, 0, time.UTC)
	c := &models.Case{
		ID:          "case-1",
		Title:       "Acme",
		Description: "desc",
		Status:      models.CaseStatusOpen,
		Model:       "llama3.1:cloud",
		AllowCloud:  true,
		Sensitivity: models.CaseSensitivityInternal,
	}

	p, err := prompt.New("").
		WithCaseContext(c).
		WithNow(func() time.Time { return fixed }).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	for _, want := range []string{
		"case-1", "Acme", "desc", "open",
		"llama3.1:cloud", "allow cloud: true", "sensitivity: internal",
		"2026-08-14T10:00:00Z",
	} {
		if !strings.Contains(p.System, want) {
			t.Errorf("System missing %q\n---\n%s\n---", want, p.System)
		}
	}
}

// TestBuildSystemAndCaseContextCombined checks that when both a
// user-supplied system prompt and a case context are provided,
// they are joined in the documented order: operator prompt
// first, then the case facts.
func TestBuildSystemAndCaseContextCombined(t *testing.T) {
	t.Parallel()
	c := &models.Case{ID: "case-1", Title: "Acme"}
	p, err := prompt.New("operator prompt").
		WithCaseContext(c).
		WithNow(func() time.Time { return time.Unix(0, 0).UTC() }).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !strings.HasPrefix(p.System, "operator prompt\n\n") {
		t.Errorf("expected operator prompt at start, got %q", p.System)
	}
	if !strings.Contains(p.System, "case-1") {
		t.Errorf("case context missing: %q", p.System)
	}
}

// TestBuildWithMessages confirms user messages pass through
// verbatim and preserve order. The builder is a thin assembler;
// it does not deduplicate or rewrite.
func TestBuildWithMessages(t *testing.T) {
	t.Parallel()
	p, err := prompt.New("").
		WithMessages([]llm.Message{
			{Role: "user", Content: "hi"},
			{Role: "assistant", Content: "hello"},
		}).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(p.Messages) != 2 {
		t.Fatalf("Messages len = %d, want 2", len(p.Messages))
	}
	if p.Messages[0].Content != "hi" || p.Messages[1].Content != "hello" {
		t.Errorf("Messages = %+v, want hi/hello", p.Messages)
	}
}

// TestBuildWithTools confirms the tool list round-trips into
// the prompt. EncodeToolsJSON is also exercised to guarantee
// the wire shape matches the Ollama schema.
func TestBuildWithTools(t *testing.T) {
	t.Parallel()
	tools := []llm.ToolDescription{
		{
			Name:        "search",
			Description: "search the web",
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"q": map[string]any{"type": "string"},
				},
			},
		},
	}
	p, err := prompt.New("").WithTools(tools).Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(p.Tools) != 1 || p.Tools[0].Name != "search" {
		t.Errorf("Tools = %+v, want one entry named search", p.Tools)
	}

	raw, err := prompt.EncodeToolsJSON(tools)
	if err != nil {
		t.Fatalf("EncodeToolsJSON: %v", err)
	}
	var decoded []map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("decode encoded tools: %v", err)
	}
	if len(decoded) != 1 {
		t.Fatalf("decoded len = %d, want 1", len(decoded))
	}
	fn, _ := decoded[0]["function"].(map[string]any)
	if fn["name"] != "search" {
		t.Errorf("decoded name = %v, want search", fn["name"])
	}
}

// TestEncodeToolsJSONRejectsEmptyName ensures the canonical
// serialiser refuses malformed inputs. The Ollama client has
// the same check; the test guards against a regression in
// either layer.
func TestEncodeToolsJSONRejectsEmptyName(t *testing.T) {
	t.Parallel()
	if _, err := prompt.EncodeToolsJSON([]llm.ToolDescription{{Name: ""}}); err == nil {
		t.Errorf("expected error for empty tool name, got nil")
	}
}

// TestBuildLongSystemPromptAndUnicode verifies the builder
// handles non-ASCII case data without mangling. The acceptance
// bar calls out Unicode in the case context specifically.
func TestBuildLongSystemPromptAndUnicode(t *testing.T) {
	t.Parallel()
	unicode := &models.Case{
		ID:    "case-ü",
		Title: "Untersuchung ÄÖÜ 🔍",
	}
	long := strings.Repeat("Investigate carefully. ", 200)
	p, err := prompt.New(long).
		WithCaseContext(unicode).
		WithNow(func() time.Time { return time.Unix(0, 0).UTC() }).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if !strings.Contains(p.System, "ÄÖÜ 🔍") {
		t.Errorf("unicode dropped: %q", p.System)
	}
	if !strings.HasPrefix(p.System, long) {
		t.Errorf("operator prompt not preserved at start")
	}
}
