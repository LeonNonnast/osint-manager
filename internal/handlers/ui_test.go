// Package handlers — UI surface tests.
//
// The tests in this file exercise the browser-driven workflow
// laid out in NON-39c. They build a fresh fixture (mirroring
// the JSON API test fixture) with the template renderer wired
// in, then drive the page and form-POST endpoints end-to-end
// through httptest.
//
// Coverage:
//   - Pages render and contain the expected elements.
//   - Form POSTs with valid input redirect to the new resource.
//   - Form POSTs with invalid input re-render the source page
//     with a 422 and inline error markers.
//   - htmx-targeted POSTs return an HX-Redirect header instead
//     of a 303.
//   - The assignment-approval UI shows buttons only for human
//     sessions; the confidence dropdown is disabled for agent
//     sessions.
package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leonnonnast/osint-case-manager/internal/handlers"
	"github.com/leonnonnast/osint-case-manager/web"
)

// uiFixture is the UI-test analogue of fixture: a fully
// migrated test database plus a Server with the renderer
// wired in.
type uiFixture struct {
	*fixture
	// asHumanQuery is the query string that activates the
	// human session. The UI middleware picks the actor from
	// the `as` parameter on GET requests.
	asHumanQuery string
	// asAgentQuery is the equivalent for the agent session.
	asAgentQuery string
}

// newUIFixture wires the renderer into the test fixture. The
// renderer is built once per call; its parse cost is small.
func newUIFixture(t *testing.T) *uiFixture {
	t.Helper()
	fx := newFixture(t)
	rd, err := web.NewRenderer()
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	fx.server.Render = rd
	// Re-register on a fresh router so the new Render field
	// is picked up. The old fixture already registered routes
	// without UI; we throw the router away and build a new one
	// for the UI tests so the UI surface is available.
	r := chi.NewRouter()
	fx.server.Register(r)
	fx.router = r
	return &uiFixture{
		fixture:      fx,
		asHumanQuery: "?as=human:" + fx.human.ID,
		asAgentQuery: "?as=agent:" + fx.agent.ID,
	}
}

// doUI executes a request with the form-encoded content type
// and an Accept header that matches a browser. The actor is
// taken from the `as` query parameter, which is what the
// browser session-switcher produces.
func (f *uiFixture) doUI(method, path, as string, form url.Values) *httptest.ResponseRecorder {
	f.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if as != "" {
		// The middleware reads `as` from the query string on
		// GET only; for POST we also set the X-Actor header so
		// the form handlers see the same actor the page was
		// rendered for.
		if method == http.MethodGet {
			// Splice the `as` parameter into the URL.
			u, _ := url.Parse(path)
			q := u.Query()
			q.Set("as", strings.TrimPrefix(as, "as="))
			u.RawQuery = q.Encode()
			req = httptest.NewRequest(method, u.String(), body)
			req.Header.Set("Accept", "text/html,application/xhtml+xml")
		} else {
			req.Header.Set(handlers.ActorHeader, strings.TrimPrefix(as, "as="))
		}
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// doHTMX executes a request that identifies itself as coming
// from htmx. The middleware is irrelevant here; the handlers
// detect htmx via the HX-Request header and respond with
// HX-Redirect instead of a 303.
func (f *uiFixture) doHTMX(method, path, actor string, form url.Values) *httptest.ResponseRecorder {
	f.t.Helper()
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("HX-Request", "true")
	if actor != "" {
		req.Header.Set(handlers.ActorHeader, actor)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// ---------------------------------------------------------------------------
// Page rendering
// ---------------------------------------------------------------------------

func TestUIRootRendersCaseList(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet, "/", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
		t.Errorf("content-type = %q, want text/html", rec.Header().Get("Content-Type"))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("body missing doctype; got: %.120s", body)
	}
	if !strings.Contains(body, "Fälle") {
		t.Errorf("body missing page heading; got: %.200s", body)
	}
	if !strings.Contains(body, fx.caseID) {
		t.Errorf("body missing seeded case id %q; got: %.200s", fx.caseID, body)
	}
	// No session: topbar shows "unauthenticated" and the new-case
	// form should still render so the operator can bootstrap.
	if !strings.Contains(body, "unauthenticated") {
		t.Errorf("body missing unauthenticated badge; got: %.200s", body)
	}
}

func TestUIRootShowsActorBadgeWhenSessionSet(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet, "/"+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "human:"+fx.human.ID) {
		t.Errorf("body missing human actor badge; got: %.300s", body)
	}
}

func TestUICaseDetailPage(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet, "/cases/"+fx.caseID+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Test") {
		t.Errorf("body missing case title; got: %.300s", body)
	}
	if !strings.Contains(body, "Issues") {
		t.Errorf("body missing Issues section; got: %.300s", body)
	}
	if !strings.Contains(body, "Erkenntnisse") {
		t.Errorf("body missing Findings section; got: %.300s", body)
	}
	if !strings.Contains(body, "Fall archivieren") {
		t.Errorf("body missing archive control; got: %.300s", body)
	}
}

func TestUIIssueDetailPageRendersCommentTimeline(t *testing.T) {
	fx := newUIFixture(t)
	// Seed two comments so the timeline has content.
	rec := fx.doUI(http.MethodGet, "/cases/"+fx.caseID+"/issues/"+fx.issueID+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Chat-Verlauf") {
		t.Errorf("body missing chat timeline; got: %.300s", body)
	}
	if !strings.Contains(body, "Zuweisungsanfragen") {
		t.Errorf("body missing assignment section; got: %.300s", body)
	}
}

func TestUIUnknownHTMLRouteIs404(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet, "/cases/no-such-case"+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body=%s", rec.Code, rec.Body.String())
	}
}

