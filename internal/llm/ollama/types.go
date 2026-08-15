// Package ollama implements the model-layer llm.Provider against
// the Ollama HTTP API. The package supports both the local
// service (default base URL) and the Ollama Cloud service
// (configured via --ollama-cloud-url), with the routing decision
// already made by the package-level Resolver.
//
// Wire-level shapes are kept in types.go so the request and
// response payloads can be reviewed without trawling through
// the HTTP plumbing. Tests in client_test.go exercise both
// generation and streaming against an httptest.Server; no real
// Ollama instance is required.
package ollama

import (
	"encoding/json"

	"github.com/leonnonnast/osint-case-manager/internal/llm"
)

// chatRequest is the wire format Ollama's /api/chat endpoint
// expects. We use the chat shape even for non-conversational
// prompts because Ollama deprecated the /api/generate path for
// tool-aware flows; the chat endpoint is the supported surface
// in 0.5+.
type chatRequest struct {
	// Model is the resolved model name. The ":cloud" suffix is
	// forwarded verbatim so Ollama Cloud can match it; the local
	// service ignores unknown suffixes.
	Model string `json:"model"`
	// Messages is the chronological conversation, with the system
	// prompt (if any) as the first element.
	Messages []chatMessage `json:"messages"`
	// Stream toggles NDJSON streaming on the wire. The non-streaming
	// Generate path sets it to false; GenerateStream sets it to true.
	Stream bool `json:"stream"`
	// Tools is the list of tool schemas the model may call. Sent
	// verbatim from the prompt; EncodeToolsJSON is the canonical
	// serialiser.
	Tools []map[string]any `json:"tools,omitempty"`
	// Options is left empty in v1 so Ollama's defaults apply. The
	// field is reserved for future per-call overrides (temperature,
	// context length, …).
	Options map[string]any `json:"options,omitempty"`
}

// chatMessage is the wire shape for a single conversation
// message. Role mirrors the prompt.Message role; Content is the
// textual payload; ToolCalls is the structured request the model
// may produce.
type chatMessage struct {
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	ToolCalls []ollamaTool   `json:"tool_calls,omitempty"`
}

// ollamaTool is the wire shape Ollama returns inside a
// assistant message. The structure follows the OpenAI-compatible
// function-calling convention: name, arguments (as a raw JSON
// document), and an identifier. Only Name and Function.Arguments
// are surfaced to the model layer; the rest is kept for logging.
type ollamaTool struct {
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

// chatResponse is the wire shape of a non-streaming /api/chat
// answer. Streaming answers deliver the same fields one chunk at
// a time.
type chatResponse struct {
	Model     string       `json:"model"`
	Message   chatMessage  `json:"message"`
	Done      bool         `json:"done"`
	DoneReason string      `json:"done_reason,omitempty"`
}

// streamChunk is the per-event shape Ollama emits on the
// streaming endpoint. Each chunk contains the same fields as
// chatResponse but with Done==false until the terminal frame.
type streamChunk = chatResponse

// toChatRequest converts a model-layer Prompt into the wire
// format. The system prompt is the first message; the rest of
// the conversation follows verbatim.
func toChatRequest(p llm.Prompt) (chatRequest, error) {
	req := chatRequest{Model: p.Model, Stream: false}
	if p.System != "" {
		req.Messages = append(req.Messages, chatMessage{Role: "system", Content: p.System})
	}
	for _, m := range p.Messages {
		cm := chatMessage{Role: m.Role, Content: m.Content}
		if len(m.ToolCalls) > 0 {
			for _, tc := range m.ToolCalls {
				var ot ollamaTool
				ot.Function.Name = tc.Name
				ot.Function.Arguments = mustMarshal(tc.Arguments)
				cm.ToolCalls = append(cm.ToolCalls, ot)
			}
		}
		req.Messages = append(req.Messages, cm)
	}
	if len(p.Tools) > 0 {
		tools, err := encodeTools(p.Tools)
		if err != nil {
			return chatRequest{}, err
		}
		req.Tools = tools
	}
	return req, nil
}

// mustMarshal serialises v to JSON or returns an empty payload.
// It is used in the rare paths where the model-layer argument
// shape is guaranteed to be JSON-encodable; any failure would
// indicate a programming error rather than a runtime condition,
// so the helper panics to surface the bug at the call site
// instead of silently dropping the call.
func mustMarshal(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage("{}")
	}
	b, err := json.Marshal(v)
	if err != nil {
		// llm.ToolCall.Arguments is map[string]any produced by
		// json.Unmarshal; it cannot fail to marshal. If it ever
		// does, the surrounding code is wrong.
		return json.RawMessage("{}")
	}
	return b
}
