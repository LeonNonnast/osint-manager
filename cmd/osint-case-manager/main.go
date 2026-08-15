// Command osint-case-manager is the v1 single-binary entry-point of
// the OSINT Case Manager. It loads configuration from flags and
// environment variables, opens the SQLite database, runs the embedded
// schema migrations, and starts an HTTP server bound to the configured
// port. The HTTP surface now serves the full UI: case/issue CRUD
// pages plus a WebSocket chat stream, all rendered with Go templates
// and htmx.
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
	"syscall"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/config"
	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
	"github.com/leonnonnast/osint-case-manager/internal/web"
)

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "0.2.0-web"

func main() {
	if err := run(); err != nil {
		log.Fatalf("osint-case-manager: %v", err)
	}
}

func run() error {
	cfg, err := config.Load(flag.CommandLine, os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return fmt.Errorf("load config: %w", err)
	}

	log.Printf("osint-case-manager %s starting", version)
	log.Printf("config: db=%s port=%d ollama=%s", cfg.DatabasePath, cfg.Port, cfg.OllamaURL)

	// Ensure the parent directory of the database file exists so
	// SQLite can create the file on first run. Bootstrap code
	// (commit f65dee1) created the path itself, which only worked
	// when DATABASE_PATH happened to point at a directory.
	if dir := filepath.Dir(cfg.DatabasePath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create database directory %q: %w", dir, err)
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

	cases := sqlite.NewCaseStore(db)
	issues := sqlite.NewIssueStore(db)

	// WebSocket hub lifetime is tied to the root context so
	// graceful shutdown cancels Run and closes every active
	// connection.
	hubCtx, hubCancel := context.WithCancel(context.Background())
	defer hubCancel()
	hub := web.NewHub()
	go hub.Run(hubCtx)

	router, err := web.NewRouter(web.Deps{
		Config: cfg,
		DB:     cases,
		Cases:  cases,
		Issues: issues,
	}, hub)
	if err != nil {
		return fmt.Errorf("build router: %w", err)
	}

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           router,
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
		hubCancel()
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
