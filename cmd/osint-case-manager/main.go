// Command osint-case-manager is the v1 single-binary entry-point
// of the OSINT Case Manager. It loads configuration from flags
// and environment variables, opens the SQLite database, runs the
// embedded schema migrations, and starts an HTTP server bound to
// the configured port. The HTTP surface exposes the CRUD and
// assignment-request handlers from internal/handlers, plus a
// health endpoint and a JSON dump of the loaded configuration
// for deployment verification.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leonnonnast/osint-case-manager/internal/config"
	"github.com/leonnonnast/osint-case-manager/internal/handlers"
	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
	"github.com/leonnonnast/osint-case-manager/web"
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

	// Ensure the parent directory of the database file exists so
	// SQLite can create the file. We deliberately do not MkdirAll
	// the full path — that would treat the file itself as a
	// directory and fail on the subsequent open.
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
		Handler:           newMux(cfg, db),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	} // Graceful shutdown on SIGINT / SIGTERM.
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
//   - GET /healthz — liveness probe.
//   - GET /version — build version.
//   - GET /config  — JSON dump of the loaded configuration (no
//     secrets, just the values operators care about for verification).
//   - /api/...     — CRUD and assignment-request JSON API.
//   - /partials/...— htmx-style HTML fragments for the UI.
//   - /static/...  — embedded CSS and JavaScript.
//   - /            — case list page (UI).
//   - /cases/{id}  — case detail page (UI).
//   - /cases/{cid}/issues/{iid} — issue detail page (UI).
//
// Every write endpoint requires an X-Actor header; the handler
// layer enforces that and translates store errors into the
// appropriate HTTP status codes.
func newMux(cfg *config.Config, db *sql.DB) http.Handler {
	r := chi.NewRouter()

	// Domain handlers register their own middleware and routes
	// first; chi requires middleware to be added before routes,
	// so we wire stores here and let handlers.Register set up
	// the routing tree.
	caseStore := sqlite.NewCaseStore(db)
	issueStore := sqlite.NewIssueStore(db)
	commentStore := sqlite.NewCommentStore(db)
	actorStore := sqlite.NewActorStore(db)
	findingStore := sqlite.NewFindingStore(db, actorStore)
	assignmentStore := sqlite.NewAssignmentRequestStore(db)

	// Build the template renderer. Any parse error is fatal —
	// the binary refuses to start with a broken template tree.
	renderer, err := web.NewRenderer()
	if err != nil {
		log.Fatalf("renderer: %v", err)
	}
	log.Printf("templates: %d page(s) parsed", len(renderer.PageNames()))

	srv := handlers.New(
		caseStore,
		issueStore,
		commentStore,
		findingStore,
		assignmentStore,
		actorStore,
	)
	srv.Render = renderer
	srv.Register(r)

	// Diagnostic routes on the same router.
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	})
	r.Get("/version", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "osint-case-manager %s\n", version)
	})
	r.Get("/config", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"database_path":%q,"port":%d,"ollama_url":%q}`+"\n",
			cfg.DatabasePath, cfg.Port, cfg.OllamaURL)
	})

	return r
}