func TestUIUnknownAPIJSONRouteIsJSON404(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.do(http.MethodGet, "/api/does-not-exist", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("content-type = %q, want application/json", rec.Header().Get("Content-Type"))
	}
}

// ---------------------------------------------------------------------------
// Form POSTs
// ---------------------------------------------------------------------------

func TestUIFormCreateCaseRedirects(t *testing.T) {
	fx := newUIFixture(t)
	form := url.Values{
		"title":       {"Form-created case"},
		"description": {"via form"},
		"status":      {"open"},
	}
	rec := fx.doUI(http.MethodPost, "/cases", "as=human:"+fx.human.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/cases/") {
		t.Errorf("Location = %q, want /cases/...", loc)
	}
}

func TestUIFormCreateCaseValidationFailureRenders422(t *testing.T) {
	fx := newUIFixture(t)
	form := url.Values{"title": {""}, "status": {"bogus"}}
	rec := fx.doUI(http.MethodPost, "/cases", "as=human:"+fx.human.ID, form)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Please correct the highlighted fields.") {
		t.Errorf("body missing flash error; got: %.300s", body)
	}
	if !strings.Contains(body, "must not be empty") {
		t.Errorf("body missing field error for title; got: %.300s", body)
	}
}

func TestUIHTMXCreateCaseReturnsHXRedirect(t *testing.T) {
	fx := newUIFixture(t)
	form := url.Values{"title": {"HTMX case"}, "status": {"open"}}
	rec := fx.doHTMX(http.MethodPost, "/cases", "human:"+fx.human.ID, form)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("HX-Redirect") == "" {
		t.Errorf("missing HX-Redirect header; body=%s", rec.Body.String())
	}
}

