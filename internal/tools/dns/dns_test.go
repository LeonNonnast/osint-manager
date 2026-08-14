package dns_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/tools/dns"
)

// fakeResolver satisfies the Resolver interface for tests.
type fakeResolver struct {
	lookupHost  func(ctx context.Context, name string) ([]string, error)
	lookupCNAME func(ctx context.Context, name string) (string, error)
	lookupMX    func(ctx context.Context, name string) ([]*net.MX, error)
	lookupNS    func(ctx context.Context, name string) ([]*net.NS, error)
	lookupTXT   func(ctx context.Context, name string) ([]string, error)
	lookupIP    func(ctx context.Context, network, host string) ([]net.IP, error)
}

func (f *fakeResolver) LookupHost(ctx context.Context, name string) ([]string, error) {
	if f.lookupHost != nil {
		return f.lookupHost(ctx, name)
	}
	return nil, nil
}
func (f *fakeResolver) LookupCNAME(ctx context.Context, name string) (string, error) {
	if f.lookupCNAME != nil {
		return f.lookupCNAME(ctx, name)
	}
	return "", nil
}
func (f *fakeResolver) LookupMX(ctx context.Context, name string) ([]*net.MX, error) {
	if f.lookupMX != nil {
		return f.lookupMX(ctx, name)
	}
	return nil, nil
}
func (f *fakeResolver) LookupNS(ctx context.Context, name string) ([]*net.NS, error) {
	if f.lookupNS != nil {
		return f.lookupNS(ctx, name)
	}
	return nil, nil
}
func (f *fakeResolver) LookupTXT(ctx context.Context, name string) ([]string, error) {
	if f.lookupTXT != nil {
		return f.lookupTXT(ctx, name)
	}
	return nil, nil
}
func (f *fakeResolver) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	if f.lookupIP != nil {
		return f.lookupIP(ctx, network, host)
	}
	return nil, nil
}

func TestNewToolDefaults(t *testing.T) {
	tool := dns.New()
	if tool.Name() != dns.ToolName {
		t.Errorf("Name() = %q, want %q", tool.Name(), dns.ToolName)
	}
	if tool.Description() == "" {
		t.Errorf("Description() is empty")
	}
	if tool.CostPerCallCents() != 0 {
		t.Errorf("CostPerCallCents() = %d, want 0", tool.CostPerCallCents())
	}
}

func TestSchemaIsValidJSON(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(dns.Schema), &v); err != nil {
		t.Fatalf("Schema not valid JSON: %v", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("Schema is not an object: %T", v)
	}
	props, ok := m["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties missing: %+v", m)
	}
	if _, ok := props["domain"]; !ok {
		t.Errorf("domain property missing")
	}
	if _, ok := props["type"]; !ok {
		t.Errorf("type property missing")
	}
}

func TestExecuteARecord(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			if network != "ip4" {
				t.Errorf("expected ip4 lookup, got %q", network)
			}
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("not a map: %T", out)
	}
	recs, _ := m["records"].([]dns.Record)
	if len(recs) != 1 || recs[0].Value != "93.184.216.34" {
		t.Errorf("records = %+v, want one A record 93.184.216.34", m["records"])
	}
}

