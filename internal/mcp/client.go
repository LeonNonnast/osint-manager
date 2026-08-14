// Package mcp wraps github.com/mark3labs/mcp-go to provide a
// local-process MCP client that registers discovered tools in the
// tools.Registry.
//
// The v1 transport is StdIO only. SSE is left for a later release.
//
// Configuration is read from a YAML or JSON file. An empty path
// (the default) means "no MCP servers, built-in tools only" and
// is not an error.
//
// Lifecycle:
//
//  1. LoadConfig(path) parses the config file. Invalid YAML or
//     missing required fields return a structured error.
//  2. Client.Connect(ctx, cfg) launches the subprocess for every
//     server in the config, performs the MCP initialize handshake,
//     and lists the tools. The returned Client holds open stdio
//     pipes; callers MUST call Close when done.
//  3. Client.Tools returns the discovered tools. Each tool is
//     wrapped in a transport.tool that implements tools.Tool so
//     it can be Register()'d into the agent loop's registry.
//
// The Client is safe for concurrent use after Connect returns; the
// underlying mark3labs/mcp-go client handles serialisation on its
// own JSON-RPC connection.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"gopkg.in/yaml.v3"

	"github.com/leonnonnast/osint-case-manager/internal/tools"
)

// ServerConfig describes a single MCP server. The fields map 1:1
// to the YAML/JSON shape so users can write the config by hand.
type ServerConfig struct {
	// Name is a stable, human-friendly identifier. It is used for
	// log messages and for conflict resolution when two servers
	// offer the same tool name (see Client.Connect for the
	// exact policy).
	Name string `json:"name" yaml:"name"`

	// Command is the executable to launch. Required.
	Command string `json:"command" yaml:"command"`

	// Args are passed verbatim to the command.
	Args []string `json:"args,omitempty" yaml:"args,omitempty"`

	// Env is appended to the inherited process environment. Each
	// entry is "KEY=VALUE". Entries are split on the first '='.
	Env []string `json:"env,omitempty" yaml:"env,omitempty"`
}

// FileConfig is the top-level shape of the MCP config file. The
// file is a YAML or JSON document with a single "servers" array.
//
// Example (YAML):
//
//	servers:
//	  - name: fetch
//	    command: mcp-server-fetch
//	    args: ["--transport", "stdio"]
//	    env:
//	      - LOG_LEVEL=info
type FileConfig struct {
	Servers []ServerConfig `json:"servers" yaml:"servers"`
}

// ErrInvalidConfig is wrapped by every LoadConfig failure so
// callers can branch on errors.Is without parsing the message.
var ErrInvalidConfig = errors.New("mcp: invalid config")

// LoadConfig reads, parses, and validates a config file. The
// format is inferred from the extension: .yaml/.yml → YAML,
// anything else → JSON. An empty path returns an empty FileConfig
// (and a nil error) so the default startup stays clean.
//
// The file's parent directory does not have to exist; LoadConfig
// only reads the file at path. Validation enforces that every
// server has a Name and a Command.
func LoadConfig(path string) (*FileConfig, error) {
	if path == "" {
		return &FileConfig{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: read %s: %v", ErrInvalidConfig, path, err)
	}
	cfg, err := parseConfig(data, detectFormat(path))
	if err != nil {
		return nil, fmt.Errorf("%w: parse %s: %v", ErrInvalidConfig, path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidConfig, err)
	}
	return cfg, nil
}

// detectFormat picks YAML for .yaml/.yml, JSON otherwise. The
// detection is intentionally simple: the file is small, the user
// is the one who picked the path, and ambiguous extensions are
// almost always a user error.
func detectFormat(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return "yaml"
	default:
		return "json"
	}
}