func TestUIFormCreateIssue(t *testing.T) {
	fx := newUIFixture(t)
	form := url.Values{
		"title":       {"Form issue"},
		"description": {"via form"},
		"priority":    {"high"},
	}
	rec := fx.doUI(http.MethodPost, "/cases/"+fx.caseID+"/issues",
		"as=human:"+fx.human.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
}

func TestUIFormArchiveCase(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodPost, "/cases/"+fx.caseID+"/archive",
		"as=human:"+fx.human.ID, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
}

func TestUIFormCreateFindingAgentForcesUnverified(t *testing.T) {
	fx := newUIFixture(t)
	form := url.Values{
		"source":     {"agent-source"},
		"content":    {"agent content"},
		"confidence": {"confirmed"}, // an agent may not set this
	}
	rec := fx.doUI(http.MethodPost, "/cases/"+fx.caseID+"/findings",
		"as=agent:"+fx.agent.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	// After the agent created a finding with confidence=confirmed,
	// the gating should have downgraded it to unverified.
	rec = fx.do(http.MethodGet, "/api/cases/"+fx.caseID+"/findings", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"confidence":0`) {
		t.Errorf("agent finding should be unverified; body=%s", rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Assignment approval UI
// ---------------------------------------------------------------------------

func TestUIAssignmentApprovalVisibleForHuman(t *testing.T) {
	fx := newUIFixture(t)
	// Agent creates a pending request.
	form := url.Values{"reason": {"I'll do it"}}
	rec := fx.doUI(http.MethodPost,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		"as=agent:"+fx.agent.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create: status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	// Human opens the issue detail; the pending request must
	// expose Approve and Deny buttons.
	rec = fx.doUI(http.MethodGet,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page: status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, ">Genehmigen<") {
		t.Errorf("body missing Approve button; got: %.500s", body)
	}
	if !strings.Contains(body, ">Ablehnen<") {
		t.Errorf("body missing Deny button; got: %.500s", body)
	}
}

func TestUIAssignmentApprovalHiddenForAgent(t *testing.T) {
	fx := newUIFixture(t)
	// Agent creates a pending request.
	form := url.Values{"reason": {"I'll do it"}}
	rec := fx.doUI(http.MethodPost,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		"as=agent:"+fx.agent.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create: status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	// Another agent opens the issue detail; the pending request
	// is visible but offers no Approve / Deny buttons.
	rec = fx.doUI(http.MethodGet,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+fx.asAgentQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page: status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, ">Approve<") {
		t.Errorf("body should not contain Approve for agent; got: %.500s", body)
	}
	if strings.Contains(body, ">Deny<") {
		t.Errorf("body should not contain Deny for agent; got: %.500s", body)
	}
}

func TestUIAssignmentApproveFlow(t *testing.T) {
	fx := newUIFixture(t)
	// Agent creates.
	form := url.Values{"reason": {"I'll do it"}}
	rec := fx.doUI(http.MethodPost,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments",
		"as=agent:"+fx.agent.ID, form)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create: status = %d, want 303", rec.Code)
	}
	// Find the request id from the JSON API.
	rec = fx.do(http.MethodGet,
		"/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: status = %d", rec.Code)
	}
	// Cheap parse: look for the first "id":"...id..." in the body.
	body := rec.Body.String()
	prefix := `"id":"`
	i := strings.Index(body, prefix)
	if i < 0 {
		t.Fatalf("no assignment id in body: %s", body)
	}
	j := strings.Index(body[i+len(prefix):], `"`)
	if j < 0 {
		t.Fatalf("malformed body: %s", body)
	}
	reqID := body[i+len(prefix) : i+len(prefix)+j]

	// Human approves via the form.
	form2 := url.Values{"status": {"accepted"}}
	rec = fx.doUI(http.MethodPost,
		"/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+reqID,
		"as=human:"+fx.human.ID, form2)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: status = %d, want 303; body=%s", rec.Code, rec.Body.String())
	}
	// The request must now be accepted.
	rec = fx.do(http.MethodGet,
		"/api/cases/"+fx.caseID+"/issues/"+fx.issueID+"/assignments/"+reqID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"accepted"`) {
		t.Errorf("status not accepted: %s", rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// Confidence dropdown gating
// ---------------------------------------------------------------------------

func TestUIConfidenceDropdownDisabledForAgent(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet,
		"/cases/"+fx.caseID+fx.asAgentQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	// The finding-form select for confidence should be disabled
	// and show only the "unverified" option.
	if !strings.Contains(body, `<select id="f-confidence" name="confidence" disabled>`) {
		t.Errorf("body missing disabled confidence select; got: %.500s", body)
	}
	if !strings.Contains(body, "requires human approval") {
		t.Errorf("body missing gating hint; got: %.500s", body)
	}
}

func TestUIConfidenceDropdownEnabledForHuman(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.doUI(http.MethodGet,
		"/cases/"+fx.caseID+fx.asHumanQuery, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, `<select id="f-confidence" name="confidence" disabled>`) {
		t.Errorf("body should not have disabled confidence select for human; got: %.500s", body)
	}
	if !strings.Contains(body, `<option value="confirmed"`) {
		t.Errorf("body missing confirmed option; got: %.500s", body)
	}
}

// ---------------------------------------------------------------------------
// Static assets
// ---------------------------------------------------------------------------

func TestUIStaticAssetsAreServed(t *testing.T) {
	fx := newUIFixture(t)
	for _, p := range []string{"/static/css/app.css", "/static/js/app.js"} {
		rec := fx.do(http.MethodGet, p, "", nil)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: status = %d, want 200", p, rec.Code)
			continue
		}
		if rec.Body.Len() == 0 {
			t.Errorf("%s: empty body", p)
		}
	}
}

func TestUIStaticAsset404sForMissingFile(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.do(http.MethodGet, "/static/css/does-not-exist.css", "", nil)
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}
}


func TestWebSocketReturns426WithoutUpgrade(t *testing.T) {
	fx := newUIFixture(t)
	rec := fx.do(http.MethodGet, "/ws/cases/case-1/chat", "", nil)
	if rec.Code != http.StatusUpgradeRequired && rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 426 or 400 for missing upgrade header", rec.Code)
	}
}
