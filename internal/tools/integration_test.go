// Package tools_test: integration tests for the built-in tools.
//
// These tests exercise the real upstream behaviour (WHOIS against
// a whois server, DNS against the system resolver). They are
// skipped by default; set TOOLS_INTEGRATION=1 to enable. They
// exist so the smoke set in CI can stay offline while the
// developer can verify a fresh build with one command.
package tools_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/tools/dns"
	"github.com/leonnonnast/osint-case-manager/internal/tools/whois"
)

func integrationEnabled() bool {
	return os.Getenv("TOOLS_INTEGRATION") == "1"
}

// TestIntegrationWHOISExampleCom queries a real WHOIS server and
// confirms the tool returns a non-empty, JSON-marshalable result.
func TestIntegrationWHOISExampleCom(t *testing.T) {
	if !integrationEnabled() {
		t.Skip("set TOOLS_INTEGRATION=1 to run live WHOIS tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tool := whois.New()
	out, err := tool.Execute(ctx, map[string]any{"domain": "example.com"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("Execute result not a map: %T", out)
	}
	text, _ := m["raw_text"].(string)
	if text == "" {
		t.Errorf("raw_text is empty")
	}
	// Round-trip through JSON to prove the result is marshallable.
	b, err := json.Marshal(out)
	if err != nil {
		t.Errorf("result not JSON-marshallable: %v", err)
	}
	if !strings.Contains(string(b), "example.com") {
		t.Errorf("marshalled result missing domain: %s", b)
	}
}

// TestIntegrationDNSExampleCom queries A-records for example.com
// against the system resolver and expects at least one record.
func TestIntegrationDNSExampleCom(t *testing.T) {
	if !integrationEnabled() {
		t.Skip("set TOOLS_INTEGRATION=1 to run live DNS tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	tool := dns.New()
	out, err := tool.Execute(ctx, map[string]any{
		"domain": "example.com",
		"type":   "A",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("Execute result not a map: %T", out)
	}
	recs, _ := m["records"].([]dns.Record)
	if len(recs) == 0 {
		t.Errorf("expected at least one A-record, got none: %+v", m)
	}
}
