// Package prompt assembles llm.Prompt values from the building
// blocks the agent loop has at hand: a system prompt, the current
// case context, and the set of tool descriptions the model may
// call. Centralising the assembly keeps the agent loop from
// having to re-derive the same content and gives the rest of the
// system a single seam to instrument or override.
//
// The Builder is intentionally a fluent struct with With* methods
// rather than a constructor with many positional arguments. The
// surface is small enough to fit on one screen; every optional
// input is named so call sites stay readable.
package prompt

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// MessageRole values mirror the values Ollama's chat API expects.
// They are exported so tests can assert against the canonical
// strings rather than the literal "system"/"user"/"assistant".
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// Builder accumulates the inputs that go into a Prompt. Zero
// value is usable but produces an empty prompt; callers should
// use the With* methods to populate the fields they care about.
type Builder struct {
	systemPrompt string
	caseContext  *models.Case
	tools        []llm.ToolDescription
	messages     []llm.Message
	// now is overridable in tests so the rendered timestamp stays
	// deterministic. Production callers leave it at the zero value
	// and the builder calls time.Now().UTC() on demand.
	now func() time.Time
}

// New returns a Builder pre-populated with the given system
// prompt. An empty system prompt is allowed; the resulting
// Prompt simply omits the system role.
func New(systemPrompt string) *Builder {
	return &Builder{systemPrompt: systemPrompt}
}

// WithSystemPrompt overwrites the system prompt. Returns the
// receiver for chaining.
func (b *Builder) WithSystemPrompt(s string) *Builder {
	b.systemPrompt = s
	return b
}

// WithCaseContext attaches the case whose details should be
// surfaced to the model. A nil case is a no-op so the agent loop
// can pass a possibly-nil pointer without a guard.
func (b *Builder) WithCaseContext(c *models.Case) *Builder {
	b.caseContext = c
	return b
}

// WithTools sets the tools the model may call. A nil or empty
// slice disables tool calling.
func (b *Builder) WithTools(tools []llm.ToolDescription) *Builder {
	b.tools = tools
	return b
}

// WithMessages appends pre-built messages to the conversation
// history. The builder does not deduplicate; callers that need
// that behaviour must do it themselves before calling Build.
func (b *Builder) WithMessages(msgs []llm.Message) *Builder {
	b.messages = append(b.messages, msgs...)
	return b
}

// WithNow overrides the time source used for the "current time"
// line in the rendered case context. Tests use this to keep the
// output deterministic; production callers should leave it
// untouched.
func (b *Builder) WithNow(now func() time.Time) *Builder {
	b.now = now
	return b
}

// Build assembles the configured inputs into a Prompt. The case
// context is rendered as a system message so it is always
// available to the model, regardless of the conversation
// history. The system prompt, when set, is prepended in front of
// the case context so the case-specific details augment the
// generic instructions.
func (b *Builder) Build() (llm.Prompt, error) {
	prompt := llm.Prompt{Tools: b.tools}

	if b.systemPrompt != "" {
		prompt.System = b.systemPrompt
	}

	if b.caseContext != nil {
		rendered, err := renderCaseContext(b.caseContext, b.now)
		if err != nil {
			return llm.Prompt{}, fmt.Errorf("prompt: render case context: %w", err)
		}
		// If both the user-supplied system prompt and the case
		// context are present, combine them so the order stays
		// stable: operator prompt first, then the case-specific
		// facts.
		if prompt.System == "" {
			prompt.System = rendered
		} else {
			prompt.System = prompt.System + "\n\n" + rendered
		}
	}

	if len(b.messages) > 0 {
		prompt.Messages = append(prompt.Messages, b.messages...)
	}

	return prompt, nil
}

// renderCaseContext turns a *models.Case into a plain-text block
// suitable for inclusion in a system prompt. The format is
// intentionally human-readable so the model can quote it back to
// the operator during the investigation; structured callers that
// need machine-readable case metadata should read the model
// directly.
//
// A nil receiver is treated as "no case context" by callers; this
// function only needs to handle non-nil cases.
func renderCaseContext(c *models.Case, now func() time.Time) (string, error) {
	if c == nil {
		return "", nil
	}
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	var b strings.Builder
	b.WriteString("Investigation case:\n")
	fmt.Fprintf(&b, "- id: %s\n", c.ID)
	fmt.Fprintf(&b, "- title: %s\n", c.Title)
	if c.Description != "" {
		fmt.Fprintf(&b, "- description: %s\n", c.Description)
	}
	fmt.Fprintf(&b, "- status: %s\n", c.Status)
	if c.Model != "" {
		fmt.Fprintf(&b, "- model override: %s\n", c.Model)
	} else {
		b.WriteString("- model override: (none, using agent default)\n")
	}
	fmt.Fprintf(&b, "- allow cloud: %t\n", c.AllowCloud)
	fmt.Fprintf(&b, "- sensitivity: %s\n", c.Sensitivity)
	fmt.Fprintf(&b, "- now: %s\n", now().Format(time.RFC3339))
	return b.String(), nil
}

// EncodeToolsJSON marshals a tool slice to the JSON form Ollama's
// API expects. Exported so the Ollama client can reuse the same
// serialisation; tests use it to assert that the builder's Tools
// round-trip through the JSON encoder without surprise mutations.
func EncodeToolsJSON(tools []llm.ToolDescription) ([]byte, error) {
	out := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		if t.Name == "" {
			return nil, fmt.Errorf("prompt: tool at index %d has empty name", len(out))
		}
		entry := map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.Parameters,
			},
		}
		out = append(out, entry)
	}
	return json.Marshal(out)
}
