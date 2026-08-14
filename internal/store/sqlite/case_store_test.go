package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store"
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

// TestCaseStoreToolScope covers the NON-37 tool-scope whitelist
// (SetToolScope / GetToolScope). The semantics are: nil or empty
// means "any tool is allowed"; a populated slice is a whitelist.
func TestCaseStoreToolScope(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	cs := sqlite.NewCaseStore(db)

	c := &models.Case{ID: "scope-1", Title: "Scope Test", Status: models.CaseStatusOpen}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Default: no scope.
	got, err := cs.GetToolScope(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetToolScope default: %v", err)
	}
	if got != nil {
		t.Errorf("default scope = %v, want nil", got)
	}

	// Set a populated scope.
	if err := cs.SetToolScope(ctx, c.ID, []string{"whois", "dns"}); err != nil {
		t.Fatalf("SetToolScope populated: %v", err)
	}
	got, err = cs.GetToolScope(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetToolScope populated: %v", err)
	}
	if len(got) != 2 || got[0] != "whois" || got[1] != "dns" {
		t.Errorf("populated scope = %v, want [whois dns]", got)
	}

	// Clear via empty slice (semantic: any tool).
	if err := cs.SetToolScope(ctx, c.ID, []string{}); err != nil {
		t.Fatalf("SetToolScope empty: %v", err)
	}
	got, err = cs.GetToolScope(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetToolScope empty: %v", err)
	}
	if got != nil {
		t.Errorf("empty scope = %v, want nil (any tool allowed)", got)
	}

	// Clear via nil.
	if err := cs.SetToolScope(ctx, c.ID, nil); err != nil {
		t.Fatalf("SetToolScope nil: %v", err)
	}
	got, _ = cs.GetToolScope(ctx, c.ID)
	if got != nil {
		t.Errorf("nil scope = %v, want nil", got)
	}

	// Get on missing case: ErrNotFound.
	if _, err := cs.GetToolScope(ctx, "no-such-case"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetToolScope missing: want ErrNotFound, got %v", err)
	}
	if err := cs.SetToolScope(ctx, "no-such-case", []string{"x"}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("SetToolScope missing: want ErrNotFound, got %v", err)
	}
}

// TestCaseStoreCostLimit covers the NON-37 cost cap.
func TestCaseStoreCostLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	cs := sqlite.NewCaseStore(db)

	c := &models.Case{ID: "cost-1", Title: "Cost Test", Status: models.CaseStatusOpen}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Default: no limit.
	got, err := cs.GetCostLimit(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetCostLimit default: %v", err)
	}
	if got != nil {
		t.Errorf("default limit = %v, want nil", *got)
	}

	// Set a positive limit.
	limit := int64(500)
	if err := cs.SetCostLimit(ctx, c.ID, &limit); err != nil {
		t.Fatalf("SetCostLimit: %v", err)
	}
	got, err = cs.GetCostLimit(ctx, c.ID)
	if err != nil {
		t.Fatalf("GetCostLimit: %v", err)
	}
	if got == nil || *got != 500 {
		t.Errorf("limit = %v, want pointer(500)", got)
	}

	// Set 0: should be a valid "explicit zero", not NULL.
	zero := int64(0)
	if err := cs.SetCostLimit(ctx, c.ID, &zero); err != nil {
		t.Fatalf("SetCostLimit zero: %v", err)
	}
	got, _ = cs.GetCostLimit(ctx, c.ID)
	if got == nil || *got != 0 {
		t.Errorf("zero limit = %v, want pointer(0)", got)
	}

	// Clear via nil.
	if err := cs.SetCostLimit(ctx, c.ID, nil); err != nil {
		t.Fatalf("SetCostLimit nil: %v", err)
	}
	got, _ = cs.GetCostLimit(ctx, c.ID)
	if got != nil {
		t.Errorf("cleared limit = %v, want nil", *got)
	}

	// Negative value: rejected.
	neg := int64(-1)
	if err := cs.SetCostLimit(ctx, c.ID, &neg); !errors.Is(err, store.ErrInvalidInput) {
		t.Errorf("negative limit: want ErrInvalidInput, got %v", err)
	}
}

// TestCaseStoreGovernanceRoundTrip covers the roundtrip through
// the Case aggregate (Create then Get) for both new columns.
func TestCaseStoreGovernanceRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	cs := sqlite.NewCaseStore(db)

	limit := int64(1000)
	c := &models.Case{
		ID:             "gov-1",
		Title:          "Governance",
		Status:         models.CaseStatusOpen,
		ToolScope:      []string{"whois", "dns", "fetch"},
		CostLimitCents: &limit,
	}
	if err := cs.Create(ctx, c); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := cs.Get(ctx, c.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(got.ToolScope) != 3 {
		t.Errorf("ToolScope len = %d, want 3 (%v)", len(got.ToolScope), got.ToolScope)
	}
	if got.CostLimitCents == nil || *got.CostLimitCents != 1000 {
		t.Errorf("CostLimitCents = %v, want pointer(1000)", got.CostLimitCents)
	}
}
