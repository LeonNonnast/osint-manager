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
		Sensitivity: models.CaseSensitivityNormal,
	}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		t.Errorf("expected non-zero timestamps after Create, got created=%v updated=%v", c.CreatedAt, c.UpdatedAt)
	}
	if c.Model != "" {
		t.Errorf("Model should default to empty, got %q", c.Model)
	}
	if c.AllowCloud {
		t.Errorf("AllowCloud should default to false, got true")
	}
	if c.Sensitivity != models.CaseSensitivityNormal {
		t.Errorf("Sensitivity = %q, want %q", c.Sensitivity, models.CaseSensitivityNormal)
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

// TestCaseStoreModelFields confirms the model layer columns round-trip
// through the store: defaults apply, Create honours explicit values,
// and the dedicated Update* helpers flip individual fields.
func TestCaseStoreModelFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	db := openTestDB(t)
	cs := sqlite.NewCaseStore(db)

	// Create with cloud + sensitivity set explicitly.
	c := &models.Case{
		ID:          "case-cloud",
		Title:       "Cloud-enabled case",
		Status:      models.CaseStatusOpen,
		Model:       "llama3.1:cloud",
		AllowCloud:  true,
		Sensitivity: models.CaseSensitivityInternal,
	}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Model != "llama3.1:cloud" {
		t.Errorf("Model = %q, want %q", got.Model, "llama3.1:cloud")
	}
	if !got.AllowCloud {
		t.Errorf("AllowCloud = false, want true")
	}
	if got.Sensitivity != models.CaseSensitivityInternal {
		t.Errorf("Sensitivity = %q, want %q", got.Sensitivity, models.CaseSensitivityInternal)
	}

	// Flip the model override.
	if err := cs.UpdateCaseModel(ctx, c.ID, "qwen2.5:cloud"); err != nil {
		t.Fatalf("UpdateCaseModel: %v", err)
	}
	got, err = cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after UpdateCaseModel: %v", err)
	}
	if got.Model != "qwen2.5:cloud" {
		t.Errorf("Model after update = %q, want %q", got.Model, "qwen2.5:cloud")
	}
	// Clearing with an empty string should round-trip as empty.
	if err := cs.UpdateCaseModel(ctx, c.ID, ""); err != nil {
		t.Fatalf("UpdateCaseModel clear: %v", err)
	}
	got, err = cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after clear: %v", err)
	}
	if got.Model != "" {
		t.Errorf("Model after clear = %q, want empty", got.Model)
	}

	// Sensitivity update.
	if err := cs.UpdateCaseSensitivity(ctx, c.ID, models.CaseSensitivityConfidential); err != nil {
		t.Fatalf("UpdateCaseSensitivity: %v", err)
	}
	got, err = cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after sensitivity update: %v", err)
	}
	if got.Sensitivity != models.CaseSensitivityConfidential {
		t.Errorf("Sensitivity = %q, want %q", got.Sensitivity, models.CaseSensitivityConfidential)
	}

	// Invalid sensitivity must be rejected before hitting SQLite so
	// callers get a clear error instead of a database constraint
	// failure.
	if err := cs.UpdateCaseSensitivity(ctx, c.ID, models.CaseSensitivity("top-secret")); err == nil {
		t.Errorf("expected error for invalid sensitivity, got nil")
	}

	// AllowCloud update.
	if err := cs.UpdateCaseAllowCloud(ctx, c.ID, false); err != nil {
		t.Fatalf("UpdateCaseAllowCloud: %v", err)
	}
	got, err = cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get after allow_cloud update: %v", err)
	}
	if got.AllowCloud {
		t.Errorf("AllowCloud = true, want false after update")
	}

	// Update* on unknown id must return store.ErrNotFound.
	switch {
	case cs.UpdateCaseModel(ctx, "missing", "x") == nil:
		t.Errorf("expected ErrNotFound for UpdateCaseModel on missing id")
	case cs.UpdateCaseSensitivity(ctx, "missing", models.CaseSensitivityNormal) == nil:
		t.Errorf("expected ErrNotFound for UpdateCaseSensitivity on missing id")
	case cs.UpdateCaseAllowCloud(ctx, "missing", true) == nil:
		t.Errorf("expected ErrNotFound for UpdateCaseAllowCloud on missing id")
	}
}
