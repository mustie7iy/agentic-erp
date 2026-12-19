package web

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// oversightStub is a stub API holding the stack's person (perms are
// their permissions), a company, a running job, a check of the audit
// chain whose result is set by the tests, and an export whose answer the
// tests set. job is the running job's id and export the export's.
type oversightStub struct {
	st          *stubbed
	perms       atomic.Value
	company     uuid.UUID
	job, export uuid.UUID
	who         uuid.UUID
}

// newOversightStub is the stub behind a signed-in browser.
func newOversightStub(t *testing.T) (*oversightStub, *browser) {
	t.Helper()
	o := &oversightStub{company: uuid.New(), job: uuid.New(), export: uuid.New(), who: uuid.New()}
	o.perms.Store(slices.Concat(oversightPerms, []string{permReadCompanies}))
	o.st = &stubbed{routes: o.routes()}
	_, b, _ := stubStack(t, o.st)
	return o, b
}

// oversightJobJSON is a job of the kind and status with its total and
// what it left besides (result or error members, or "").
func oversightJobJSON(id, by uuid.UUID, kind, status, total, rest string) string {
	return fmt.Sprintf(`{"id":%q,"kind":%q,"status":%q,"progress":{"done":4,"total":%s},"resource":null,"version":3,
		"created_at":"2026-12-17T10:00:00Z","created_by":%q,"updated_at":"2026-12-17T10:05:00Z","updated_by":%q%s}`, id, kind, status, total, by, by, rest)
}

// oversightExportJSON is an export of the company in the status with
// what it holds besides (rest, or "").
func oversightExportJSON(id, company uuid.UUID, status, rest string) string {
	return fmt.Sprintf(`{"id":%q,"companies":[{"legal_entity_id":%q,"company_code":"1000"}],"from":"2026-11-01","to":"2026-11-30",
		"with_client_addresses":false,"status":%q,"files":[],"requested_by":%q,"requested_by_name":"Aldo Auditor",
		"created_at":"2026-12-17T10:00:00Z","updated_at":"2026-12-17T10:00:00Z"%s}`, id, company, status, uuid.New(), rest)
}

