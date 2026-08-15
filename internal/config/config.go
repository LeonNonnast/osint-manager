// Package config provides runtime configuration for the OSINT Case
// Manager binary. Configuration is sourced from command-line flags and
// environment variables; flags take precedence over environment
// variables, which take precedence over built-in defaults.
//
// Recognised flags / environment variables:
//
//	--db / DATABASE_PATH      Path to the SQLite database file.
//	--port / PORT             HTTP server port (integer, 1-65535).
//	--ollama-url / OLLAMA_URL Base URL of the Ollama LLM service.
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
)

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
	)

	fs.StringVar(&dbPath, "db", envOr("DATABASE_PATH", DefaultDatabasePath), "Path to the SQLite database file")
	fs.IntVar(&port, "port", envOrInt("PORT", DefaultPort), "HTTP server port")
	fs.StringVar(&ollamaURL, "ollama-url", envOr("OLLAMA_URL", DefaultOllamaURL), "Base URL of the Ollama LLM service")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg := &Config{
		DatabasePath: dbPath,
		Port:         port,
		OllamaURL:    strings.TrimRight(ollamaURL, "/"),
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
