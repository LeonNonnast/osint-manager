// MCP / OSINT tool types (NON-37).
//
// These structs describe the tool layer that the agent loop discovers
// at startup. They are kept in pkg/models because they are the
// canonical, store-agnostic representation of the entities; the
// SQLite-specific persistence lives in internal/store/sqlite.
package models

import "time"

// ToolSource discriminates whether a tool is built into the binary
// or comes from an external MCP server. The agent loop uses this to
// route cost tracking and audit log entries.
type ToolSource string

const (
	// ToolSourceBuiltIn is a Go-implemented tool shipped with the
	// binary (e.g. the WHOIS and DNS lookup tools).
	ToolSourceBuiltIn ToolSource = "builtin"
	// ToolSourceMCP is a tool discovered from a configured MCP server
	// (StdIO transport in v1).
	ToolSourceMCP ToolSource = "mcp"
)

// Tool describes a callable capability available to the agent. The
// schema is the JSON Schema string the agent loop will hand to the
// LLM when prompting for tool use. The registry holds the live
// instance; this struct is the persistent metadata.
type Tool struct {
	Name             string     `json:"name" db:"name"`
	Description      string     `json:"description" db:"description"`
	Schema           string     `json:"schema" db:"schema"`
	Source           ToolSource `json:"source" db:"source"`
	CostPerCallCents int64      `json:"cost_per_call_cents" db:"cost_per_call_cents"`
}

// ToolCall records a single invocation of a tool. The audit proxy
// (NON-38) will write to this table; the agent loop in NON-34 will
// read it for cost enforcement. CostCents and DurationMs are
// captured at execution time so cost-limit checks can sum the
// historical spend for a case.
type ToolCall struct {
	ID         string    `json:"id" db:"id"`
	CaseID     string    `json:"case_id" db:"case_id"`
	ToolName   string    `json:"tool_name" db:"tool_name"`
	Params     string    `json:"params" db:"params"`
	Result     string    `json:"result" db:"result"`
	CostCents  int64     `json:"cost_cents" db:"cost_cents"`
	DurationMs int64     `json:"duration_ms" db:"duration_ms"`
	CreatedAt  time.Time `json:"created_at" db:"created_at"`
}

// Secret is a name/value pair stored encrypted at rest. The
// EncryptedValue is a self-describing ciphertext blob that includes
// the AES-GCM nonce; implementations store and read it as a BLOB.
// The store never returns the raw ciphertext to callers; Get returns
// the decrypted plaintext or an error.
type Secret struct {
	Name           string    `json:"name" db:"name"`
	EncryptedValue []byte    `json:"-" db:"encrypted_value"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time `json:"updated_at" db:"updated_at"`
}
