package mcp_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/mcp"
	"github.com/leonnonnast/osint-case-manager/internal/tools"
)

// echoServerPath is the absolute path to the test stub binary. The
// test binary builds it on demand via TestMain.
var echoServerPath string

// TestMain builds the echo server fixture once for the test binary.
// Skipping the build when the artifact is already present keeps
// re-runs cheap.
func TestMain(m *testing.M) {
	echoServerPath = filepath.Join(echoDir(), "echo-server")
	if _, err := os.Stat(echoServerPath); os.IsNotExist(err) {
		if err := buildEchoServer(); err != nil {
			println("echo-server build failed:", err.Error())
			os.Exit(1)
		}
	}
	os.Exit(m.Run())
}

func echoDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "testdata", "echo-server")
}

func buildEchoServer() error {
	// `go build` from the testdata directory using the parent
	// module. We rely on the fact that the testdata directory is
	// inside the same Go module.
	_, file, _, _ := runtime.Caller(0)
	pkgDir := filepath.Dir(file)
	return runGo(pkgDir, "build", "-o", echoServerPath, ".")
}

func runGo(dir string, args ...string) error {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// goCommand is kept as an alias for the older helper; the empty
// branch avoids a no-op on the only call site.
var _ = goCommand

func goCommand(dir string, args ...string) (*exec.Cmd, error) {
	if dir == "" {
		return nil, fmt.Errorf("empty dir")
	}
	return exec.Command("go", args...), nil
}

// TestLoadConfigEmpty confirms the default startup path.
func TestLoadConfigEmpty(t *testing.T) {
	t.Parallel()
	cfg, err := mcp.LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig(\"\"): %v", err)
	}
	if cfg == nil || len(cfg.Servers) != 0 {
		t.Errorf("expected empty config, got %+v", cfg)
	}
}

// TestLoadConfigYAML covers the YAML path.
func TestLoadConfigYAML(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "servers.yaml")
	yamlData := `servers:
  - name: fetch
    command: mcp-server-fetch
    args: ["--transport", "stdio"]
    env:
      - LOG_LEVEL=info
`
	if err := os.WriteFile(path, []byte(yamlData), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := mcp.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Servers) != 1 {
		t.Fatalf("servers len = %d, want 1", len(cfg.Servers))
	}
	s := cfg.Servers[0]
	if s.Name != "fetch" || s.Command != "mcp-server-fetch" {
		t.Errorf("unexpected server: %+v", s)
	}
	if len(s.Args) != 2 || s.Args[0] != "--transport" {
		t.Errorf("args = %v, want [--transport stdio]", s.Args)
	}
	if len(s.Env) != 1 || s.Env[0] != "LOG_LEVEL=info" {
		t.Errorf("env = %v, want [LOG_LEVEL=info]", s.Env)
	}
}

// TestLoadConfigJSON covers the JSON path.
func TestLoadConfigJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "servers.json")
	jsonData := `{
  "servers": [
    {
      "name": "fetch",
      "command": "mcp-server-fetch",
      "args": ["--transport", "stdio"]
    }
  ]
}`
	if err := os.WriteFile(path, []byte(jsonData), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	cfg, err := mcp.LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "fetch" {
		t.Errorf("unexpected config: %+v", cfg)
	}
}

// TestLoadConfigErrors covers the failure paths.
func TestLoadConfigErrors(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		path    func(t *testing.T) string
		wantErr error
	}{
		{
			name:    "missing file",
			path:    func(t *testing.T) string { return filepath.Join(t.TempDir(), "nope.yaml") },
			wantErr: mcp.ErrInvalidConfig,
		},
		{
			name: "broken yaml",
			path: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "broken.yaml")
				_ = os.WriteFile(p, []byte("servers: : : not yaml"), 0o644)
				return p
			},
			wantErr: mcp.ErrInvalidConfig,
		},
		{
			name: "missing name",
			path: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "noname.yaml")
				_ = os.WriteFile(p, []byte("servers:\n  - command: foo\n"), 0o644)
				return p
			},
			wantErr: mcp.ErrInvalidConfig,
		},
		{
			name: "missing command",
			path: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "nocmd.yaml")
				_ = os.WriteFile(p, []byte("servers:\n  - name: foo\n"), 0o644)
				return p
			},
			wantErr: mcp.ErrInvalidConfig,
		},
		{
			name: "duplicate name",
			path: func(t *testing.T) string {
				p := filepath.Join(t.TempDir(), "dup.yaml")
				_ = os.WriteFile(p, []byte("servers:\n  - name: x\n    command: a\n  - name: x\n    command: b\n"), 0o644)
				return p
			},
			wantErr: mcp.ErrInvalidConfig,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := mcp.LoadConfig(c.path(t))
			if !errors.Is(err, c.wantErr) {
				t.Errorf("want %v, got %v", c.wantErr, err)
			}
		})
	}
}

