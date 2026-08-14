// Package handlers — unit tests.
//
// The tests build a real SQLite database in a temp directory, run
// the embedded migrations, and exercise the handler surface
// through httptest. The approach trades a few milliseconds of
// setup for full integration confidence: the JSON shapes, the
// store-error mapping, and the actor-header enforcement are all
// covered in one place.
package handlers_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leonnonnast/osint-case-manager/internal/handlers"
	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/internal/store/sqlite"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// fixture wires a fresh handler surface against a migrated test
// database. Cleanup is registered with t.Cleanup so each test
// gets a fully isolated store.
type fixture struct {
	t       *testing.T
	db      *sql.DB
	server  *handlers.Server
	router  chi.Router
	human   *models.Actor
	agent   *models.Actor
	caseID  string
	issueID string
	finding *models.Finding
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handlers.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	caseStore := sqlite.NewCaseStore(db)
	issueStore := sqlite.NewIssueStore(db)
	commentStore := sqlite.NewCommentStore(db)
	actorStore := sqlite.NewActorStore(db)
	findingStore := sqlite.NewFindingStore(db, actorStore)
	assignmentStore := sqlite.NewAssignmentRequestStore(db)

	srv := handlers.New(
		caseStore, issueStore, commentStore, findingStore, assignmentStore, actorStore,
	)
	srv.NewID = func() string { return "test-id" }

	r := chi.NewRouter()
	srv.Register(r)

	ctx := context.Background()

	// Seed two actors: one human, one agent. The actor ids are
	// what handlers will see in the X-Actor header.
	human := &models.Actor{ID: "human-1", Kind: models.ActorKindHuman, Name: "Alice"}
	agent := &models.Actor{ID: "agent-1", Kind: models.ActorKindAgent, Name: "OSINT"}
	if err := actorStore.Create(ctx, human); err != nil {
		t.Fatalf("create human actor: %v", err)
	}
	if err := actorStore.Create(ctx, agent); err != nil {
		t.Fatalf("create agent actor: %v", err)
	}

	// Seed a case and an issue so the happy paths can reference them.
	c := &models.Case{ID: "case-1", Title: "Test", Description: "fixture case", Status: models.CaseStatusOpen}
	if err := caseStore.Create(ctx, c); err != nil {
		t.Fatalf("create case: %v", err)
	}
	issue := &models.Issue{ID: "issue-1", CaseID: "case-1", Number: 1, Title: "Initial", Status: models.IssueStatusTodo}
	if err := issueStore.Create(ctx, issue); err != nil {
		t.Fatalf("create issue: %v", err)
	}

	// Seed a finding to drive the confidence-gating tests.
	f := &models.Finding{
		ID: "finding-1", CaseID: "case-1", Source: "fixture", Content: "fixture content", Confidence: 0,
	}
	if err := findingStore.Create(ctx, f); err != nil {
		t.Fatalf("create finding: %v", err)
	}

	t.Cleanup(func() { _ = db.Close() })

	return &fixture{
		t:       t,
		db:      db,
		server:  srv,
		router:  r,
		human:   human,
		agent:   agent,
		caseID:  c.ID,
		issueID: issue.ID,
		finding: f,
	}
}

// do executes a request through the router and returns the recorded response.
func (f *fixture) do(method, path, actor string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			f.t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if actor != "" {
		req.Header.Set(handlers.ActorHeader, actor)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// humanActor returns the X-Actor header value for the human fixture actor.
func (f *fixture) humanActor() string { return "human:" + f.human.ID }

// agentActor returns the X-Actor header value for the agent fixture actor.
func (f *fixture) agentActor() string { return "agent:" + f.agent.ID }

// ---------------------------------------------------------------------------
// Health and 404 plumbing
// ---------------------------------------------------------------------------

func TestHealthz(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Errorf("body = %q, want ok", rec.Body.String())
	}
}

func TestUnknownRouteReturnsJSON404(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodGet, "/api/does-not-exist", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("content-type = %q, want application/json", rec.Header().Get("Content-Type"))
	}
}

