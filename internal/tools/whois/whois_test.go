package whois_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/tools/whois"
)

// fakeClient is a stand-in for *whois.Client. The real client
// performs TCP I/O against a whois.iana.org server, which is
// undesirable in a unit test.
type fakeClient struct {
	fn func(domain string, servers ...string) (string, error)
}

func (f *fakeClient) Whois(domain string, servers ...string) (string, error) {
	return f.fn(domain, servers...)
}

// Compile-time interface check: whois.Tool satisfies the contract
// the agent loop depends on (Name/Description/Schema/Source/
// CostPerCallCents/Execute). The shape is checked in
// internal/tools/registry_test.go's stubTool; here we just make
// sure the type itself can be exercised.
func TestNewToolDefaults(t *testing.T) {
	tool := whois.New()
	if tool.Name() != whois.ToolName {
		t.Errorf("Name() = %q, want %q", tool.Name(), whois.ToolName)
	}
	if tool.Description() == "" {
		t.Errorf("Description() is empty")
	}
	if tool.Schema() == "" {
		t.Errorf("Schema() is empty")
	}
	if tool.Source() != whois.Source {
		t.Errorf("Source() = %q, want %q", tool.Source(), whois.Source)
	}
	if tool.CostPerCallCents() != 0 {
		t.Errorf("CostPerCallCents() = %d, want 0", tool.CostPerCallCents())
	}
}

func TestSchemaIsValidJSON(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(whois.Schema), &v); err != nil {
		t.Fatalf("Schema is not valid JSON: %v", err)
	}
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("Schema is not a JSON object: %T", v)
	}
	if m["type"] != "object" {
		t.Errorf("Schema type = %v, want object", m["type"])
	}
}

func TestExecuteValidDomain(t *testing.T) {
	tool := whois.New().WithClient(&fakeClient{
		fn: func(domain string, servers ...string) (string, error) {
			if domain != "example.com" {
				t.Errorf("Whois called with %q, want example.com", domain)
			}
			return "Domain Name: EXAMPLE.COM\nRegistrar: IANA\n", nil
		},
	})
	out, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("result not a map: %T", out)
	}
	if m["domain"] != "example.com" {
		t.Errorf("domain = %v, want example.com", m["domain"])
	}
	text, _ := m["raw_text"].(string)
	if !strings.Contains(text, "EXAMPLE.COM") {
		t.Errorf("raw_text missing WHOIS body: %q", text)
	}
}

func TestExecuteServerOverride(t *testing.T) {
	tool := whois.New().WithClient(&fakeClient{
		fn: func(domain string, servers ...string) (string, error) {
			if len(servers) == 0 || servers[0] != "whois.example.test" {
				t.Errorf("servers = %v, want whois.example.test", servers)
			}
			return "OK\n", nil
		},
	})
	if _, err := tool.Execute(context.Background(), map[string]any{
		"domain": "example.com",
		"server": "whois.example.test",
	}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
}

func TestExecuteInvalidDomain(t *testing.T) {
	cases := []struct {
		name   string
		domain any
	}{
		{"missing", nil},
		{"empty", ""},
		{"whitespace", "   "},
		{"path traversal", "../etc/passwd"},
		{"slash", "a/b"},
		{"single label", "localhost"},
		{"non-string", 12345},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tool := whois.New().WithClient(&fakeClient{
				fn: func(string, ...string) (string, error) {
					return "", nil
				},
			})
			params := map[string]any{}
			if c.domain != nil {
				params["domain"] = c.domain
			}
			_, err := tool.Execute(context.Background(), params)
			if !errors.Is(err, whois.ErrInvalidDomain) {
				t.Errorf("domain = %v: want ErrInvalidDomain, got %v", c.domain, err)
			}
		})
	}
}

func TestExecuteClientError(t *testing.T) {
	custom := errors.New("network down")
	tool := whois.New().WithClient(&fakeClient{
		fn: func(string, ...string) (string, error) {
			return "", custom
		},
	})
	_, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"})
	if !errors.Is(err, custom) {
		t.Errorf("Execute: want %v, got %v", custom, err)
	}
}

func TestExecuteContextTimeout(t *testing.T) {
	// Simulate a slow server: the fake blocks until ctx is done.
	tool := whois.New().WithClient(&fakeClient{
		fn: func(domain string, servers ...string) (string, error) {
			<-time.After(2 * time.Second)
			return "late\n", nil
		},
	}).WithTimeout(50 * time.Millisecond)

	start := time.Now()
	_, err := tool.Execute(context.Background(), map[string]any{"domain": "example.com"})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("Execute returned no error despite timeout")
	}
	if elapsed > 500*time.Millisecond {
		t.Errorf("Execute did not return promptly on timeout: %v", elapsed)
	}
}

func TestExecuteContextAlreadyCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // pre-cancel
	tool := whois.New().WithClient(&fakeClient{
		fn: func(string, ...string) (string, error) {
			return "ok", nil
		},
	})
	_, err := tool.Execute(ctx, map[string]any{"domain": "example.com"})
	if err == nil {
		t.Errorf("expected error for pre-cancelled context")
	}
}
