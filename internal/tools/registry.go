// Package tools defines the Tool interface and the in-process
// registry that the agent loop (NON-34) and the audit proxy
// (NON-38) consult to discover what capabilities are available.
//
// A tool is anything that takes a JSON-shaped parameter object and
// returns a JSON-shaped result. The two flavours are:
//
//   - Built-in tools: Go-implemented and registered at startup
//     (whois, dns).
//   - MCP tools: discovered from a configured MCP server by
//     internal/mcp.Client and registered lazily once the server's
//     tool list is known.
//
// The registry is the single source of truth at runtime; the
// `models.Tool` struct is the persistent metadata for the same
// concept (see pkg/models/mcp.go).
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// Tool is the contract every callable capability implements. The
// agent loop uses Name / Description / Schema to construct prompts;
// Execute performs the call.
//
// The implementation must be safe for concurrent use; the registry
// will hand the same instance to many goroutines.
type Tool interface {
	// Name returns the canonical, case-sensitive tool name. The
	// registry enforces uniqueness on this field.
	Name() string

	// Description is a short, human-readable summary of what the
	// tool does. It is exposed verbatim to the LLM.
	Description() string

	// Schema returns the JSON Schema for the parameter object. The
	// string must be valid JSON.
	Schema() string

	// Source identifies where the tool came from (built-in or
	// discovered from an MCP server).
	Source() string

	// CostPerCallCents returns the cost of a single invocation in
	// cents. Zero means free.
	CostPerCallCents() int64

	// Execute runs the tool. params is a decoded JSON object as a
	// map; the implementation is responsible for validating fields
	// against Schema. The returned value is a JSON-marshalable
	// result that the agent loop ships back to the LLM.
	Execute(ctx context.Context, params map[string]any) (any, error)
}

// ErrToolNotFound is returned by Registry.Get when no tool is
// registered under the requested name.
var ErrToolNotFound = errors.New("tools: not found")

// ErrToolExists is returned by Registry.Register when the supplied
// name is already taken. The first registration wins; subsequent
// collisions are reported so the agent loop can flag a config
// problem instead of silently shadowing a tool.
var ErrToolExists = errors.New("tools: name already registered")

// ErrNilTool is returned by Registry.Register when the supplied
// tool is nil. A nil registration would otherwise panic deep in a
// concurrent call site, so we fail fast at the boundary.
var ErrNilTool = errors.New("tools: nil tool")

// Registry is a thread-safe collection of Tool instances keyed by
// Name. Lookups are O(1) over a map; iteration order is not
// defined but List returns results in deterministic (alphabetical)
// order so the agent loop can build stable prompts.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry returns an empty registry. The returned value is the
// zero value for the struct and ready to use; this constructor is
// provided for readability and future extensibility.
func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]Tool)}
}

// Register adds tool to the registry. It returns ErrToolExists if
// a tool with the same name is already registered, and ErrNilTool
// if tool is nil. The registry does not copy the tool; the caller
// must not mutate it after registration.
func (r *Registry) Register(tool Tool) error {
	if tool == nil {
		return ErrNilTool
	}
	name := tool.Name()
	if name == "" {
		return fmt.Errorf("%w: tool name is empty", ErrNilTool)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.tools[name]; ok {
		return fmt.Errorf("%w: %s", ErrToolExists, name)
	}
	r.tools[name] = tool
	return nil
}

// MustRegister is the panicking sibling of Register. It is intended
// for startup wiring where a duplicate name is a programmer error.
func (r *Registry) MustRegister(tool Tool) {
	if err := r.Register(tool); err != nil {
		panic(err)
	}
}

// Get returns the tool registered under name, or ErrToolNotFound.
func (r *Registry) Get(name string) (Tool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrToolNotFound, name)
	}
	return t, nil
}

// Has reports whether a tool with the given name is registered.
func (r *Registry) Has(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.tools[name]
	return ok
}

// List returns every registered tool in alphabetical order of Name.
// The slice is freshly allocated; mutating it is safe.
func (r *Registry) List() []Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Tool, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out
}

// Names returns the sorted names of every registered tool.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for n := range r.tools {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Metadata returns the persistent models.Tool view of every
// registered tool. This is what the agent loop hands to the LLM
// for tool discovery; the registry is the live, in-process side
// of the same data.
func (r *Registry) Metadata() []Metadata {
	tools := r.List()
	out := make([]Metadata, 0, len(tools))
	for _, t := range tools {
		out = append(out, Metadata{
			Name:             t.Name(),
			Description:      t.Description(),
			Schema:           t.Schema(),
			Source:           t.Source(),
			CostPerCallCents: t.CostPerCallCents(),
		})
	}
	return out
}

// Metadata is the registry-side projection of a Tool. It mirrors
// models.Tool but lives here to avoid an import cycle (the
// registry is consumed by callers that have not yet committed to
// the models package).
type Metadata struct {
	Name             string `json:"name"`
	Description      string `json:"description"`
	Schema           string `json:"schema"`
	Source           string `json:"source"`
	CostPerCallCents int64  `json:"cost_per_call_cents"`
}

// Execute is a convenience wrapper around Get + Execute. It is the
// single entry point that the agent loop calls; centralising here
// keeps the audit hook (NON-38) a one-line change.
//
// params is decoded as a JSON object; if the caller already has a
// map, the function is a no-op. If the caller has raw JSON bytes,
// pass them through json.Unmarshal before calling.
func (r *Registry) Execute(ctx context.Context, name string, params map[string]any) (any, error) {
	tool, err := r.Get(name)
	if err != nil {
		return nil, err
	}
	return tool.Execute(ctx, params)
}

// ToolExecutor is the seam the audit proxy (NON-38) will wrap.
// A Registry satisfies this interface; a future AuditProxy will
// also satisfy it, so callers (agent loop, REST handlers) can
// program against the interface and remain agnostic to whether
// the call is wrapped or not.
//
// The interface is deliberately narrow — just enough for the
// audit proxy to inject signature/log/secret-injection logic
// without becoming a back door for unrelated cross-cutting
// concerns.
type ToolExecutor interface {
	// Execute dispatches a tool call. The semantics are identical
	// to Registry.Execute: look up the tool by name, validate the
	// caller (audit proxy will add this), call Execute, return the
	// result. params is the decoded JSON object as a map.
	Execute(ctx context.Context, name string, params map[string]any) (any, error)
}

// Compile-time check: Registry satisfies ToolExecutor.
var _ ToolExecutor = (*Registry)(nil)

// DecodeParams is a small helper for callers that hold raw JSON
// bytes and want to invoke Execute without re-implementing the
// nil-vs-empty dance. It returns an empty (non-nil) map on empty
// input so downstream code can read keys unconditionally.
func DecodeParams(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return map[string]any{}, nil
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("tools: decode params: %w", err)
	}
	return out, nil
}
