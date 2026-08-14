// Package config provides runtime configuration for the OSINT Case
// Manager binary. Configuration is sourced from command-line flags and
// environment variables; flags take precedence over environment
// variables, which take precedence over built-in defaults.
//
// Recognised flags / environment variables:
//
//	--db / DATABASE_PATH       Path to the SQLite database file.
//	--port / PORT              HTTP server port (integer, 1-65535).
//	--ollama-url / OLLAMA_URL  Base URL of the Ollama LLM service.
//	--mcp-config / MCP_CONFIG_PATH   Path to an MCP server config (YAML/JSON).
//	                       Empty = no MCP servers, built-in tools only.
//
// SECRET_MASTER_KEY is read from the process environment (no flag
// for v1: command lines are visible in process listings). It must
// be at least 32 bytes; the secret store refuses to start without it.
package config

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Default values applied when neither flag nor environment variable
// supplies a value. They are conservative and safe for local
// development.
const (
	DefaultDatabasePath = "./data/osint.db"
	DefaultPort         = 8080
	DefaultOllamaURL    = "http://127.0.0.1:11434"
	DefaultMCPConfig    = ""
)

// SecretMasterKeyEnv is the environment variable that supplies the
// AES-256 master key for the secret store. It is exported so
// other packages (e.g. cmd/osint-case-manager/main.go) can
// validate the key without re-typing the literal.
const SecretMasterKeyEnv = "SECRET_MASTER_KEY"

// MCPConfigEnv is the environment variable read as a fallback for
// the --mcp-config flag.
const MCPConfigEnv = "MCP_CONFIG_PATH"

// Config is the resolved runtime configuration for the application.
type Config struct {
	// DatabasePath is the filesystem location of the SQLite database
	// file. Parent directories are not created automatically; the
	// caller is responsible for ensuring they exist.
	DatabasePath string

	// Port is the TCP port the HTTP server binds to.
	Port int

	// OllamaURL is the base URL used to reach the Ollama LLM service.
	// It must include scheme and host; paths are appended by callers.
	OllamaURL string

	// MCPConfigPath is the location of the MCP server configuration
	// file (YAML or JSON). An empty string means "no MCP servers,
	// built-in tools only".
	MCPConfigPath string
}

// Validate returns an error if any field is missing or out of range.
// It is called automatically by Load but is exported so callers that
// construct a Config directly can reuse the rules.
func (c *Config) Validate() error {
	if c.DatabasePath == "" {
		return errors.New("config: database path must not be empty")
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("config: port %d out of range (1-65535)", c.Port)
	}
	if c.OllamaURL == "" {
		return errors.New("config: ollama url must not be empty")
	}
	u, err := url.Parse(c.OllamaURL)
	if err != nil {
		return fmt.Errorf("config: invalid ollama url: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("config: ollama url must include scheme and host, got %q", c.OllamaURL)
	}
	if strings.ContainsRune(c.MCPConfigPath, 0) {
		return errors.New("config: mcp config path must not contain NUL bytes")
	}
	return nil
}

// Load parses configuration from command-line arguments and the
// process environment. The supplied FlagSet is used for flag parsing
// so tests can inject custom args. Pass flag.CommandLine in main.
func Load(fs *flag.FlagSet, args []string) (*Config, error) {
	if fs == nil {
		fs = flag.CommandLine
	}

	var (
		dbPath    string
		port      int
		ollamaURL string
		mcpConfig string
	)

	fs.StringVar(&dbPath, "db", envOr("DATABASE_PATH", DefaultDatabasePath), "Path to the SQLite database file")
	fs.IntVar(&port, "port", envOrInt("PORT", DefaultPort), "HTTP server port")
	fs.StringVar(&ollamaURL, "ollama-url", envOr("OLLAMA_URL", DefaultOllamaURL), "Base URL of the Ollama LLM service")
	fs.StringVar(&mcpConfig, "mcp-config", envOr(MCPConfigEnv, DefaultMCPConfig), "Path to the MCP server config (YAML or JSON)")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg := &Config{
		DatabasePath:  dbPath,
		Port:          port,
		OllamaURL:     strings.TrimRight(ollamaURL, "/"),
		MCPConfigPath: strings.TrimSpace(mcpConfig),
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func envOrInt(key string, fallback int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