func TestExecuteCNAME(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupCNAME: func(ctx context.Context, name string) (string, error) {
			return "example.com.", nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{
		"domain": "www.example.com",
		"type":   "CNAME",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	m := out.(map[string]any)
	recs := m["records"].([]dns.Record)
	if len(recs) != 1 || recs[0].Value != "example.com" {
		t.Errorf("CNAME = %+v, want example.com (no trailing dot)", recs)
	}
}

func TestExecuteMX(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupMX: func(ctx context.Context, name string) ([]*net.MX, error) {
			return []*net.MX{
				{Host: "mail1.example.com.", Pref: 10},
				{Host: "mail2.example.com.", Pref: 20},
			}, nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "MX",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	recs := out.(map[string]any)["records"].([]dns.Record)
	if len(recs) != 2 {
		t.Fatalf("MX records len = %d, want 2", len(recs))
	}
	if recs[0].Value != "10 mail1.example.com" {
		t.Errorf("MX[0] = %q, want %q", recs[0].Value, "10 mail1.example.com")
	}
}

func TestExecuteNS(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupNS: func(ctx context.Context, name string) ([]*net.NS, error) {
			return []*net.NS{{Host: "ns1.example.com."}, {Host: "ns2.example.com."}}, nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "NS",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	recs := out.(map[string]any)["records"].([]dns.Record)
	if len(recs) != 2 {
		t.Errorf("NS records len = %d, want 2", len(recs))
	}
}

func TestExecuteTXT(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupTXT: func(ctx context.Context, name string) ([]string, error) {
			return []string{"v=spf1 -all"}, nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "TXT",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	recs := out.(map[string]any)["records"].([]dns.Record)
	if len(recs) != 1 || recs[0].Value != "v=spf1 -all" {
		t.Errorf("TXT = %+v, want v=spf1 -all", recs)
	}
}

func TestExecuteAAAARecord(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("2606:2800:220:1:248:1893:25c8:1946")}, nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "AAAA",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	recs := out.(map[string]any)["records"].([]dns.Record)
	if len(recs) != 1 {
		t.Errorf("AAAA records len = %d, want 1", len(recs))
	}
}

func TestExecuteNXDOMAIN(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{"domain": "missing.example.com"})
	if !errors.Is(err, dns.ErrNXDOMAIN) {
		t.Errorf("want ErrNXDOMAIN, got %v", err)
	}
	m := out.(map[string]any)
	recs := m["records"].([]dns.Record)
	if len(recs) != 0 {
		t.Errorf("NXDOMAIN records = %+v, want empty", recs)
	}
}

func TestExecuteInvalidDomain(t *testing.T) {
	cases := []struct {
		name   string
		domain any
	}{
		{"missing", nil},
		{"empty", ""},
		{"single label", "localhost"},
		{"path traversal", "../etc/passwd"},
		{"non-string", 12345},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tool := dns.New().WithResolver(&fakeResolver{})
			params := map[string]any{}
			if c.domain != nil {
				params["domain"] = c.domain
			}
			_, err := tool.Execute(context.Background(), params)
			if !errors.Is(err, dns.ErrInvalidDomain) {
				t.Errorf("domain = %v: want ErrInvalidDomain, got %v", c.domain, err)
			}
		})
	}
}

func TestExecuteInvalidRecordType(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{})
	_, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "PTR",
	})
	if !errors.Is(err, dns.ErrInvalidRecordType) {
		t.Errorf("want ErrInvalidRecordType, got %v", err)
	}
}

func TestExecuteDefaultsToA(t *testing.T) {
	var sawNetwork string
	tool := dns.New().WithResolver(&fakeResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			sawNetwork = network
			return nil, nil
		},
	})
	if _, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if sawNetwork != "ip4" {
		t.Errorf("default type dispatched network = %q, want ip4", sawNetwork)
	}
}

func TestExecuteContextTimeout(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			<-time.After(2 * time.Second)
			return nil, nil
		},
	}).WithTimeout(50 * time.Millisecond)

	start := time.Now()
	_, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Execute returned no error despite timeout")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Execute did not return promptly: %v", elapsed)
	}
}

// Sanity: ensure no record contains a trailing dot. StripTrailingDot
// is part of the public contract; this test pins it.
func TestRecordsHaveNoTrailingDot(t *testing.T) {
	tool := dns.New().WithResolver(&fakeResolver{
		lookupCNAME: func(ctx context.Context, name string) (string, error) {
			return "alias.example.com.", nil
		},
	})
	out, _ := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"type":   "CNAME",
	})
	recs := out.(map[string]any)["records"].([]dns.Record)
	if strings.HasSuffix(recs[0].Value, ".") {
		t.Errorf("trailing dot not stripped: %q", recs[0].Value)
	}
}
