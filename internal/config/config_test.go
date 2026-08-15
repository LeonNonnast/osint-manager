package config

import (
	"flag"
	"strings"
	"testing"
)

// TestLoadDefaults confirms the built-in defaults are returned when
// neither flags nor environment variables provide a value.
func TestLoadDefaults(t *testing.T) {
	t.Setenv("DATABASE_PATH", "")
	t.Setenv("PORT", "")
	t.Setenv("OLLAMA_URL", "")
	t.Setenv("OLLAMA_CLOUD_URL", "")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg, err := Load(fs, []string{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DatabasePath != DefaultDatabasePath {
		t.Errorf("DatabasePath = %q, want %q", cfg.DatabasePath, DefaultDatabasePath)
	}
	if cfg.Port != DefaultPort {
		t.Errorf("Port = %d, want %d", cfg.Port, DefaultPort)
	}
	if cfg.OllamaURL != DefaultOllamaURL {
		t.Errorf("OllamaURL = %q, want %q", cfg.OllamaURL, DefaultOllamaURL)
	}
	if cfg.OllamaCloudURL != DefaultOllamaCloudURL {
		t.Errorf("OllamaCloudURL = %q, want %q (empty by default)", cfg.OllamaCloudURL, DefaultOllamaCloudURL)
	}
}

// TestFlagPrecedenceOverEnv confirms that explicit flags override
// environment variables.
func TestFlagPrecedenceOverEnv(t *testing.T) {
	t.Setenv("PORT", "9000")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg, err := Load(fs, []string{"--port=1234"})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != 1234 {
		t.Errorf("Port = %d, want 1234 (flag must override env)", cfg.Port)
	}
}

// TestEnvOverridesDefaults confirms that environment variables
// override the built-in defaults.
func TestEnvOverridesDefaults(t *testing.T) {
	t.Setenv("DATABASE_PATH", "/tmp/env.db")
	t.Setenv("OLLAMA_URL", "http://env-host:11434")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg, err := Load(fs, []string{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.DatabasePath != "/tmp/env.db" {
		t.Errorf("DatabasePath = %q, want /tmp/env.db", cfg.DatabasePath)
	}
	if cfg.OllamaURL != "http://env-host:11434" {
		t.Errorf("OllamaURL = %q, want http://env-host:11434", cfg.OllamaURL)
	}
}

// TestInvalidPortRejected confirms that out-of-range port values
// surface as a validation error.
func TestInvalidPortRejected(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	if _, err := Load(fs, []string{"--port=0"}); err == nil {
		t.Errorf("expected error for port=0, got nil")
	}
	fs = flag.NewFlagSet("test", flag.ContinueOnError)
	if _, err := Load(fs, []string{"--port=99999"}); err == nil {
		t.Errorf("expected error for port=99999, got nil")
	}
}

// TestInvalidOllamaURL confirms that malformed URLs are rejected.
func TestInvalidOllamaURL(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	_, err := Load(fs, []string{"--ollama-url=not-a-url"})
	if err == nil {
		t.Fatalf("expected error for invalid url, got nil")
	}
	if !strings.Contains(err.Error(), "ollama url") {
		t.Errorf("expected error to mention ollama url, got %v", err)
	}
}

// TestInvalidOllamaCloudURL confirms that non-empty cloud URLs that
// are malformed are rejected. The empty default must still validate
// so single-binary deployments without cloud access stay green.
func TestInvalidOllamaCloudURL(t *testing.T) {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	if _, err := Load(fs, []string{"--ollama-cloud-url=not-a-url"}); err == nil {
		t.Fatalf("expected error for invalid cloud url, got nil")
	} else if !strings.Contains(err.Error(), "ollama cloud url") {
		t.Errorf("expected error to mention ollama cloud url, got %v", err)
	}
}

// TestOllamaCloudURLFromEnv confirms that OLLAMA_CLOUD_URL is read
// from the environment and trims trailing slashes.
func TestOllamaCloudURLFromEnv(t *testing.T) {
	t.Setenv("OLLAMA_CLOUD_URL", "http://cloud-host:11434/")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg, err := Load(fs, []string{})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.OllamaCloudURL != "http://cloud-host:11434" {
		t.Errorf("OllamaCloudURL = %q, want %q (trailing slash trimmed)", cfg.OllamaCloudURL, "http://cloud-host:11434")
	}
}
