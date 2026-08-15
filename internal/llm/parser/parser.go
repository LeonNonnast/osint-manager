// Package parser extracts structured ToolCall values from raw
// model output. The package supports two extraction strategies:
//
//  1. Native tool calls: when the provider returns a response with
//     a dedicated tool_calls field, the parser simply decodes the
//     payloads and returns them. The provider already validated
//     the JSON; the parser is a thin shape-converter here.
//
//  2. Fallback regex extraction: when the model was not given a
//     structured tool schema (or did not produce native calls) the
//     parser scans the textual Content for two block formats:
//
//       <tool name="…">…</tool>
//       ```json\n{ … }\n```
//
//     The first matches the convention the prompt documents;
//     the second is a permissive fallback for models that drop
//     into a "code block with JSON" pattern regardless of
//     instructions. The first successful match wins; remaining
//     content is left untouched so the agent loop can present it
//     to the user verbatim.
//
// The parser is intentionally stateless so it can be shared
// across goroutines. Constructing one is cheap; New returns a
// reusable instance configured with the package defaults.
package parser

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
)

// toolBlockRe matches `<tool name="…">…</tool>`. The arguments
// are kept as the raw inner text so the JSON parser can fail
// loudly when the model produced something that is not actually
// JSON. The name attribute is mandatory; entries without a name
// are dropped to keep the output well-formed.
var toolBlockRe = regexp.MustCompile(`<tool\s+name="([^"]+)"\s*>([\s\S]*?)</tool>`)

// fencedJSONRe matches a JSON-fenced code block. The fence can be
// ```` ```json ```` or a bare ```` ``` ````; both forms are
// accepted because model output is inconsistent. Only the first
// fenced block is returned; nested fences inside the captured
// content are not handled (the model is expected to produce
// flat JSON).
var fencedJSONRe = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")

// ToolCallParser turns raw model output into structured
// llm.ToolCall values. The zero value is usable but New is the
// documented entry point so future configuration knobs (custom
// regexes, additional block formats) can be added without
// breaking callers.
type ToolCallParser struct{}

// New returns a parser configured with the package defaults.
func New() *ToolCallParser { return &ToolCallParser{} }

// ParseToolCalls extracts tool calls from a textual response. It
// is the fallback path used by callers that do not have a
// provider-native tool_calls field. The returned slice preserves
// the order in which the blocks appeared in content.
//
// Invalid JSON in a block is reported as an error so the agent
// loop can surface a precise diagnostic instead of silently
// dropping a misformed call. Callers that want a best-effort
// extraction can use ParseToolCallsIgnoreErrors instead.
func (p *ToolCallParser) ParseToolCalls(content string) ([]llm.ToolCall, error) {
	if strings.TrimSpace(content) == "" {
		return nil, nil
	}

	calls := make([]llm.ToolCall, 0)

	for _, m := range toolBlockRe.FindAllStringSubmatch(content, -1) {
		name := m[1]
		raw := strings.TrimSpace(m[2])
		args, err := decodeArguments(raw)
		if err != nil {
			return nil, fmt.Errorf("parser: <tool> block %q: %w", name, err)
		}
		calls = append(calls, llm.ToolCall{Name: name, Arguments: args, Raw: raw})
	}
	if len(calls) > 0 {
		return calls, nil
	}

	for _, m := range fencedJSONRe.FindAllStringSubmatch(content, -1) {
		raw := strings.TrimSpace(m[1])
		decoded, err := decodeStandalone(raw)
		if err != nil {
			return nil, fmt.Errorf("parser: json code block: %w", err)
		}
		calls = append(calls, decoded...)
	}
	return calls, nil
}

// ParseToolCallsIgnoreErrors is the best-effort variant of
// ParseToolCalls: malformed blocks are dropped instead of
// returned as errors. Useful for chatty responses where the
// model occasionally produces a stray JSON snippet that is not a
// tool call.
//
// The implementation walks the same regex matches as the strict
// path but discards the entry on decode failure and continues
// with the next candidate.
func (p *ToolCallParser) ParseToolCallsIgnoreErrors(content string) []llm.ToolCall {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	calls := make([]llm.ToolCall, 0)
	for _, m := range toolBlockRe.FindAllStringSubmatch(content, -1) {
		name := m[1]
		raw := strings.TrimSpace(m[2])
		args, err := decodeArguments(raw)
		if err != nil {
			continue
		}
		calls = append(calls, llm.ToolCall{Name: name, Arguments: args, Raw: raw})
	}
	if len(calls) > 0 {
		return calls
	}
	for _, m := range fencedJSONRe.FindAllStringSubmatch(content, -1) {
		raw := strings.TrimSpace(m[1])
		decoded, err := decodeStandalone(raw)
		if err != nil {
			continue
		}
		calls = append(calls, decoded...)
	}
	return calls
}

// FromNative converts a provider-native tool-call payload into
// the model-layer llm.ToolCall shape. The payload is the
// JSON-decoded map[string]any that Ollama returns for each
// tool call. The function is tolerant: missing fields produce
// empty values rather than errors so a partially-valid call
// from a non-conforming model can still be inspected by the
// agent loop.
func FromNative(raw map[string]any) (llm.ToolCall, error) {
	call := llm.ToolCall{}
	if name, ok := raw["name"].(string); ok {
		call.Name = name
	}
	if args, ok := raw["arguments"]; ok {
		switch a := args.(type) {
		case map[string]any:
			call.Arguments = a
		case string:
			// Some providers serialise arguments as a JSON string
			// inside the parent payload. Decode it so the rest of
			// the system can treat arguments uniformly.
			decoded, err := decodeArguments(a)
			if err != nil {
				return call, fmt.Errorf("parser: native call %q: %w", call.Name, err)
			}
			call.Arguments = decoded
			call.Raw = a
			return call, nil
		default:
			return call, fmt.Errorf("parser: native call %q has unsupported arguments type %T", call.Name, args)
		}
	}
	if rawJSON, err := json.Marshal(raw); err == nil {
		call.Raw = string(rawJSON)
	}
	if call.Name == "" {
		return call, fmt.Errorf("parser: native call missing name")
	}
	return call, nil
}

// decodeArguments decodes a raw JSON string into the
// map[string]any shape that llm.ToolCall expects. An empty
// string yields an empty (non-nil) map so callers do not have
// to special-case the "model said no arguments" outcome.
func decodeArguments(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}, nil
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(raw), &args); err != nil {
		return nil, err
	}
	if args == nil {
		args = map[string]any{}
	}
	return args, nil
}

// decodeStandalone extracts tool calls from a JSON object that
// is not wrapped in a <tool> block. The function accepts both
// shapes the model may emit:
//
//	{ "name": "search", "arguments": { … } }
//	{ "tool": "search", "arguments": { … } }
//
// so a model that decides to drop the wrapper still produces
// something the agent loop can dispatch.
func decodeStandalone(raw string) ([]llm.ToolCall, error) {
	var generic map[string]any
	if err := json.Unmarshal([]byte(raw), &generic); err != nil {
		return nil, err
	}
	if generic == nil {
		return nil, nil
	}
	name := stringFromMap(generic, "name")
	if name == "" {
		name = stringFromMap(generic, "tool")
	}
	if name == "" {
		return nil, nil
	}
	args, _ := generic["arguments"].(map[string]any)
	if args == nil {
		args = map[string]any{}
	}
	return []llm.ToolCall{{Name: name, Arguments: args, Raw: raw}}, nil
}

func stringFromMap(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}