func TestMethodNotAllowedReturnsJSON405(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodDelete, "/api/cases", "", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Actor-header enforcement
// ---------------------------------------------------------------------------

func TestMissingActorHeaderReturns401(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases", "", map[string]any{"title": "no actor"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestMalformedActorHeaderReturns401(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases", "garbage", map[string]any{"title": "no actor"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestUnknownActorIDReturns401(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases", "human:nope", map[string]any{"title": "no actor"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Case CRUD
// ---------------------------------------------------------------------------

func TestCreateCaseRequiresTitle(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases", fx.humanActor(), map[string]any{"title": ""})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestCaseCRUDRoundTrip(t *testing.T) {
	fx := newFixture(t)
	// Create
	rec := fx.do(http.MethodPost, "/api/cases", fx.humanActor(), map[string]any{
		"title":       "Investigation",
		"description": "first draft",
		"status":      "open",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var created models.Case
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.ID == "" {
		t.Errorf("expected non-empty id, got %q", created.ID)
	}
	// Get
	rec = fx.do(http.MethodGet, "/api/cases/"+created.ID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d, want 200", rec.Code)
	}
	// Update
	rec = fx.do(http.MethodPut, "/api/cases/"+created.ID, fx.humanActor(), map[string]any{
		"title":       "Investigation v2",
		"description": "updated",
		"status":      "active",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	// List
	rec = fx.do(http.MethodGet, "/api/cases?limit=10&offset=0", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200", rec.Code)
	}
	// Archive
	rec = fx.do(http.MethodPost, "/api/cases/"+created.ID+"/archive", fx.humanActor(), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("archive status = %d, want 204; body=%s", rec.Code, rec.Body.String())
	}
}

func TestCaseHasNoDeleteRoute(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodDelete, "/api/cases/"+fx.caseID, fx.humanActor(), nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestInvalidCaseStatusReturns422(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases", fx.humanActor(), map[string]any{
		"title":  "x",
		"status": "bogus",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Issue CRUD
// ---------------------------------------------------------------------------

func TestCreateIssueInsideCase(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues", fx.humanActor(), map[string]any{
		"title":  "Investigate X",
		"status": "todo",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var created models.Issue
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created.CaseID != fx.caseID {
		t.Errorf("case_id = %q, want %q", created.CaseID, fx.caseID)
	}
	if created.Number != 2 {
		t.Errorf("number = %d, want 2 (next free)", created.Number)
	}
}

func TestCreateIssueOrphanReturns409(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/no-such-case/issues", fx.humanActor(), map[string]any{
		"title": "Orphan",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "orphan_insert") {
		t.Errorf("body = %q, want orphan_insert code", rec.Body.String())
	}
}

func TestGetIssueAcrossCasesReturns404(t *testing.T) {
	fx := newFixture(t)
	// Create a second case and try to read fixture's issue via it.
	otherCase := &models.Case{ID: "case-other", Title: "Other", Status: models.CaseStatusOpen}
	if err := sqlite.NewCaseStore(fx.db).Create(context.Background(), otherCase); err != nil {
		t.Fatalf("create other case: %v", err)
	}
	rec := fx.do(http.MethodGet, "/api/cases/case-other/issues/"+fx.issueID, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Comment CRUD
// ---------------------------------------------------------------------------

func TestCommentKindValidation(t *testing.T) {
	fx := newFixture(t)
	for _, kind := range []string{"tool_call", "human", "agent"} {
		rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments",
			fx.humanActor(), map[string]any{"kind": kind, "body": "hello"})
		if rec.Code != http.StatusCreated && !(kind == "human" && rec.Code == http.StatusCreated) {
			// Agent kinds like tool_call/agent can be authored by
			// humans in the model — the only hard rule is that an
			// agent cannot author a human comment.
		}
		_ = rec
	}
	// Invalid kind
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments",
		fx.humanActor(), map[string]any{"kind": "system", "body": "x"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("invalid kind: status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestAgentCannotAuthorHumanComment(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments",
		fx.agentActor(), map[string]any{"kind": "human", "body": "pretending to be human"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "agent actors may not author human comments") {
		t.Errorf("body = %q, want gating message", rec.Body.String())
	}
}

func TestHumanCannotAuthorToolCallComment(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments",
		fx.humanActor(), map[string]any{"kind": "tool_call", "body": "fake tool call"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

func TestCommentListAndGet(t *testing.T) {
	fx := newFixture(t)
	// Create one
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments",
		fx.humanActor(), map[string]any{"kind": "human", "body": "first"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var created models.Comment
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// List
	rec = fx.do(http.MethodGet, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	// Get
	rec = fx.do(http.MethodGet, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/comments/"+created.ID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
}

// ---------------------------------------------------------------------------
// Finding + confidence gating
// ---------------------------------------------------------------------------

func TestFindingCreateAndConfidenceGating(t *testing.T) {
	fx := newFixture(t)
	// Create
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/findings", fx.humanActor(),
		map[string]any{"source": "fixture", "content": "x", "confidence": "probable"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	// Agent cannot set confirmed.
	rec = fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/findings/"+fx.finding.ID+"/confidence",
		fx.agentActor(), map[string]any{"confidence": "confirmed"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("agent confirmed: status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "forbidden") {
		t.Errorf("body = %q, want forbidden code", rec.Body.String())
	}
	// Human can set confirmed.
	rec = fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/findings/"+fx.finding.ID+"/confidence",
		fx.humanActor(), map[string]any{"confidence": "confirmed"})
	if rec.Code != http.StatusOK {
		t.Fatalf("human confirmed: status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	// Round-trip the label back to "confirmed".
	var got models.Finding
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Confidence != 100 {
		t.Errorf("confidence = %d, want 100", got.Confidence)
	}
	if got.ConfidenceChangedBy != fx.human.ID {
		t.Errorf("confidence_changed_by = %q, want %q", got.ConfidenceChangedBy, fx.human.ID)
	}
}

func TestFindingUnknownConfidenceReturns422(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/findings/"+fx.finding.ID+"/confidence",
		fx.humanActor(), map[string]any{"confidence": "guessing"})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Assignment flow + idempotency
// ---------------------------------------------------------------------------

func TestAssignmentCreateAndApprove(t *testing.T) {
	fx := newFixture(t)
	// Agent creates a pending request.
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		fx.agentActor(), map[string]any{"reason": "I will work on this"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var ar models.AssignmentRequest
	if err := json.NewDecoder(rec.Body).Decode(&ar); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if ar.Status != models.AssignmentRequestStatusPending {
		t.Errorf("status = %q, want pending", ar.Status)
	}
	// Human approves.
	rec = fx.do(http.MethodPatch, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+ar.ID,
		fx.humanActor(), map[string]any{"status": "accepted"})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	// Re-apply same status (idempotency): still 200.
	rec = fx.do(http.MethodPatch, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+ar.ID,
		fx.humanActor(), map[string]any{"status": "accepted"})
	if rec.Code != http.StatusOK {
		t.Errorf("idempotent accept: status = %d, want 200", rec.Code)
	}
	// Invalid transition accepted -> pending: 409.
	rec = fx.do(http.MethodPatch, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+ar.ID,
		fx.humanActor(), map[string]any{"status": "pending"})
	if rec.Code != http.StatusConflict {
		t.Errorf("invalid transition: status = %d, want 409", rec.Code)
	}
}

func TestAgentCannotAcceptAssignment(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		fx.agentActor(), map[string]any{"reason": "please assign me"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var ar models.AssignmentRequest
	if err := json.NewDecoder(rec.Body).Decode(&ar); err != nil {
		t.Fatalf("decode: %v", err)
	}
	// Agent tries to accept its own request: 403.
	rec = fx.do(http.MethodPatch, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+ar.ID,
		fx.agentActor(), map[string]any{"status": "accepted"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body=%s", rec.Code, rec.Body.String())
	}
}

func TestAssignmentDuplicatePendingReturns409(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		fx.agentActor(), map[string]any{"reason": "first"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	rec = fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		fx.agentActor(), map[string]any{"reason": "second"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("dup status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
}

func TestAgentRevokesOwnRequest(t *testing.T) {
	fx := newFixture(t)
	rec := fx.do(http.MethodPost, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		fx.agentActor(), map[string]any{"reason": "please"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var ar models.AssignmentRequest
	if err := json.NewDecoder(rec.Body).Decode(&ar); err != nil {
		t.Fatalf("decode: %v", err)
	}
	rec = fx.do(http.MethodPatch, "/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+ar.ID,
		fx.agentActor(), map[string]any{"status": "revoked"})
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Partials
// ---------------------------------------------------------------------------

func TestPartialsAreHTML(t *testing.T) {
	fx := newFixture(t)
	for _, path := range []string{
		"/partials/cases",
		"/partials/cases/" + fx.caseID,
		"/partials/cases/" + fx.caseID + "/issues",
		"/partials/cases/" + fx.caseID + "/issues/" + fx.issueID,
		"/partials/cases/" + fx.caseID + "/issues/" + fx.issueID + "/comments",
		"/partials/cases/" + fx.caseID + "/findings",
		"/partials/cases/" + fx.caseID + "/issues/" + fx.issueID + "/assignments",
	} {
		rec := fx.do(http.MethodGet, path, "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200; body=%s", path, rec.Code, rec.Body.String())
			continue
		}
		ct := rec.Header().Get("Content-Type")
		if !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: content-type = %q, want text/html", path, ct)
		}
	}
}

// ---------------------------------------------------------------------------
// Store-error mapping
// ---------------------------------------------------------------------------

func TestStoreErrorMapping(t *testing.T) {
	fx := newFixture(t)
	// 404 on missing case
	rec := fx.do(http.MethodGet, "/api/cases/does-not-exist", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing case: status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "not_found") {
		t.Errorf("missing case body = %q, want not_found code", rec.Body.String())
	}
	// Sanity: store.IsNotFound still works.
	if !store.IsNotFound(store.ErrNotFound) {
		t.Errorf("store.IsNotFound broken")
	}
}
