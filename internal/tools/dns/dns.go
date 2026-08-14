// Package dns implements the built-in DNS lookup tool. It uses
// Go's stdlib net.Resolver, so the binary stays CGO-free.
//
// Supported record types (v1): A, AAAA, CNAME, MX, NS, TXT. The
// tool returns a JSON object with a stable shape regardless of
// record type, so the agent loop can iterate without branching:
//
//	{
//	  "domain":   "example.com",
//	  "type":     "A",
//	  "records":  [ {"value": "...", "ttl": 300}, ... ]
//	}
package dns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// ToolName is the canonical name used in the registry and in audit
// log entries. Keep it stable.
const ToolName = "dns"

// Source is the tools.ToolSource value reported by Source().
const Source = "dns-builtin"

// Schema is the JSON Schema for the tool's parameter object.
const Schema = `{
  "type": "object",
  "properties": {
    "domain": {
      "type": "string",
      "description": "Fully qualified domain name to look up (e.g. example.com). ASCII or punycode form."
    },
    "type": {
      "type": "string",
      "description": "Record type to look up.",
      "enum": ["A", "AAAA", "CNAME", "MX", "NS", "TXT"],
      "default": "A"
    }
  },
  "required": ["domain"],
  "additionalProperties": false
}`

// ErrInvalidDomain is returned for syntactically invalid input.
var ErrInvalidDomain = errors.New("dns: invalid domain")

// ErrInvalidRecordType is returned when the requested record type
// is not in the supported set.
var ErrInvalidRecordType = errors.New("dns: invalid record type")

// ErrNXDOMAIN is returned when the queried name does not exist.
// net.Resolver's Go-native lookup does not surface this directly;
// we map "no such host" and empty result sets to this sentinel
// so the agent loop can treat it as "no data" rather than an error.
var ErrNXDOMAIN = errors.New("dns: name does not exist")

// Record is the JSON shape for a single DNS record returned to the
// agent loop. The Value field is the textual representation of
// the record (an IP for A/AAAA, a target for CNAME, "preference
// host" for MX, "ns target" for NS, the raw string for TXT). TTL
// is best-effort; the Go stdlib does not always expose it.
type Record struct {
	Value string `json:"value"`
	TTL   uint32 `json:"ttl,omitempty"`
}

// Resolver is the small surface of net.Resolver the tool uses. It
// is exported so tests can inject a fake resolver without depending
// on the system DNS configuration.
type Resolver interface {
	LookupHost(ctx context.Context, name string) ([]string, error)
	LookupCNAME(ctx context.Context, name string) (string, error)
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
	LookupTXT(ctx context.Context, name string) ([]string, error)
	LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
}

// Tool is the built-in DNS lookup tool.
type Tool struct {
	resolver Resolver
	timeout  time.Duration
}

// New returns a Tool backed by the system resolver. Callers can
// override the resolver via WithResolver and the timeout via
// WithTimeout.
func New() *Tool {
	return &Tool{
		resolver: &net.Resolver{PreferGo: true},
		timeout:  10 * time.Second,
	}
}

// WithResolver replaces the upstream resolver. Useful for tests
// and for deployments that want to pin DNS to a custom server.
func (t *Tool) WithResolver(r Resolver) *Tool {
	t.resolver = r
	return t
}

// WithTimeout sets the per-call timeout. Zero or negative means
// "no extra timeout beyond the underlying resolver default".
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
	return "Look up DNS records for a domain. Supports A, AAAA, CNAME, MX, NS, and TXT."
}

// Schema implements tools.Tool.
func (t *Tool) Schema() string { return Schema }

// Source implements tools.Tool.
func (t *Tool) Source() string { return Source }

// CostPerCallCents implements tools.Tool. DNS lookups are free.
func (t *Tool) CostPerCallCents() int64 { return 0 }