// parseConfig decodes data in format ("yaml" or "json") into a
// FileConfig. YAML is delegated to gopkg.in/yaml.v3; JSON to
// encoding/json. The split lets callers write whichever format
// they prefer without picking the right tag.
func parseConfig(data []byte, format string) (*FileConfig, error) {
	switch format {
	case "yaml":
		var cfg FileConfig
		if err := yaml.Unmarshal(data, &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	default:
		var cfg FileConfig
		if err := json.Unmarshal(data, &cfg); err != nil {
			return nil, err
		}
		return &cfg, nil
	}
}

// Validate enforces the minimal structural rules: each server
// has a non-empty Name and Command; Names are unique.
func (c *FileConfig) Validate() error {
	if c == nil {
		return errors.New("nil config")
	}
	seen := make(map[string]struct{}, len(c.Servers))
	for i := range c.Servers {
		s := &c.Servers[i]
		if s.Name == "" {
			return fmt.Errorf("server #%d: name is required", i)
		}
		if s.Command == "" {
			return fmt.Errorf("server %q: command is required", s.Name)
		}
		if _, dup := seen[s.Name]; dup {
			return fmt.Errorf("duplicate server name %q", s.Name)
		}
		seen[s.Name] = struct{}{}
	}
	return nil
}

// Client owns the active connections to one or more MCP servers.
// It is constructed by Connect and is safe for concurrent use.
type Client struct {
	mu     sync.Mutex
	conns  []*serverConn
	closed bool
}

// serverConn is the per-server state.
type serverConn struct {
	cfg    ServerConfig
	cli    *mcpclient.Client
	discov []tools.Metadata
}

// Connect launches every server in cfg in order and returns a
// Client that owns the resulting subprocesses. The context is
// used for the MCP initialize handshake; a deadline shorter than
// the slowest server's startup will surface as a wrapped error.
//
// If a server fails to start or its handshake fails, Connect
// returns the error after closing every previously-started
// connection. Partial-startup is never returned as a usable
// Client; the caller can either fix the config and retry, or
// skip the failing server via the policy in place at the
// orchestrator layer.
func Connect(ctx context.Context, cfg *FileConfig) (*Client, error) {
	if cfg == nil {
		cfg = &FileConfig{}
	}
	c := &Client{}
	for i := range cfg.Servers {
		s := &cfg.Servers[i]
		conn, err := c.connectOne(ctx, s)
		if err != nil {
			_ = c.Close()
			return nil, fmt.Errorf("mcp: connect %s: %w", s.Name, err)
		}
		c.conns = append(c.conns, conn)
	}
	return c, nil
}

// connectOne launches a single MCP server and performs the
// initialize + tools/list handshake. The returned serverConn
// captures the wire-level client and the discovered tool
// metadata so the caller can wrap each tool later.
func (c *Client) connectOne(ctx context.Context, cfg *ServerConfig) (*serverConn, error) {
	if cfg.Command == "" {
		return nil, fmt.Errorf("%w: empty command", ErrInvalidConfig)
	}

	cli, err := mcpclient.NewStdioMCPClient(cfg.Command, cfg.Env, cfg.Args...)
	if err != nil {
		return nil, fmt.Errorf("spawn %s: %w", cfg.Command, err)
	}

	initReq := mcp.InitializeRequest{}
	initReq.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initReq.Params.ClientInfo = mcp.Implementation{
		Name:    "osint-case-manager",
		Version: "0.1.0",
	}
	if _, err := cli.Initialize(ctx, initReq); err != nil {
		_ = cli.Close()
		return nil, fmt.Errorf("initialize: %w", err)
	}

	listReq := mcp.ListToolsRequest{}
	listResult, err := cli.ListTools(ctx, listReq)
	if err != nil {
		_ = cli.Close()
		return nil, fmt.Errorf("list tools: %w", err)
	}

	conn := &serverConn{cfg: *cfg, cli: cli}
	for _, t := range listResult.Tools {
		schema := string(t.RawInputSchema)
		if schema == "" {
			// Fall back to the structured schema so callers
			// always have something to render.
			b, _ := json.Marshal(t.InputSchema)
			schema = string(b)
		}
		conn.discov = append(conn.discov, tools.Metadata{
			Name:        t.Name,
			Description: t.Description,
			Schema:      schema,
			Source:      "mcp:" + cfg.Name,
		})
	}
	return conn, nil
}

// DiscoveredTools returns the metadata for every tool the
// connected servers reported. The slice order is stable across
// calls (server order, then tool discovery order).
func (c *Client) DiscoveredTools() []tools.Metadata {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []tools.Metadata
	for _, conn := range c.conns {
		out = append(out, conn.discov...)
	}
	return out
}

// RegisterTools wraps every discovered tool in a transport.tool
// and registers it in reg. Conflicts (a tool name already in the
// registry or offered by a previously-processed server) are
// resolved first-wins; the duplicate is logged via a returned
// slice so the caller can surface it in startup output.
//
// The returned error is non-nil only for failures unrelated to
// name conflicts (e.g. nil registry, nil tool, schema error).
func (c *Client) RegisterTools(reg *tools.Registry) (skipped []string, err error) {
	if reg == nil {
		return nil, errors.New("mcp: nil registry")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, conn := range c.conns {
		for _, m := range conn.discov {
			if reg.Has(m.Name) {
				skipped = append(skipped, fmt.Sprintf("%s (from %s)", m.Name, conn.cfg.Name))
				continue
			}
			tool := &remoteTool{client: conn.cli, meta: m, serverName: conn.cfg.Name}
			if rerr := reg.Register(tool); rerr != nil {
				skipped = append(skipped, fmt.Sprintf("%s (from %s): %v", m.Name, conn.cfg.Name, rerr))
				continue
			}
		}
	}
	return skipped, nil
}

// Close shuts down every connected server. It is safe to call
// multiple times; subsequent calls are no-ops.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	var firstErr error
	for _, conn := range c.conns {
		if err := conn.cli.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	c.conns = nil
	return firstErr
}

// Servers returns the list of server names that were successfully
// connected, in the order they appear in the config.
func (c *Client) Servers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.conns))
	for _, conn := range c.conns {
		out = append(out, conn.cfg.Name)
	}
	return out
}

