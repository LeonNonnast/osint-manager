// Command osint-case-manager is the v1 single-binary entry-point of
// the OSINT Case Manager. It loads configuration from flags and
// environment variables, opens the SQLite database, runs the embedded
// schema migrations, wires the built-in tools and any configured
// MCP servers, and starts an HTTP server bound to the configured
// port. The HTTP surface is intentionally minimal in v1 — it serves
// a health endpoint and a JSON dump of the loaded configuration so
// operators can verify deployment. Subsequent issues will add the
// real REST/GraphQL surface.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/config"
	"github.com/leonnonnast/osint-case-manager/internal/mcp"
	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/secrets"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
	"github.com/leonnonnast/osint-case-manager/internal/tools"
	"github.com/leonnonnast/osint-case-manager/internal/tools/dns"
	"github.com/leonnonnast/osint-case-manager/internal/tools/whois"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.1.0"

func main() {
	if err := run(); err != nil {
		log.Fatalf("osint-case-manager: %v", err)
	}
}

func run() error {
	cfg, err := config.Load(flag.CommandLine, os.Args[1:])
	if err != nil {
		// flag.Parse already printed usage on flag errors; just bail.
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("load config: %w", err)
	}

	log.Printf("osint-case-manager %s starting", version)
	log.Printf("config: db=%s port=%d ollama=%s", cfg.DatabasePath, cfg.Port, cfg.OllamaURL)

	// Ensure parent directory for the database exists. The path
	// itself may not exist; MkdirAll on the parent creates the
	// directory tree without creating the file.
	if dir := filepath.Dir(cfg.DatabasePath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := sqlite.Open(cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if cerr := db.Close(); cerr != nil {
			log.Printf("close database: %v", cerr)
		}
	}()

	if err := migrate.Run(db); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	log.Printf("migrations: ok")

	// Wire the tool registry: built-in tools first, then any
	// configured MCP servers. The registry lives for the lifetime
	// of the process; the agent loop (NON-34) will read it.
	registry := tools.NewRegistry()
	if err := registry.Register(whois.New()); err != nil {
		return fmt.Errorf("register whois: %w", err)
	}
	if err := registry.Register(dns.New()); err != nil {
		return fmt.Errorf("register dns: %w", err)
	}
	log.Printf("tools: built-in=%v", registry.Names())

	if cfg.MCPConfigPath != "" {
		mcpCfg, err := mcp.LoadConfig(cfg.MCPConfigPath)
		if err != nil {
			return fmt.Errorf("load mcp config: %w", err)
		}
		connectCtx, cancelConn := context.WithTimeout(context.Background(), 15*time.Second)
		mcpClient, err := mcp.Connect(connectCtx, mcpCfg)
		cancelConn()
		if err != nil {
			return fmt.Errorf("mcp connect: %w", err)
		}
		defer func() {
			if cerr := mcpClient.Close(); cerr != nil {
				log.Printf("mcp close: %v", cerr)
			}
		}()
		skipped, err := mcpClient.RegisterTools(registry)
		if err != nil {
			return fmt.Errorf("mcp register: %w", err)
		}
		log.Printf("tools: mcp servers=%v skipped=%d total=%d",
			mcpClient.Servers(), len(skipped), len(registry.Names()))
		for _, s := range skipped {
			log.Printf("tools: skipped %s", s)
		}
	} else {
		log.Printf("tools: no MCP servers configured, using built-in tools only")
	}

	// Secret store. Requires SECRET_MASTER_KEY; we log a warning
	// instead of failing so local development without secrets still
	// works. Production deployments must set the env.
	if key, err := secrets.MasterKeyFromEnv(config.SecretMasterKeyEnv); err == nil {
		store, err := secrets.NewSQLiteStore(db, key)
		if err != nil {
			return fmt.Errorf("secrets: %w", err)
		}
		// List the names so operators can confirm the store is live.
		names, err := store.List(context.Background())
		if err != nil {
			return fmt.Errorf("secrets list: %w", err)
		}
		log.Printf("secrets: ready, %d entries", len(names))
	} else {
		log.Printf("secrets: disabled (%v); set %s to enable", err, config.SecretMasterKeyEnv)
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           newMux(cfg),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Graceful shutdown on SIGINT / SIGTERM.
	idle := make(chan struct{})
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		log.Printf("shutdown: signal received, draining...")

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("shutdown: %v", err)
		}
		close(idle)
	}()

	log.Printf("http: listening on %s", srv.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http server: %w", err)
	}
	<-idle
	log.Printf("osint-case-manager: bye")
	return nil
}

// newMux returns the v1 HTTP mux. It exposes:
//   - GET /healthz — liveness probe; returns JSON {"status":"ok"}.
//   - GET /version — build version, useful for sanity checks.
//   - GET /config  — JSON dump of the loaded configuration (no
//     secrets, just the values operators care about for verification).
//   - GET /        — minimal landing page.
func newMux(cfg *config.Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	})
	mux.HandleFunc("/version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "osint-case-manager %s\n", version)
	})
	mux.HandleFunc("/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"database_path":%q,"port":%d,"ollama_url":%q}`+"\n",
			cfg.DatabasePath, cfg.Port, cfg.OllamaURL)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("OSINT Case Manager running\n"))
	})

	// Wrap with JSON error handlers for 404 and 405.
	return jsonErrorHandler(mux)
}

// jsonErrorHandler wraps a handler to return JSON for 404 and 405 errors.
func jsonErrorHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nw := &errorResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(nw, r)
		if nw.statusCode == http.StatusNotFound {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found","path":` + strconv.Quote(r.URL.Path) + `}` + "\n"))
		}
		if nw.statusCode == http.StatusMethodNotAllowed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusMethodNotAllowed)
			_, _ = w.Write([]byte(`{"error":"method not allowed","method":` + strconv.Quote(r.Method) + `}` + "\n"))
		}
	})
}

type errorResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *errorResponseWriter) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}
