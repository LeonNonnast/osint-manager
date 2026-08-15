// Command osint-case-manager is the v1 single-binary entry-point of
// the OSINT Case Manager. It loads configuration from flags and
// environment variables, opens the SQLite database, runs the embedded
// schema migrations, and starts an HTTP server bound to the configured
// port. The HTTP surface is intentionally minimal in v1 — it serves a
// health endpoint and a JSON dump of the loaded configuration so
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
	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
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
	log.Printf("config: db=%s port=%d ollama=%s cloud=%s", cfg.DatabasePath, cfg.Port, cfg.OllamaURL, cloudURLForLog(cfg.OllamaCloudURL))

	// Ensure parent directory for the database exists. Only the
	// directory portion is created; the database file itself is
	// opened (or created) by sqlite.Open.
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
		// cloud_url is rendered as an empty string when unset so
		// the JSON shape is stable for monitoring tooling.
		_, _ = fmt.Fprintf(w, `{"database_path":%q,"port":%d,"ollama_url":%q,"ollama_cloud_url":%q}`+"\n",
			cfg.DatabasePath, cfg.Port, cfg.OllamaURL, cfg.OllamaCloudURL)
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

// cloudURLForLog returns a human-friendly placeholder for the
// cloud URL when it is unset so log lines do not show a bare
// empty string between an equals sign and the trailing space.
func cloudURLForLog(s string) string {
	if s == "" {
		return "(disabled)"
	}
	return s
}