// routes are the stub's answers by method and path.
func (o *oversightStub) routes() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) {
			answer(200, meJSON(o.perms.Load().([]string)...))(w, r)
		},
		"GET /v1/principal-names": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"display_name":"Avery","kind":"human"}]}`, o.who)),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(o.company, "1000", "Maple", "CA", "CAD")+`]}`),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-12-17","time_zone":"America/Toronto"}`, o.company)),
		"GET /v1/operations": answer(200, `{"items":[`+oversightJobJSON(o.job, o.who, "mrp.run", "running", "10", "")+`,`+
			oversightJobJSON(uuid.New(), o.who, "x.y", "paused", "null", "")+`],"next_page_token":"n2"}`),
		"GET /v1/operations/": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"3"`)
			answer(200, oversightJobJSON(o.job, o.who, "mrp.run", "running", "10", ""))(w, r)
		},
		"POST /v1/operations/": answer(200, oversightJobJSON(o.job, o.who, "mrp.run", "cancelled", "10", "")),
		"GET /v1/audit-evidence-exports": answer(200, `{"items":[`+oversightExportJSON(o.export, o.company, "failed", `,"failure_code":"x.y"`)+
			`],"next_page_token":"n2"}`),
		"GET /v1/audit-evidence-exports/": answer(200, oversightExportJSON(o.export, o.company, "failed", `,"failure_code":"audit.evidence_too_large"`)),
		"POST /v1/audit-evidence-exports": answer(201, oversightExportJSON(o.export, o.company, "queued", "")),
		"POST /v1/audit-events:verify":    answer(202, oversightJobJSON(o.job, o.who, "audit.verify", "succeeded", "null", "")),
	}
}

// set answers method and path with h.
func (o *oversightStub) set(route string, h http.HandlerFunc) { o.st.routes[route] = h }

// TestOversightJobsStubbed: the list shows each job with its kind in words
// (one the workspace does not know by its code), its progress of a total
// and the next page, sent the filters asked; a status that is none is
// refused before the API is asked; the list refused is explained, the API
// down fails the page.
func TestOversightJobsStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list":   {"/operations?page=n1&kind=mrp.run&status=running", http.StatusOK, []string{"Planning run", "x.y", "4 of 10", "Avery", "page=n2"}},
		"bad status": {"/operations?status=lost", http.StatusBadRequest, []string{"The background jobs cannot be shown"}},
	})
	for key, value := range map[string]string{"page_token": "n1", "kind": "mrp.run", "status": "running"} {
		if !o.st.queried(key, value) {
			t.Errorf("the list: got no %s=%s, want it sent", key, value)
		}
	}
	o.set("GET /v1/operations", answer(403, problemJSON(403, "identity.permission_missing")))
	r := b.get("/operations")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The background jobs cannot be shown")
	o.set("GET /v1/operations", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.get("/operations"), http.StatusServiceUnavailable)
}

// queried is whether a call the stub answered had the query's key and
// value.
func (st *stubbed) queried(key, value string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, q := range st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// TestOversightJobStubbed: a running job's page offers its cancellation
// to a person who may cancel and not to one who may not, and its poll
// answers 204; once ended the poll sends the page again; a check's
// verdict with the first number not verified, a check's result of another
// shape and another kind's result are shown member by member; a failed
// job says why; not found, no id, refused and down.
func TestOversightJobStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	page := ui.OversightJobPath(o.job.String())
	holds(t, "running", b.get(page).page(t).raw, `action="`+page+`/cancel"`, "Planning run", "4 of 10", "Avery")
	if r := b.get(ui.OversightJobStatusPath(o.job.String()), "HX-Request", "true"); r.status != http.StatusNoContent {
		t.Errorf("the poll: got %d, want 204", r.status)
	}
	o.perms.Store([]string{permReadOperations})
	if p := b.get(page).page(t); strings.Contains(p.raw, "/cancel") {
		t.Error("a reader: got the cancellation, want none")
	}
	cases := map[string]struct {
		kind, rest string
		wants      []string
	}{
		"broken":  {"audit.verify", `,"result":{"verified":false,"last_seq":9,"checked":9,"anchors_checked":1,"first_broken_seq":7}`, []string{"Not verified", "First number not verified"}},
		"no seq":  {"audit.verify", `,"result":{"verified":true,"last_seq":9,"checked":9,"anchors_checked":1,"first_broken_seq":"x"}`, []string{"first_broken_seq"}},
		"shape":   {"audit.verify", `,"result":{"verified":"yes"}`, []string{"verified", `"yes"`}},
		"another": {"x.y", `,"result":{"count":3}`, []string{"count", "3"}},
		"failed":  {"mrp.run", `,"error":{"type":"about:blank","title":"Stubbed","status":403,"code":"identity.principal_blocked"}`, []string{"The job failed"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			o.set("GET /v1/operations/", answer(200, oversightJobJSON(o.job, o.who, tc.kind, "succeeded", "null", tc.rest)))
			holds(t, name, b.get(page).page(t).mainText(), tc.wants...)
		})
	}
	poll := b.get(ui.OversightJobStatusPath(o.job.String()), "HX-Request", "true")
	if got := poll.header.Get("HX-Redirect"); got != page {
		t.Errorf("the poll once ended: got HX-Redirect %q, want %q", got, page)
	}
	checkCostPlanPages(t, b, map[string]costPlanCheck{"no id": {"/operations/x", http.StatusNotFound, nil}})
	o.set("GET /v1/operations/", answer(404, problemJSON(404, "request.not_found")))
	status(t, "not found", b.get(page), http.StatusNotFound)
	o.set("GET /v1/operations/", answer(403, problemJSON(403, "identity.permission_missing")))
	holds(t, "refused", b.get(page).page(t).mainText(), "The background job cannot be shown")
	o.set("GET /v1/operations/", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.get(page), http.StatusServiceUnavailable)
}

// TestOversightCancelStubbed: the cancellation sends the version read
// when it is sent under the form's key and leads back to the job;
// refused, the job is drawn as it now stands with why; the job unread, the
// API down, a form without its key and no id.
func TestOversightCancelStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	page := ui.OversightJobPath(o.job.String())
	action := ui.OversightJobCancelPath(o.job.String())
	form := formValues(formTo(b.get(page).page(t), action))
	var match atomic.Value
	o.set("POST /v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		match.Store(r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key"))
		answer(200, oversightJobJSON(o.job, o.who, "mrp.run", "cancelled", "10", ""))(w, r)
	})
	r := b.do(http.MethodPost, action, form)
	if r.status != http.StatusSeeOther || r.location() != page+"?done=cancelled" {
		t.Errorf("done: got %d to %q, want 303 to the job", r.status, r.location())
	}
	if got, want := match.Load(), `"3" `+form.Get(ui.FieldIdempotency); got != want {
		t.Errorf("done: got If-Match and key %q, want %q", got, want)
	}
	o.set("POST /v1/operations/", answer(409, problemJSON(409, "platform.operation_not_cancellable")))
	r = b.do(http.MethodPost, action, form)
	status(t, "ended", r, http.StatusConflict)
	holds(t, "ended", r.page(t).mainText(), "The job was not cancelled", "The job has ended")
	o.set("POST /v1/operations/", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.do(http.MethodPost, action, form), http.StatusServiceUnavailable)
	o.set("GET /v1/operations/", answer(404, problemJSON(404, "request.not_found")))
	status(t, "unread", b.do(http.MethodPost, action, form), http.StatusNotFound)
	status(t, "no id", b.do(http.MethodPost, "/operations/x/cancel", form), http.StatusNotFound)
	form.Del(ui.FieldIdempotency)
	status(t, "no key", b.do(http.MethodPost, action, form), http.StatusBadRequest)
}

// TestOversightExportsStubbed: the list shows each export with its
// companies, period, status and who asked, and the next page, sent the
// filters asked; the ways on show only to a person who may; filters that
// are none are refused before the API is asked; refused and down.
func TestOversightExportsStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	filtered := "/audit-exports?status=failed&legal_entity_id=" + o.company.String() + "&page=n1"
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list":    {filtered, http.StatusOK, []string{"1000", "Failed", "Aldo Auditor", "Maple", `href="/audit-exports/new"`, `href="/audit-exports/verify"`, "page=n2"}},
		"bad status":  {"/audit-exports?status=lost", http.StatusBadRequest, nil},
		"bad company": {"/audit-exports?legal_entity_id=x", http.StatusBadRequest, nil},
	})
	if !o.st.queried("legal_entity_id", o.company.String()) || !o.st.queried("status", "failed") {
		t.Error("the list: got the filters unsent, want them sent")
	}
	o.perms.Store([]string{permOversightExport})
	if p := b.get("/audit-exports").page(t); strings.Contains(p.raw, `href="/audit-exports/verify"`) {
		t.Error("no check's permission: got the way to check the chain, want none")
	}
	o.perms.Store([]string{permOversightVerify})
	if p := b.get("/audit-exports").page(t); strings.Contains(p.raw, `href="/audit-exports/new"`) {
		t.Error("no export's permission: got the way to request one, want none")
	}
	o.set("GET /v1/audit-evidence-exports", answer(403, problemJSON(403, "identity.permission_missing")))
	holds(t, "refused", b.get("/audit-exports").page(t).mainText(), "The audit evidence exports cannot be shown")
	o.set("GET /v1/audit-evidence-exports", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.get("/audit-exports"), http.StatusServiceUnavailable)
}

// TestOversightExportStubbed: a failed export says why in words, or by
// its code where the workspace has none; a completed one with a broken
// chain says where it broke; its file refused is said on a page of its
// own with the way back, a file under a name a download may not hold is
// downloaded under the export's id; not found, no id, refused and down.
func TestOversightExportStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	page := ui.OversightExportPath(o.export.String())
	holds(t, "failed", b.get(page).page(t).mainText(), "The export failed", "too many records")
	o.set("GET /v1/audit-evidence-exports/", answer(200, oversightExportJSON(o.export, o.company, "failed", `,"failure_code":"x.y"`)))
	holds(t, "failed, no words", b.get(page).page(t).mainText(), "x.y")
	o.set("GET /v1/audit-evidence-exports/", answer(200, oversightExportJSON(o.export, o.company, "completed",
		`,"audit_event_count":1,"chain":{"verified":false,"last_seq":9,"checked":9,"anchors_checked":0,"first_broken_seq":4}`)))
	holds(t, "broken", b.get(page).page(t).mainText(), "Not verified", "First number not verified", "Left out")
	o.set("GET /v1/audit-evidence-exports/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write([]byte("{}")) // a test's own stub
	})
	r := b.get(page + "/files/" + url.PathEscape("Odd Name"))
	status(t, "odd name", r, http.StatusOK)
	if got, want := r.header.Get("Content-Disposition"), `attachment; filename="`+o.export.String()+`"`; got != want {
		t.Errorf("odd name: got %q, want %q", got, want)
	}
	o.set("GET /v1/audit-evidence-exports/", answer(403, problemJSON(403, "audit.client_addresses_withheld")))
	r = b.get(page + "/files/audit_events.jsonl")
	status(t, "withheld", r, http.StatusForbidden)
	holds(t, "withheld", r.page(t).raw, "The file cannot be downloaded", "only a person who may also read audit events", `href="`+page+`"`)
	holds(t, "refused", b.get(page).page(t).mainText(), "The export cannot be shown")
	o.set("GET /v1/audit-evidence-exports/", answer(404, problemJSON(404, "request.not_found")))
	status(t, "not found", b.get(page), http.StatusNotFound)
	o.set("GET /v1/audit-evidence-exports/", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.get(page), http.StatusServiceUnavailable)
	checkCostPlanPages(t, b, map[string]costPlanCheck{"no id": {"/audit-exports/x", http.StatusNotFound, nil},
		"no file's id": {"/audit-exports/x/files/manifest.json", http.StatusNotFound, nil}})
}

// TestOversightExportFormStubbed: the form opens on the company with the
// previous month of its day; without a company, or its day unread, the
// days are left to type; a person who may not request is told so with no
// form, and so is the check's; sent with no company, a company that is
// none or a day that is none it is refused at the field with its key
// kept; the API's refusal is said at the field it names with a new key;
// the API down fails the page.
func TestOversightExportFormStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	f := b.get(ui.NewOversightExportPath).page(t)
	holds(t, "drawn", f.raw, `value="2026-11-01"`, `value="2026-11-30"`, `checked id="oversight-company-0" name="legal_entity_ids" translate="no" type="checkbox" value="`+o.company.String()+`"`)
	form := formValues(f.form(ui.NewOversightExportPath))
	for name, set := range map[string]func(v url.Values){
		"no company":  func(v url.Values) { v.Del(ui.FieldOversightCompanies) },
		"not one":     func(v url.Values) { v.Set(ui.FieldOversightCompanies, "x") },
		"no such day": func(v url.Values) { v.Set(ui.FieldTo, "2026-02-30") },
	} {
		t.Run(name, func(t *testing.T) {
			v := url.Values{}
			for k, x := range form {
				v[k] = append([]string(nil), x...)
			}
			set(v)
			r := b.do(http.MethodPost, ui.NewOversightExportPath, v)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).raw, `value="`+form.Get(ui.FieldIdempotency)+`"`, "Correct the fields marked below")
		})
	}
	o.set("POST /v1/audit-evidence-exports", answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"request.validation_failed",
		"errors":[{"field":"to","code":"out_of_range","message":"m"},{"field":"other","code":"x","message":"m"}]}`))
	r := b.do(http.MethodPost, ui.NewOversightExportPath, form)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).raw, "The export was not requested", "at most 370 days", `aria-invalid="true"`)
	if strings.Contains(r.page(t).raw, `value="`+form.Get(ui.FieldIdempotency)+`"`) {
		t.Error("refused: got the refused key again, want a new one")
	}
	o.set("POST /v1/audit-evidence-exports", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.do(http.MethodPost, ui.NewOversightExportPath, form), http.StatusServiceUnavailable)
	o.set("POST /v1/audit-evidence-exports", answer(201, oversightExportJSON(o.export, o.company, "queued", "")))
	if got, want := b.do(http.MethodPost, ui.NewOversightExportPath, form).location(), ui.OversightExportPath(o.export.String())+"?done=requested"; got != want {
		t.Errorf("requested: got %q, want %q", got, want)
	}
	o.set("GET /v1/legal-entities/", answer(503, problemJSON(503, "platform.unavailable")))
	if p := b.get(ui.NewOversightExportPath).page(t); strings.Contains(p.raw, `value="2026-11-01"`) {
		t.Error("the day unread: got a period, want the days left to type")
	}
	o.set("GET /v1/legal-entities", answer(200, `{"items":[]}`))
	holds(t, "no company", b.get(ui.NewOversightExportPath).page(t).mainText(), "No company to choose")
	o.perms.Store([]string{permReadOperations})
	for _, path := range []string{ui.NewOversightExportPath, ui.OversightVerifyPath} {
		r := b.get(path)
		status(t, path, r, http.StatusForbidden)
		holds(t, path, r.page(t).mainText(), "Ask your administrator")
	}
	status(t, "barred post", b.do(http.MethodPost, ui.NewOversightExportPath, form), http.StatusForbidden)
}

