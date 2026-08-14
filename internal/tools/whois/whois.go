// Package whois implements the built-in WHOIS lookup tool. It wraps
// github.com/likexian/whois, a pure-Go WHOIS client, and exposes it
// through the tools.Tool interface so the agent loop can invoke it
// without an MCP server round-trip.
//
// The tool returns the raw WHOIS response as a JSON object with two
// fields:
//
//	{
//	  "domain":   "example.com",
//	  "raw_text": "...full WHOIS response..."
//	}
//
// The raw text is the canonical, auditable result; downstream
// parsing (registrar, dates, status codes) is a presentation
// concern.
package whois

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/likexian/whois"
)

// ToolName is the canonical name used in the registry, in the
// tool_scope whitelist, and in audit log entries. Keep it stable.
const ToolName = "whois"

// Source is the tools.ToolSource value reported by Source().
const Source = "whois-builtin"

// Schema is the JSON Schema for the tool's parameter object. It is
// kept as a constant so callers can render it in prompts and the
// agent loop can validate inputs against the same source.
const Schema = `{
  "type": "object",
  "properties": {
    "domain": {
      "type": "string",
      "description": "Fully qualified domain name to look up (e.g. example.com). ASCII or punycode form."
    },
    "server": {
      "type": "string",
      "description": "Optional WHOIS server override (host[:port]). If omitted, the library chooses one based on the TLD."
    }
  },
  "required": ["domain"],
  "additionalProperties": false
}`

// ErrInvalidDomain is returned for syntactically invalid input.
var ErrInvalidDomain = errors.New("whois: invalid domain")

// Tool is the built-in WHOIS tool.
type Tool struct {
	// client is the upstream WHOIS client. Tests substitute a
	// fake via WithClient; production code uses the library's
	// default client.
	client Client
	// timeout is the per-call timeout. It is enforced via context
	// in Execute, but the underlying client's own timeout acts as
	// a backstop in case a context is missing.
	timeout time.Duration
}

// Client is the small surface of *whois.Client that the tool
// actually uses. It exists so tests can inject a fake without
// pulling in a network or depending on the library's internals.
type Client interface {
	Whois(domain string, servers ...string) (string, error)
}

// New returns a Tool that uses the library's default client and
// a 30-second timeout. Callers can override either via WithClient /
// WithTimeout.
func New() *Tool {
	return &Tool{
		client:  whois.NewClient(),
		timeout: 30 * time.Second,
	}
}

// WithClient replaces the WHOIS client. Returns the receiver for
// chaining.
func (t *Tool) WithClient(c Client) *Tool {
	t.client = c
	return t
}

// WithTimeout sets the per-call timeout. Zero or negative means
// "no extra timeout beyond the underlying client default".
func (t *Tool) WithTimeout(d time.Duration) *Tool {
	if d > 0 {
		t.timeout = d
	}
	return t
}

// Name implements tools.Tool.
func (t *Tool) Name() string { return ToolName }

// Description implements tools.Tool.
func (t *Tool) Description() string {
	return "Look up WHOIS registration information for a domain name. Returns the raw WHOIS response text."
}

// Schema implements tools.Tool.
func (t *Tool) Schema() string { return Schema }

// Source implements tools.Tool.
func (t *Tool) Source() string { return Source }

// CostPerCallCents implements tools.Tool. WHOIS is free in v1.
func (t *Tool) CostPerCallCents() int64 { return 0 }

// Execute implements tools.Tool. params must contain a non-empty
// "domain" string. An optional "server" string overrides the
// upstream server chosen by the library.
func (t *Tool) Execute(ctx context.Context, params map[string]any) (any, error) {
	domain, err := readDomain(params)
	if err != nil {
		return nil, err
	}
	server := readServer(params)

	// Apply the per-call timeout on top of the caller's context.
	callCtx := ctx
	if t.timeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, t.timeout)
		defer cancel()
	}

	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		// The library's Whois call is blocking; run it in a
		// goroutine so the context can short-circuit it.
		//
		// Note: the library does not honour ctx directly, so on
		// timeout the goroutine leaks until the underlying TCP
		// connection fails on its own. The leak is bounded by
		// the library's internal timeout (default 30s) and the
		// number of in-flight calls.
		text, err := t.client.Whois(domain, server)
		done <- result{text: text, err: err}
	}()

	select {
	case <-callCtx.Done():
		return nil, fmt.Errorf("whois: %w", callCtx.Err())
	case r := <-done:
		if r.err != nil {
			return nil, fmt.Errorf("whois: %w", r.err)
		}
		return map[string]any{
			"domain":   domain,
			"raw_text": strings.TrimSpace(r.text),
		}, nil
	}
}

// readDomain extracts and validates the domain parameter. It is
// intentionally conservative: the WHOIS library is a network
// endpoint, so a malformed input is rejected before any traffic
// is generated.
func readDomain(params map[string]any) (string, error) {
	raw, ok := params["domain"]
	if !ok {
		return "", fmt.Errorf("%w: domain is required", ErrInvalidDomain)
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: domain must be a string, got %T", ErrInvalidDomain, raw)
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("%w: domain must not be empty", ErrInvalidDomain)
	}
	if !isPlausibleDomain(s) {
		return "", fmt.Errorf("%w: %q", ErrInvalidDomain, s)
	}
	return strings.Trim(s, "."), nil
}

// readServer extracts the optional server override.
func readServer(params map[string]any) string {
	raw, ok := params["server"]
	if !ok {
		return ""
	}
	s, _ := raw.(string)
	return strings.TrimSpace(s)
}

// domainLabelRe permits the ASCII characters that are legal in
// domain labels. Internationalised names must be supplied in
// punycode form.
var domainLabelRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// isPlausibleDomain rejects obvious garbage (whitespace, control
// characters, single tokens) and any label that violates RFC 1035
// length and charset rules. It is intentionally permissive — it
// does not check whether the TLD is real, since TLDs are added
// over time and the WHOIS server will surface a real "not found"
// for unknown names.
func isPlausibleDomain(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	// No path traversal, no scheme.
	if strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return false
	}
	host := s
	if strings.HasPrefix(s, "[") && strings.Contains(s, "]:") {
		// Looks like an IPv6 literal; let the WHOIS library's
		// ASN path decide.
		return true
	}
	// Strip a port if present (host:port form).
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if !domainLabelRe.MatchString(label) {
			return false
		}
	}
	return true
}