// Execute implements tools.Tool. The "type" parameter defaults to
// "A" if absent.
func (t *Tool) Execute(ctx context.Context, params map[string]any) (any, error) {
	domain, err := readDomain(params)
	if err != nil {
		return nil, err
	}
	typ, err := readRecordType(params)
	if err != nil {
		return nil, err
	}

	callCtx := ctx
	if t.timeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, t.timeout)
		defer cancel()
	}

	// The Go stdlib resolver does not honour context cancellation
	// for every code path (e.g. cgo-free Lookups for some record
	// types). To make WithTimeout reliable, run the resolver call
	// in a goroutine and short-circuit on ctx.Done. The goroutine
	// leaks until the underlying resolver returns, bounded by the
	// resolver's own internal timeout.
	type result struct {
		records []Record
		err     error
	}
	done := make(chan result, 1)
	go func() {
		records, err := t.lookup(callCtx, domain, typ)
		done <- result{records: records, err: err}
	}()

	var records []Record
	select {
	case <-callCtx.Done():
		return nil, fmt.Errorf("dns: %w", callCtx.Err())
	case r := <-done:
		if r.err != nil {
			var dnsErr *net.DNSError
			if errors.As(r.err, &dnsErr) && dnsErr.IsNotFound {
				return map[string]any{
					"domain":  domain,
					"type":    typ,
					"records": []Record{},
				}, fmt.Errorf("%w: %s", ErrNXDOMAIN, domain)
			}
			return nil, fmt.Errorf("dns: lookup %s %s: %w", typ, domain, r.err)
		}
		records = r.records
	}

	return map[string]any{
		"domain":  domain,
		"type":    typ,
		"records": records,
	}, nil
}

// lookup dispatches to the right resolver method for typ.
func (t *Tool) lookup(ctx context.Context, domain, typ string) ([]Record, error) {
	switch typ {
	case "A":
		ips, err := t.resolver.LookupIP(ctx, "ip4", domain)
		if err != nil {
			return nil, err
		}
		return recordsFromIPs(ips), nil
	case "AAAA":
		ips, err := t.resolver.LookupIP(ctx, "ip6", domain)
		if err != nil {
			return nil, err
		}
		return recordsFromIPs(ips), nil
	case "CNAME":
		cname, err := t.resolver.LookupCNAME(ctx, domain)
		if err != nil {
			return nil, err
		}
		if cname == "" {
			return nil, nil
		}
		return []Record{{Value: strings.TrimSuffix(cname, ".")}}, nil
	case "MX":
		mxs, err := t.resolver.LookupMX(ctx, domain)
		if err != nil {
			return nil, err
		}
		out := make([]Record, 0, len(mxs))
		for _, m := range mxs {
			host := strings.TrimSuffix(m.Host, ".")
			out = append(out, Record{Value: fmt.Sprintf("%d %s", m.Pref, host)})
		}
		return out, nil
	case "NS":
		nss, err := t.resolver.LookupNS(ctx, domain)
		if err != nil {
			return nil, err
		}
		out := make([]Record, 0, len(nss))
		for _, n := range nss {
			out = append(out, Record{Value: strings.TrimSuffix(n.Host, ".")})
		}
		return out, nil
	case "TXT":
		txs, err := t.resolver.LookupTXT(ctx, domain)
		if err != nil {
			return nil, err
		}
		out := make([]Record, 0, len(txs))
		for _, s := range txs {
			out = append(out, Record{Value: s})
		}
		return out, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrInvalidRecordType, typ)
}

// recordsFromIPs turns a slice of net.IP into the JSON Record
// shape, filtering out empty entries.
func recordsFromIPs(ips []net.IP) []Record {
	out := make([]Record, 0, len(ips))
	for _, ip := range ips {
		if ip == nil {
			continue
		}
		out = append(out, Record{Value: ip.String()})
	}
	return out
}

// readDomain extracts and validates the domain parameter.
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

// readRecordType extracts the optional record type, defaulting
// to "A". The value is upper-cased to make the public API case
// insensitive.
func readRecordType(params map[string]any) (string, error) {
	raw, ok := params["type"]
	if !ok {
		return "A", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", fmt.Errorf("%w: type must be a string, got %T", ErrInvalidRecordType, raw)
	}
	s = strings.ToUpper(strings.TrimSpace(s))
	switch s {
	case "A", "AAAA", "CNAME", "MX", "NS", "TXT":
		return s, nil
	}
	return "", fmt.Errorf("%w: %s", ErrInvalidRecordType, s)
}

// domainLabelRe permits the ASCII characters that are legal in
// domain labels. Internationalised names must be supplied in
// punycode form.
var domainLabelRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// isPlausibleDomain is the same conservative check used by the
// WHOIS tool. Kept duplicated (rather than imported across
// packages) because the two tools have no other shared surface
// and a shared helper would create an import cycle risk.
func isPlausibleDomain(s string) bool {
	if len(s) == 0 || len(s) > 253 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	if strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return false
	}
	labels := strings.Split(s, ".")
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