// TestOversightVerifyStubbed: the check sends the range typed under the
// form's key and leads to its job; numbers that are none are refused at
// their fields with the key kept; the API's refusal at the field it names
// with a new key; the API down, a form without its key, the person
// unread.
func TestOversightVerifyStubbed(t *testing.T) {
	o, b := newOversightStub(t)
	form := formValues(b.get(ui.OversightVerifyPath).page(t).form(ui.OversightVerifyPath))
	form.Set(ui.FieldOversightFromSeq, " 2 ")
	form.Set(ui.FieldOversightToSeq, "9")
	var body atomic.Value
	o.set("POST /v1/audit-events:verify", func(w http.ResponseWriter, r *http.Request) {
		sent, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		body.Store(string(sent))
		answer(202, oversightJobJSON(o.job, o.who, "audit.verify", "succeeded", "null", ""))(w, r)
	})
	r := b.do(http.MethodPost, ui.OversightVerifyPath, form)
	if got, want := r.location(), ui.OversightJobPath(o.job.String())+"?done=verified"; got != want {
		t.Errorf("started: got %q, want %q", got, want)
	}
	holds(t, "sent", fmt.Sprint(body.Load()), `"from_seq":2`, `"to_seq":9`)
	form.Set(ui.FieldOversightToSeq, "0")
	r = b.do(http.MethodPost, ui.OversightVerifyPath, form)
	status(t, "not a number", r, http.StatusUnprocessableEntity)
	holds(t, "not a number", r.page(t).raw, "Enter a whole number from 1", `value="`+form.Get(ui.FieldIdempotency)+`"`)
	form.Set(ui.FieldOversightToSeq, "")
	o.set("POST /v1/audit-events:verify", answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"audit.invalid_range",
		"errors":[{"field":"from_seq","code":"out_of_range","message":"m"}]}`))
	r = b.do(http.MethodPost, ui.OversightVerifyPath, form)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).raw, "The check was not started", `aria-invalid="true"`)
	o.set("POST /v1/audit-events:verify", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.do(http.MethodPost, ui.OversightVerifyPath, form), http.StatusServiceUnavailable)
	o.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	for _, path := range []string{"/operations", "/operations/" + o.job.String(), "/audit-exports", "/audit-exports/new", "/audit-exports/verify",
		"/audit-exports/" + o.export.String(), "/audit-exports/" + o.export.String() + "/files/manifest.json"} {
		status(t, path, b.get(path), http.StatusServiceUnavailable)
	}
	status(t, "verify unread", b.do(http.MethodPost, ui.OversightVerifyPath, form), http.StatusServiceUnavailable)
	status(t, "cancel unread", b.do(http.MethodPost, ui.OversightJobCancelPath(o.job.String()), form), http.StatusServiceUnavailable)
	form.Del(ui.FieldIdempotency)
	status(t, "no key", b.do(http.MethodPost, ui.OversightVerifyPath, form), http.StatusBadRequest)
	status(t, "no export key", b.do(http.MethodPost, ui.NewOversightExportPath, form), http.StatusBadRequest)
}
