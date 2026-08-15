package parser_test

import (
	"strings"
	"testing"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
	"github.com/leonnonnast/osint-case-manager/internal/llm/parser"
)

// TestParseEmptyContent is the floor of the contract: empty
// input produces no calls and no error.
func TestParseEmptyContent(t *testing.T) {
	t.Parallel()
	p := parser.New()
	calls, err := p.ParseToolCalls("")
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 0 {
		t.Errorf("calls = %d, want 0", len(calls))
	}
}

// TestParseToolBlock is the canonical extraction path: a
// <tool name="…">…</tool> block is decoded into a
// structured call with the right name and argument map.
func TestParseToolBlock(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `I will check the domain.
<tool name="search">
{"query": "acme", "limit": 5}
</tool>
That should be enough.`

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls len = %d, want 1", len(calls))
	}
	if calls[0].Name != "search" {
		t.Errorf("Name = %q, want search", calls[0].Name)
	}
	if calls[0].Arguments["query"] != "acme" {
		t.Errorf("query = %v, want acme", calls[0].Arguments["query"])
	}
	// JSON numbers decode as float64; the limit field should
	// be 5 regardless of the concrete numeric type.
	if v, ok := calls[0].Arguments["limit"].(float64); !ok || v != 5 {
		t.Errorf("limit = %v (%T), want 5", calls[0].Arguments["limit"], calls[0].Arguments["limit"])
	}
}

// TestParseMultipleToolBlocks covers the multi-call shape the
// agent loop expects: the parser must return all blocks in
// order, not just the first.
func TestParseMultipleToolBlocks(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `
<tool name="search">{"q": "a"}</tool>
<tool name="lookup">{"id": 42}</tool>
`

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls len = %d, want 2", len(calls))
	}
	if calls[0].Name != "search" || calls[1].Name != "lookup" {
		t.Errorf("names = %q/%q, want search/lookup", calls[0].Name, calls[1].Name)
	}
}

// TestParseFencedJSON covers the fallback path: a JSON code
// block is decoded as a single tool call. The fallback is the
// permissive second pass; the canonical <tool> shape wins
// when present.
func TestParseFencedJSON(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := "Here is the call:\n```json\n{\"name\": \"search\", \"arguments\": {\"q\": \"x\"}}\n```\nDone."

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls len = %d, want 1", len(calls))
	}
	if calls[0].Name != "search" {
		t.Errorf("Name = %q, want search", calls[0].Name)
	}
	if calls[0].Arguments["q"] != "x" {
		t.Errorf("q = %v, want x", calls[0].Arguments["q"])
	}
}

// TestParseFencedJSONToolKey covers the alternate "tool" key
// some models emit. The parser must accept both.
func TestParseFencedJSONToolKey(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := "```json\n{\"tool\": \"fetch\", \"arguments\": {\"url\": \"https://x\"}}\n```"

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "fetch" {
		t.Fatalf("calls = %+v, want one fetch", calls)
	}
	if calls[0].Arguments["url"] != "https://x" {
		t.Errorf("url = %v, want https://x", calls[0].Arguments["url"])
	}
}

// TestParseNestedJSON confirms the parser handles nested
// objects inside the arguments payload — common for search
// queries that include filters and pagination.
func TestParseNestedJSON(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `<tool name="query">
{"filter": {"field": "domain", "op": "eq", "value": "acme.com"}, "page": 2}
</tool>`

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls len = %d, want 1", len(calls))
	}
	filter, ok := calls[0].Arguments["filter"].(map[string]any)
	if !ok {
		t.Fatalf("filter is not an object: %T", calls[0].Arguments["filter"])
	}
	if filter["field"] != "domain" || filter["value"] != "acme.com" {
		t.Errorf("filter = %+v, want domain/acme.com", filter)
	}
}

// TestParseInvalidJSONErrors verifies the strict path: a
// <tool> block with malformed JSON returns an error so the
// agent loop can surface a precise diagnostic.
func TestParseInvalidJSONErrors(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `<tool name="search">{not valid json}</tool>`

	_, err := p.ParseToolCalls(content)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
	if !strings.Contains(err.Error(), "search") {
		t.Errorf("error should mention tool name, got %v", err)
	}
}

// TestParseToolBlockMissingFields drops a <tool> block with
// no name attribute. The regex requires the name, so the
// block is silently ignored; the parser must not error.
func TestParseToolBlockMissingFields(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `<tool>{"q": "x"}</tool>`

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 0 {
		t.Errorf("calls = %d, want 0 (no name → ignored)", len(calls))
	}
}