// remoteTool wraps a single tool advertised by an MCP server. It
// implements tools.Tool so the agent loop treats it indistinguishably
// from a built-in.
type remoteTool struct {
	client     *mcpclient.Client
	meta       tools.Metadata
	serverName string
}

// Name implements tools.Tool.
func (t *remoteTool) Name() string { return t.meta.Name }

// Description implements tools.Tool.
func (t *remoteTool) Description() string { return t.meta.Description }

// Schema implements tools.Tool.
func (t *remoteTool) Schema() string { return t.meta.Schema }

// Source implements tools.Tool. The value is "mcp:<server-name>"
// so the audit log can attribute calls to a specific server.
func (t *remoteTool) Source() string { return t.meta.Source }

// CostPerCallCents implements tools.Tool. The MCP layer has no
// pricing signal in v1; a future issue can plumb a pricing map.
func (t *remoteTool) CostPerCallCents() int64 { return 0 }

// Execute implements tools.Tool. The params map is passed verbatim
// as the MCP request arguments. Results are flattened to a
// JSON-marshalable structure: the textual content blocks are
// concatenated into a single string under "content" and the
// structured content (if any) is exposed under "structured".
func (t *remoteTool) Execute(ctx context.Context, params map[string]any) (any, error) {
	req := mcp.CallToolRequest{}
	req.Params.Name = t.meta.Name
	req.Params.Arguments = params

	result, err := t.client.CallTool(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("mcp: call %s: %w", t.meta.Name, err)
	}
	if result == nil {
		return nil, fmt.Errorf("mcp: call %s: empty result", t.meta.Name)
	}
	if result.IsError {
		// Surface the textual error content as the Go error so
		// the agent loop can render it.
		text := flattenTextContent(result.Content)
		if text == "" {
			text = "tool returned isError=true"
		}
		return nil, fmt.Errorf("mcp: tool error: %s", text)
	}

	out := map[string]any{}
	if text := flattenTextContent(result.Content); text != "" {
		out["content"] = text
	}
	if result.StructuredContent != nil {
		out["structured"] = result.StructuredContent
	}
	if len(out) == 0 {
		out["content"] = ""
	}
	out["server"] = t.serverName
	return out, nil
}

// flattenTextContent concatenates the textual blocks of a
// CallToolResult. Non-text blocks (image, audio, embedded
// resources) are ignored in v1; the agent loop only needs the
// human-readable content for the LLM prompt.
func flattenTextContent(content []mcp.Content) string {
	var sb strings.Builder
	for _, c := range content {
		tc, ok := c.(mcp.TextContent)
		if !ok {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(tc.Text)
	}
	return sb.String()
}
