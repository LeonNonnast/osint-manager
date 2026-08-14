// Package tools_test: end-to-end smoke test that exercises the
// registry, the built-in tools, and the JSON round-trip in a
// single pass.
//
// The test is offline (no network) because both the WHOIS and DNS
// tools are exercised through their fake-client seams. The live
// integration tests live in integration_test.go.
package tools_test

import (
	"context"
	"encoding/json"
	"net"
	"testing"

	"github.com/leonnonnast/osint-case-manager/internal/tools"
	"github.com/leonnonnast/osint-case-manager/internal/tools/dns"
	"github.com/leonnonnast/osint-case-manager/internal/tools/whois"
)

// TestRegistryEndToEnd registers a fake-WHOIS and fake-DNS pair,
// then calls each through the registry and asserts the result is
// JSON-marshallable. This is the Tilo-mandated "Tool-Registry →
// Tool-Execute → valides JSON" integration test.
func TestRegistryEndToEnd(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	whoisTool := whois.New().WithClient(&fakeWHOISClient{
		text: "Domain Name: EXAMPLE.COM\nRegistrar: IANA\n",
	})
	dnsTool := dns.New().WithResolver(&fakeDNSResolver{
		lookupIP: func(ctx context.Context, network, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		},
	})

	reg := tools.NewRegistry()
	if err := reg.Register(whoisTool); err != nil {
		t.Fatalf("Register whois: %v", err)
	}
	if err := reg.Register(dnsTool); err != nil {
		t.Fatalf("Register dns: %v", err)
	}

	names := reg.Names()
	if len(names) != 2 || names[0] != "dns" || names[1] != "whois" {
		t.Errorf("Names() = %v, want [dns whois] (alphabetical)", names)
	}

	// WHOIS path.
	wOut, err := reg.Execute(ctx, "whois", map[string]any{"domain": "example.com"})
	if err != nil {
		t.Fatalf("Execute whois: %v", err)
	}
	if b, err := json.Marshal(wOut); err != nil || !json.Valid(b) {
		t.Errorf("whois output not valid JSON: %v / %s", err, b)
	}

	// DNS path.
	dOut, err := reg.Execute(ctx, "dns", map[string]any{"domain": "example.com", "type": "A"})
	if err != nil {
		t.Fatalf("Execute dns: %v", err)
	}
	if b, err := json.Marshal(dOut); err != nil || !json.Valid(b) {
		t.Errorf("dns output not valid JSON: %v / %s", err, b)
	}

	// Metadata is the persistent view exposed to the LLM.
	md := reg.Metadata()
	if len(md) != 2 {
		t.Errorf("Metadata len = %d, want 2", len(md))
	}
	for _, m := range md {
		if m.Schema == "" {
			t.Errorf("Metadata %q: Schema is empty", m.Name)
		}
	}
}

// fakeWHOISClient lives in this test file so it does not pollute
// the whois package's own test set.
type fakeWHOISClient struct {
	text string
}

func (f *fakeWHOISClient) Whois(domain string, servers ...string) (string, error) {
	return f.text, nil
}

// fakeDNSResolver is a minimal implementation of dns.Resolver used
// in this end-to-end test. The DNS package's own test file holds
// a fuller version, but duplicating here keeps the e2e test
// self-contained.
type fakeDNSResolver struct {
	lookupIP func(ctx context.Context, network, host string) ([]net.IP, error)
}

func (f *fakeDNSResolver) LookupHost(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakeDNSResolver) LookupCNAME(context.Context, string) (string, error)  { return "", nil }
func (f *fakeDNSResolver) LookupMX(context.Context, string) ([]*net.MX, error)  { return nil, nil }
func (f *fakeDNSResolver) LookupNS(context.Context, string) ([]*net.NS, error)  { return nil, nil }
func (f *fakeDNSResolver) LookupTXT(context.Context, string) ([]string, error)  { return nil, nil }
func (f *fakeDNSResolver) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	if f.lookupIP != nil {
		return f.lookupIP(ctx, network, host)
	}
	return nil, nil
}
