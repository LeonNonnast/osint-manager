package tools_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/leonnonnast/osint-case-manager/internal/tools"
)

// stubTool is a minimal Tool implementation for registry tests.
type stubTool struct {
	name        string
	description string
	schema      string
	source      string
	cost        int64
	fn          func(ctx context.Context, params map[string]any) (any, error)
}

func (s *stubTool) Name() string            { return s.name }
func (s *stubTool) Description() string     { return s.description }
func (s *stubTool) Schema() string          { return s.schema }
func (s *stubTool) Source() string          { return s.source }
func (s *stubTool) CostPerCallCents() int64 { return s.cost }
func (s *stubTool) Execute(ctx context.Context, params map[string]any) (any, error) {
	if s.fn != nil {
		return s.fn(ctx, params)
	}
	return params, nil
}

func newStub(name string) *stubTool {
	return &stubTool{
		name:        name,
		description: "stub " + name,
		schema:      `{"type":"object"}`,
		source:      "stub",
	}
}

func TestRegistryRegisterGet(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	tool := newStub("foo")
	if err := r.Register(tool); err != nil {
		t.Fatalf("Register: %v", err)
	}
	got, err := r.Get("foo")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != tool {
		t.Errorf("Get returned a different instance than Register received")
	}
}

func TestRegistryGetNotFound(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	_, err := r.Get("nope")
	if !errors.Is(err, tools.ErrToolNotFound) {
		t.Errorf("want ErrToolNotFound, got %v", err)
	}
}

func TestRegistryRejectsDuplicate(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	if err := r.Register(newStub("dup")); err != nil {
		t.Fatalf("first Register: %v", err)
	}
	if err := r.Register(newStub("dup")); !errors.Is(err, tools.ErrToolExists) {
		t.Errorf("duplicate: want ErrToolExists, got %v", err)
	}
}

func TestRegistryRejectsNil(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	if err := r.Register(nil); !errors.Is(err, tools.ErrNilTool) {
		t.Errorf("nil: want ErrNilTool, got %v", err)
	}
}

func TestRegistryRejectsEmptyName(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	tool := newStub("")
	if err := r.Register(tool); err == nil {
		t.Errorf("empty name: want error, got nil")
	}
}

func TestRegistryHas(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	if r.Has("foo") {
		t.Errorf("Has on empty: want false, got true")
	}
	if err := r.Register(newStub("foo")); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !r.Has("foo") {
		t.Errorf("Has after register: want true, got false")
	}
}

func TestRegistryListAndNames(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	for _, n := range []string{"b", "a", "c"} {
		if err := r.Register(newStub(n)); err != nil {
			t.Fatalf("Register %s: %v", n, err)
		}
	}
	tools := r.List()
	if len(tools) != 3 {
		t.Fatalf("List len = %d, want 3", len(tools))
	}
	for i, want := range []string{"a", "b", "c"} {
		if tools[i].Name() != want {
			t.Errorf("List[%d] = %q, want %q", i, tools[i].Name(), want)
		}
	}
	names := r.Names()
	for i, want := range []string{"a", "b", "c"} {
		if names[i] != want {
			t.Errorf("Names[%d] = %q, want %q", i, names[i], want)
		}
	}
}

func TestRegistryMetadata(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	_ = r.Register(&stubTool{
		name:        "alpha",
		description: "first",
		schema:      `{"type":"object"}`,
		source:      "stub",
		cost:        42,
	})
	md := r.Metadata()
	if len(md) != 1 {
		t.Fatalf("Metadata len = %d, want 1", len(md))
	}
	if md[0].Name != "alpha" || md[0].CostPerCallCents != 42 {
		t.Errorf("Metadata = %+v, want name=alpha cost=42", md[0])
	}
}

func TestRegistryExecute(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	var seen map[string]any
	_ = r.Register(&stubTool{
		name: "echo",
		fn: func(ctx context.Context, params map[string]any) (any, error) {
			seen = params
			return map[string]any{"ok": true, "echo": params["x"]}, nil
		},
	})
	out, err := r.Execute(context.Background(), "echo", map[string]any{"x": 7})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if v, ok := seen["x"].(int); !ok || v != 7 {
		t.Errorf("seen x = %v (%T), want int(7)", seen["x"], seen["x"])
	}
	m, _ := out.(map[string]any)
	if m["ok"] != true {
		t.Errorf("Execute result missing ok=true: %+v", out)
	}
}

func TestRegistryExecuteUnknown(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	_, err := r.Execute(context.Background(), "missing", nil)
	if !errors.Is(err, tools.ErrToolNotFound) {
		t.Errorf("unknown: want ErrToolNotFound, got %v", err)
	}
}

func TestRegistryConcurrent(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	const workers = 8
	const writes = 50

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < writes; i++ {
				name := "w" + string(rune('A'+worker)) + "_" + string(rune('a'+i))
				_ = r.Register(newStub(name))
				_, _ = r.Get(name)
				_ = r.List()
			}
		}(w)
	}
	wg.Wait()
}

// TestToolExecutorSeal is the compile-time assertion that Registry
// satisfies the ToolExecutor interface. NON-38 will introduce an
// AuditProxy that also satisfies the same interface; this test
// guarantees the seam stays visible.
func TestToolExecutorSeal(t *testing.T) {
	t.Parallel()
	var _ tools.ToolExecutor = tools.NewRegistry()
}

func TestDecodeParams(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want map[string]any
	}{
		{``, map[string]any{}},
		{`{"x": 1}`, map[string]any{"x": float64(1)}},
		{`null`, map[string]any{}},
	}
	for _, c := range cases {
		got, err := tools.DecodeParams(json.RawMessage(c.in))
		if err != nil {
			t.Errorf("DecodeParams(%q): %v", c.in, err)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("DecodeParams(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
	if _, err := tools.DecodeParams(json.RawMessage(`{`)); err == nil {
		t.Errorf("malformed JSON: want error, got nil")
	}
}

// Ensure that a custom Tool with a non-JSON Schema field surfaces
// to the caller verbatim: the registry does not parse or validate
// the schema; the agent loop does.
func TestRegistrySchemaPassThrough(t *testing.T) {
	t.Parallel()
	r := tools.NewRegistry()
	_ = r.Register(&stubTool{
		name:        "x",
		description: "stub x",
		schema:      "not-json",
	})
	got, err := r.Get("x")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Schema() != "not-json" {
		t.Errorf("Schema() = %q, want %q", got.Schema(), "not-json")
	}
	if !strings.Contains(got.Description(), "stub") {
		t.Errorf("Description() = %q, want to contain 'stub'", got.Description())
	}
}
