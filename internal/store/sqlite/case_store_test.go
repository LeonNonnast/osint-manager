package sqlite_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// openTestDB returns a freshly migrated SQLite database backed by a
// temp file. The caller must Close the returned *sql.DB.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "store.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestCaseStoreCRUD exercises Create / Get / Update / List / Delete.
func TestCaseStoreCRUD(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	db := openTestDB(t)
	cs := sqlite.NewCaseStore(db)

	// Create
	c := &models.Case{
		ID:          "case-1",
		Title:       "Acme investigation",
		Description: "tracking suspicious activity",
		Status:      models.CaseStatusOpen,
	}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		t.Errorf("expected non-zero timestamps after Create, got created=%v updated=%v", c.CreatedAt, c.UpdatedAt)
	}

	// Get
	got, err := cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Title != c.Title {
		t.Errorf("title = %q, want %q", got.Title, c.Title)
	}

	// Update
	got.Status = models.CaseStatusActive
	got.Description = "updated"
	if err := cs.Update(ctx, got); err != nil {
		t.Fatalf("Update: %v", err)
	}
	again, err := cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if again.Status != models.CaseStatusActive {
		t.Errorf("status = %q, want %q", again.Status, models.CaseStatusActive)
	}
	if again.UpdatedAt.Before(c.UpdatedAt) {
		t.Errorf("expected updated_at >= original, got %v vs %v", again.UpdatedAt, c.UpdatedAt)
	}

	// List
	all, err := cs.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 1 {
		t.Errorf("List len = %d, want 1", len(all))
	}

	// Archive
	if err := cs.Archive(ctx, c.ID); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	gotAfterArchive, err := cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after archive: %v", err)
	}
	if gotAfterArchive.ArchivedAt == nil {
		t.Errorf("expected archived_at to be set after archive")
	}

	// Get after archive still returns the row (soft delete)
	if _, err := cs.Get(ctx, c.ID); err != nil {
		t.Errorf("expected Get to still work after archive, got %v", err)
	}

	// List should still include archived cases (no filter yet)
	allAfter, err := cs.List(ctx, 10, 0)
	if err != nil {
		t.Fatalf("List after archive: %v", err)
	}
	if len(allAfter) != 1 {
		t.Errorf("List len after archive = %d, want 1", len(allAfter))
	}

	// Sanity: timestamps should be within last minute.
	if time.Since(c.CreatedAt) > time.Minute {
		t.Errorf("created_at looks wrong: %v", c.CreatedAt)
	}
}