// TestConnectAndCallRealServer exercises the end-to-end pipeline:
// spawn the stub server, list tools, register them in a registry,
// invoke the registered tool, and assert the response.
//
// This is the test that proves the mark3labs/mcp-go integration
// actually works against a real subprocess. It is skipped on
// platforms where the build can't produce the binary.
func TestConnectAndCallRealServer(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}
	cfg := &mcp.FileConfig{
		Servers: []mcp.ServerConfig{
			{Name: "echo", Command: echoServerPath, Args: []string{}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := mcp.Connect(ctx, cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = client.Close() }()

	servers := client.Servers()
	if len(servers) != 1 || servers[0] != "echo" {
		t.Errorf("Servers() = %v, want [echo]", servers)
	}

	discovered := client.DiscoveredTools()
	if len(discovered) != 1 {
		t.Fatalf("DiscoveredTools len = %d, want 1", len(discovered))
	}
	if discovered[0].Name != "echo" {
		t.Errorf("discovered[0].Name = %q, want echo", discovered[0].Name)
	}
	if discovered[0].Source != "mcp:echo" {
		t.Errorf("discovered[0].Source = %q, want mcp:echo", discovered[0].Source)
	}

	reg := tools.NewRegistry()
	skipped, err := client.RegisterTools(reg)
	if err != nil {
		t.Fatalf("RegisterTools: %v", err)
	}
	if len(skipped) != 0 {
		t.Errorf("RegisterTools skipped: %v", skipped)
	}

	// Call the tool through the registry.
	out, err := reg.Execute(ctx, "echo", map[string]any{"text": "hello"})
	if err != nil {
		t.Fatalf("Execute echo: %v", err)
	}
	m, ok := out.(map[string]any)
	if !ok {
		t.Fatalf("Execute result not a map: %T", out)
	}
	if !strings.Contains(m["content"].(string), "hello") {
		t.Errorf("content = %v, want substring 'hello'", m["content"])
	}
	if m["server"] != "echo" {
		t.Errorf("server = %v, want echo", m["server"])
	}
}

// TestConnectUnknownCommand confirms that a missing binary surfaces
// as a wrapped error rather than a silent failure.
func TestConnectUnknownCommand(t *testing.T) {
	cfg := &mcp.FileConfig{
		Servers: []mcp.ServerConfig{
			{Name: "missing", Command: filepath.Join(t.TempDir(), "no-such-binary-xyz")},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := mcp.Connect(ctx, cfg)
	if err == nil {
		t.Fatalf("Connect: expected error for missing binary, got nil")
	}
}

// TestRegisterToolsNilRegistry guards against accidental nil deref.
func TestRegisterToolsNilRegistry(t *testing.T) {
	cfg := &mcp.FileConfig{}
	client, err := mcp.Connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()
	if _, err := client.RegisterTools(nil); err == nil {
		t.Errorf("RegisterTools(nil): want error, got nil")
	}
}

// TestRegisterToolsFirstWins pins the documented conflict policy:
// when the same tool name is offered by two servers, the first
// registration wins and the second is reported in the skipped list.
func TestRegisterToolsFirstWins(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}
	cfg := &mcp.FileConfig{
		Servers: []mcp.ServerConfig{
			{Name: "first", Command: echoServerPath},
			{Name: "second", Command: echoServerPath},
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := mcp.Connect(ctx, cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer client.Close()

	reg := tools.NewRegistry()
	skipped, err := client.RegisterTools(reg)
	if err != nil {
		t.Fatalf("RegisterTools: %v", err)
	}
	if len(skipped) == 0 {
		t.Errorf("expected at least one skipped tool, got none")
	}
	if !reg.Has("echo") {
		t.Errorf("echo tool not registered")
	}
}

// TestCloseIdempotent confirms calling Close twice is safe.
func TestCloseIdempotent(t *testing.T) {
	cfg := &mcp.FileConfig{}
	client, err := mcp.Connect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Errorf("first Close: %v", err)
	}
	if err := client.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
}
