// Package llm provides the model-layer abstraction used by the agent
// loop. The package defines a small Provider interface so the rest of
// the application can stay unaware of which concrete backend (Ollama
// local, Ollama cloud, future providers) actually serves the request.
//
// The contract intentionally matches the input/output shapes already
// used by the agent loop — a Prompt assembles the request payload, a
// Response carries the model answer (and any tool calls the model
// asked for), and a Stream surfaces incremental chunks for long
// completions.
package llm

import (
	"context"
	"errors"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// ToolDescription is the schema-agnostic description of a callable
// tool that the model may invoke. Concrete providers map this into
// their native tool format (Ollama's "tools" array, future OpenAI
// function-calling shape, …).
type ToolDescription struct {
	// Name is the identifier the model uses to call the tool. It
	// must match the registration the agent loop uses to dispatch
	// the call.
	Name string
	// Description is a short human-readable summary that helps the
	// model decide when to call the tool.
	Description string
	// Parameters is a JSON Schema describing the tool's argument
	// shape. Stored as a raw JSON document so providers can forward
	// it verbatim.
	Parameters map[string]any
}

// Message is a single conversational turn included in a Prompt. The
// agent loop sends messages chronologically; the provider is free to
// merge or split roles internally as required by the underlying API.
type Message struct {
	// Role is one of "system", "user", "assistant", or "tool". Empty
	// roles are treated as "user" by the provider.
	Role string
	// Content is the textual payload of the message. For tool-result
	// messages Content carries the tool's return value as a string.
	Content string
	// ToolCalls is populated on assistant messages when the model
	// asked to invoke a tool. The agent loop drains the slice in
	// order, executes each call, and feeds the results back as new
	// tool-role messages.
	ToolCalls []ToolCall
}

// ToolCall is a structured request from the model to invoke a tool.
// The Name must match a registered ToolDescription; Arguments is the
// decoded parameter payload. Raw is kept for diagnostics and for
// providers that need to forward the original JSON verbatim.
type ToolCall struct {
	Name      string
	Arguments map[string]any
	Raw       string
}

// Prompt is the assembled request sent to a Provider. It is built by
// the prompt.Builder and consumed verbatim by providers — providers
// MUST NOT mutate the Prompt.
type Prompt struct {
	// System is the system message prepended to the conversation.
	// An empty string omits the system role.
	System string
	// Messages is the chronological conversation history.
	Messages []Message
	// Tools is the set of tools the model may call. An empty slice
	// disables tool calling for the request.
	Tools []ToolDescription
	// Model is the resolved model name; see resolver.ResolveModel
	// for the selection rules. An empty string is treated as "let
	// the provider pick".
	Model string
}

// Response is the provider's non-streaming answer.
type Response struct {
	// Content is the model's textual reply.
	Content string
	// ToolCalls is the list of tool invocations the model asked for.
	// Providers that do not support native tool calling return an
	// empty slice; the parser package falls back to regex extraction
	// in that case.
	ToolCalls []ToolCall
	// Model is the model name that produced the reply. Useful when
	// the prompt did not pin a model and the provider picked one.
	Model string
	// Done is true for terminal chunks. Non-streaming responses
	// always report Done == true.
	Done bool
}

// Stream is a thin wrapper around a channel of Response values. The
// channel is closed by the provider when the stream ends; callers
// range over Stream.Ch until the channel is empty. Stream is
// always returned by pointer so the terminal Err field is shared
// between the provider goroutine and the caller.
type Stream struct {
	// Ch receives incremental Response chunks. The final chunk has
	// Done == true.
	Ch <-chan Response
	// Err is the terminal error if the stream aborted before
	// completion. It is non-nil only after Ch is closed.
	Err error
}

// Provider is the model-layer contract. Implementations are safe for
// concurrent use by multiple goroutines.
//
// The agent loop obtains a Provider through a registry or factory; in
// v1 the only implementation lives under internal/llm/ollama.
type Provider interface {
	// Generate issues a non-streaming completion. Implementations
	// MUST honour ctx cancellation and return ctx.Err() if the
	// caller cancels before the response arrives.
	Generate(ctx context.Context, prompt Prompt) (Response, error)

	// GenerateStream issues a streaming completion. The returned
	// Stream's channel is closed by the implementation; the caller
	// drains it until close. Implementations MUST honour ctx.
	// The returned pointer is shared between caller and provider
	// goroutine; the terminal Err field is safe to read after
	// Stream.Ch is closed.
	GenerateStream(ctx context.Context, prompt Prompt) (*Stream, error)
}

// Endpoint identifies the destination of a resolved model. The
// resolver returns one of these constants so callers can pick the
// right HTTP client without parsing model names themselves.
type Endpoint string

const (
	// EndpointLocal routes to the on-device Ollama service.
	EndpointLocal Endpoint = "local"
	// EndpointCloud routes to the Ollama Cloud service.
	EndpointCloud Endpoint = "cloud"
)

// IsCloud reports whether the endpoint is the cloud one.
func (e Endpoint) IsCloud() bool { return e == EndpointCloud }

// String makes Endpoint satisfy fmt.Stringer so log messages stay
// readable.
func (e Endpoint) String() string { return string(e) }

// CloudSuffix is the tag appended to a model name to route it to
// the cloud endpoint. Exported so tests and other packages can
// share the convention.
const CloudSuffix = ":cloud"

// IsCloudModel reports whether the given model name opts in to the
// cloud endpoint. The check is purely lexical and CASE-SENSITIVE:
// only the exact lowercase suffix ":cloud" is recognised.  Using
// ":CLOUD", ":Cloud" or any other variant will NOT match and the
// model will be routed to the local endpoint.  This strictness is
// intentional — it prevents accidental cloud usage when a model
// name happens to contain the word "cloud" in a different case.
//
// The bare ":cloud" string is accepted as a degenerate case so a
// misconfigured model still routes to the cloud endpoint rather
// than silently falling through to the local service.
func IsCloudModel(model string) bool {
	return len(model) >= len(CloudSuffix) && model[len(model)-len(CloudSuffix):] == CloudSuffix
}

// StripCloudSuffix returns the model name without the trailing
// ":cloud" tag, when present. Callers that need the original model
// name (for example, to forward it to the cloud provider) can use
// the returned value.
func StripCloudSuffix(model string) string {
	if IsCloudModel(model) {
		return model[:len(model)-len(CloudSuffix)]
	}
	return model
}

// ErrNoProvider is returned by helpers that need a Provider but
// none was configured. Wrapped so callers can detect it with
// errors.Is.
var ErrNoProvider = errors.New("llm: no provider configured")

// SensitivityForCase is a small helper that pulls the sensitivity
// out of a *models.Case, defaulting to Normal when the pointer is
// nil. Centralising the default keeps the resolver logic compact
// and ensures the same fallback applies wherever the resolver is
// used.
func SensitivityForCase(c *models.Case) models.CaseSensitivity {
	if c == nil {
		return models.CaseSensitivityNormal
	}
	if c.Sensitivity == "" {
		return models.CaseSensitivityNormal
	}
	return c.Sensitivity
}

// ModelForCase is the small helper that returns the case-level
// model override when set, or the supplied fallback otherwise.
// Empty overrides fall through to the fallback so callers do not
// need to repeat the empty-string check.
func ModelForCase(c *models.Case, fallback string) string {
	if c != nil && c.Model != "" {
		return c.Model
	}
	return fallback
}

// Drain reads a Stream to completion and returns the joined
// response. It is a convenience for callers that want streaming
// semantics but a single Response-shaped result. The implementation
// concatenates Content and ToolCalls across chunks in arrival order.
func Drain(ctx context.Context, p Provider, prompt Prompt) (Response, error) {
	stream, err := p.GenerateStream(ctx, prompt)
	if err != nil {
		return Response{}, err
	}
	combined := Response{}
	for chunk := range stream.Ch {
		if chunk.Content != "" {
			combined.Content += chunk.Content
		}
		if len(chunk.ToolCalls) > 0 {
			combined.ToolCalls = append(combined.ToolCalls, chunk.ToolCalls...)
		}
		if chunk.Model != "" {
			combined.Model = chunk.Model
		}
		if chunk.Done {
			combined.Done = true
		}
	}
	if err := stream.Err; err != nil {
		return combined, err
	}
	return combined, nil
}