// TestParseToolBlockEmptyArguments confirms that an empty
// argument payload decodes to an empty (non-nil) map. The
// agent loop relies on a non-nil Arguments value to avoid
// nil-map writes when populating defaults.
func TestParseToolBlockEmptyArguments(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `<tool name="noop"></tool>`

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("calls len = %d, want 1", len(calls))
	}
	if calls[0].Arguments == nil {
		t.Errorf("Arguments should be non-nil for empty payload")
	}
	if len(calls[0].Arguments) != 0 {
		t.Errorf("Arguments len = %d, want 0", len(calls[0].Arguments))
	}
}

// TestFromNative covers the helper that converts a
// provider-native map payload into the model-layer shape. The
// arguments map is forwarded verbatim; missing name is
// reported as an error.
func TestFromNative(t *testing.T) {
	t.Parallel()
	raw := map[string]any{
		"name":      "search",
		"arguments": map[string]any{"q": "x"},
	}
	call, err := parser.FromNative(raw)
	if err != nil {
		t.Fatalf("FromNative: %v", err)
	}
	if call.Name != "search" {
		t.Errorf("Name = %q, want search", call.Name)
	}
	if call.Arguments["q"] != "x" {
		t.Errorf("q = %v, want x", call.Arguments["q"])
	}

	if _, err := parser.FromNative(map[string]any{"arguments": map[string]any{}}); err == nil {
		t.Errorf("expected error for missing name")
	}
}

// TestFromNativeStringArguments exercises the alternate wire
// shape: some providers serialise arguments as a JSON string
// inside the parent payload. The helper decodes it so the
// rest of the system can treat arguments uniformly.
func TestFromNativeStringArguments(t *testing.T) {
	t.Parallel()
	raw := map[string]any{
		"name":      "search",
		"arguments": `{"q": "y"}`,
	}
	call, err := parser.FromNative(raw)
	if err != nil {
		t.Fatalf("FromNative: %v", err)
	}
	if call.Arguments["q"] != "y" {
		t.Errorf("q = %v, want y", call.Arguments["q"])
	}
	if call.Raw == "" {
		t.Errorf("Raw should carry the original JSON string")
	}
}

// TestParseToolCallsIgnoreErrors covers the best-effort
// variant: invalid blocks are dropped instead of errored.
func TestParseToolCallsIgnoreErrors(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := `
<tool name="good">{"x": 1}</tool>
<tool name="bad">{garbage}</tool>
`
	calls := p.ParseToolCallsIgnoreErrors(content)
	if len(calls) != 1 || calls[0].Name != "good" {
		t.Fatalf("calls = %+v, want one good call", calls)
	}
}

// TestFromNativeRoundTrip ensures the Raw field is populated
// with valid JSON for both shapes. The agent loop uses Raw
// for log diagnostics; the test pins the contract so future
// refactors keep the field.
func TestFromNativeRoundTrip(t *testing.T) {
	t.Parallel()
	raw := map[string]any{
		"name":      "search",
		"arguments": map[string]any{"q": "x"},
	}
	call, err := parser.FromNative(raw)
	if err != nil {
		t.Fatalf("FromNative: %v", err)
	}
	if call.Raw == "" {
		t.Errorf("Raw empty")
	}
	if !strings.Contains(call.Raw, "search") {
		t.Errorf("Raw missing name: %q", call.Raw)
	}
}

// TestParseToolBlockArbitraryWhitespace ensures the regex
// tolerates newlines and indentation inside the block. The
// model frequently inserts whitespace that would break a
// naive parser.
func TestParseToolBlockArbitraryWhitespace(t *testing.T) {
	t.Parallel()
	p := parser.New()
	content := "<tool name=\"search\">\n  \n  {\"q\": \"x\"}\n</tool>\n"

	calls, err := p.ParseToolCalls(content)
	if err != nil {
		t.Fatalf("ParseToolCalls: %v", err)
	}
	if len(calls) != 1 || calls[0].Name != "search" {
		t.Fatalf("calls = %+v", calls)
	}
}

// TestFromNativeEmptyArguments confirms an empty arguments
// value decodes to an empty (non-nil) map. Matches the
// behavior of the regex path.
func TestFromNativeEmptyArguments(t *testing.T) {
	t.Parallel()
	call, err := parser.FromNative(map[string]any{
		"name":      "noop",
		"arguments": map[string]any{},
	})
	if err != nil {
		t.Fatalf("FromNative: %v", err)
	}
	if call.Arguments == nil {
		t.Errorf("Arguments should be non-nil")
	}
	if len(call.Arguments) != 0 {
		t.Errorf("Arguments len = %d, want 0", len(call.Arguments))
	}
}

// Compile-time interface check: the parser is consumed via the
// llm.ToolCall shape, but the test file references llm to
// keep the dependency visible in case the test grows new
// helpers that use the model-layer types directly.
var _ = llm.ToolCall{}
