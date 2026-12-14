package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// changeReqPermissions are what the change requests' tests give the
// approver: the requests' read and proposal, the versions' read, the
// suites' capture and the operations' read. Activation is left to the
// stubbed tests: an approved request needs another person's approval.
var changeReqPermissions = []string{permReadConfig, permChangeReqPropose, permReadConfigVersions, permChangeReqSuites, permReadOperations}

// changeReqCount is how many change requests the tenant holds.
func changeReqCount(t *testing.T, f fixture.Env) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM config.change_request WHERE tenant_id = $1`, []any{f.Tenant.ID}, &n)
	return n
}

// TestChangeRequests: against the real API, the approver opens a new
// change request on the active configuration, saves it as a draft and
// sends the same form again (one draft), edits its title, is told that
// submitting a proposal equal to its base changes nothing, simulates it
// and watches the simulation wait, and withdraws it with a reason; then
// captures a regression suite and reads it. Each route calls only the
// operations its inventory lists.
func TestChangeRequests(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: changeReqPermissions, seed: func(fixture.Env) {}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		weigh(t, path, r)
		return p
	}
	get("GET /change-requests", ui.ChangeRequestsPath, "No change request in this status.", "New change request")
	form := get("GET /change-requests/new", ui.NewChangeRequestPath, "New change request", "Save the draft")
	sent := changeReqFieldsOf(form, ui.NewChangeRequestPath, url.Values{ui.FieldChangeReqTitle: {"Review the limits"},
		ui.FieldChangeReqRationale: {"Year-end review"}, ui.FieldChangeReqBase: {field(form.form(ui.NewChangeRequestPath), ui.FieldChangeReqBase)},
		ui.FieldChangeReqProposed: {changeReqTextarea(t, form)}})
	r := b.do(http.MethodPost, ui.NewChangeRequestPath, sent)
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=created") {
		t.Fatalf("created: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /change-requests/new", rec.take())
	// The document's sections reach the API in the generated client's map
	// order, which the API's comparison of a JSON body does not mind:
	// each time the same form is sent again, its first answer is
	// replayed, and there is one draft.
	for i := range resends {
		if again := b.do(http.MethodPost, ui.NewChangeRequestPath, sent); again.status != http.StatusSeeOther || again.location() != r.location() {
			t.Errorf("sent again (%d): got %d to %q, want the same draft %q", i+1, again.status, again.location(), r.location())
		}
	}
	rec.take()
	if got := changeReqCount(t, s.f); got != 1 {
		t.Errorf("sent twice: got %d requests, want 1", got)
	}
	page := strings.TrimSuffix(r.location(), "?done=created")
	id := strings.TrimPrefix(page, ui.ChangeRequestsPath+"/")
	get("GET /change-requests/{id}", r.location(), "The draft was created.", "Review the limits", "Year-end review", "Drafts")

	edit := ui.ChangeReqPart(id, ui.ChangeReqEdit)
	ef := get("GET /change-requests/{id}/edit", edit, "Edit the draft", "Year-end review")
	holds(t, "the edit form", field(ef.form(edit), ui.FieldChangeReqTitle), "Review the limits")
	r = b.do(http.MethodPost, edit, changeReqFieldsOf(ef, edit, url.Values{ui.FieldChangeReqTitle: {"Review the approval limits"},
		ui.FieldChangeReqBase: {field(ef.form(edit), ui.FieldChangeReqBase)}, ui.FieldChangeReqProposed: {changeReqTextarea(t, ef)}}))
	if r.location() != page+"?done=updated" {
		t.Fatalf("updated: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /change-requests/{id}/edit", rec.take())
	doc := get("GET /change-requests/{id}", r.location(), "The draft was saved.", "Review the approval limits")

	submit := ui.ChangeReqPart(id, ui.ChangeReqSubmit)
	r = b.do(http.MethodPost, submit, changeReqFieldsOf(doc, submit, nil))
	if r.status < http.StatusBadRequest {
		t.Fatalf("submitted unchanged: got %d to %q, want the API's refusal", r.status, r.location())
	}
	holds(t, "submitted unchanged", r.page(t).mainText(), "The request was not submitted", "config.no_changes")
	inventoried(t, "POST /change-requests/{id}/submit", rec.take())

	doc = get("GET /change-requests/{id}", page)
	simulate := ui.ChangeReqPart(id, ui.ChangeReqSimulate)
	r = b.do(http.MethodPost, simulate, changeReqFieldsOf(doc, simulate, nil))
	if r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), ui.ChangeReqPart(id, ui.ChangeReqSimulations)+"/") {
		t.Fatalf("simulated: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /change-requests/{id}/simulate", rec.take())
	sim := r.location()
	get("GET /change-requests/{id}/simulations/{operation}", sim, "The simulation is running")
	operation := strings.TrimPrefix(sim, ui.ChangeReqPart(id, ui.ChangeReqSimulations)+"/")
	if poll := b.get(ui.ChangeReqSimulationStatusPath(id, operation), "HX-Request", "true"); poll.status != http.StatusNoContent &&
		poll.header.Get("HX-Redirect") != sim {
		t.Errorf("polled: got %d, want 204 or the page loaded again", poll.status)
	}
	rec.take()

	doc = get("GET /change-requests/{id}", page)
	withdraw := ui.ChangeReqPart(id, ui.ChangeReqWithdraw)
	r = b.do(http.MethodPost, withdraw, changeReqFieldsOf(doc, withdraw, url.Values{ui.FieldChangeReqReason: {"Not needed this year"}}))
	if r.location() != page+"?done=withdrawn" {
		t.Fatalf("withdrawn: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /change-requests/{id}/withdraw", rec.take())
	get("GET /change-requests/{id}", r.location(), "The request was withdrawn.", "Withdrawn")
	get("GET /change-requests", ui.ChangeRequestsFor(url.Values{ui.FieldStatus: {"withdrawn"}}), "Review the approval limits")

	get("GET /regression-suites", ui.RegressionSuitesPath, "No regression suite captured.", "Capture a suite")
	sf := get("GET /regression-suites/new", ui.NewRegressionSuitePath, "Capture a regression suite")
	r = b.do(http.MethodPost, ui.NewRegressionSuitePath, changeReqFieldsOf(sf, ui.NewRegressionSuitePath, url.Values{
		ui.FieldChangeReqName: {"Before the review"}, ui.FieldChangeReqWindow: {"30"}, ui.FieldChangeReqEmpty: {"true"}}))
	if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done=captured") {
		t.Fatalf("captured: got %d to %q: %s", r.status, r.location(), r.body)
	}
	inventoried(t, "POST /regression-suites/new", rec.take())
	get("GET /regression-suites/{id}", r.location(), "The suite was captured", "Before the review")
	get("GET /regression-suites", ui.RegressionSuitesPath, "Before the review")
}

// changeReqTextarea is the proposed configuration as the form holds it.
func changeReqTextarea(t *testing.T, p page) string {
	t.Helper()
	for _, n := range p.all("textarea", "") {
		if attrOf(n, "name") == ui.FieldChangeReqProposed {
			return text(n)
		}
	}
	t.Fatalf("no proposed configuration in %s", p.raw)
	return ""
}
