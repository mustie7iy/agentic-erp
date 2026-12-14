package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/go-faster/jx"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// changeReqPerms are every permission the change requests' pages hide
// by, with the approvals', the operations' and the invoices' reads.
var changeReqPerms = []string{permReadConfig, permChangeReqPropose, permChangeReqActivate, permChangeReqSuites, permReadConfigVersions,
	permReadApprovals, permReadOperations, permReadInvoices}

// changeReqIDs are a stubbed tenant's ids: the person, the request, its
// approval request, a simulation's operation, a suite and an invoice.
type changeReqIDs struct{ me, req, approval, op, suite, invoice uuid.UUID }

func newChangeReqIDs() changeReqIDs {
	return changeReqIDs{me: uuid.New(), req: uuid.New(), approval: uuid.New(), op: uuid.New(), suite: uuid.New(), invoice: uuid.New()}
}

// changeReqDocJSON is a configuration document: an approval limit as a
// decimal string and a rate as a number the workspace must not read.
func changeReqDocJSON() map[string]jx.Raw {
	return map[string]jx.Raw{"approval": jx.Raw(`{"limit":"1000.00"}`), "tax": jx.Raw(`{"rate":0.1500000000000000001}`)}
}

// changeReqJSON is the request in the status, by the person, with its
// differences, evidence, a note and its approval request.
func changeReqJSON(id changeReqIDs, status string) *gen.ChangeRequest {
	return &gen.ChangeRequest{ID: id.req, Version: 3, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Number: "CR00000007",
		Title: "Raise the approval limit", Rationale: "Growth", AuthorID: id.me, BaseVersion: 4, Proposed: changeReqDocJSON(), Tier: 2, Status: status,
		WorkflowRequestID: gen.NewOptUUID(id.approval), ActivatedVersion: gen.NewOptInt32(5),
		Items: []gen.ChangeItem{{ItemNo: 1, Path: "approval.limit", OldValue: gen.NewOptString(`"500.00"`), NewValue: gen.NewOptString(`"1000.00"`),
			Tier: 2}},
		Evidence: []gen.Evidence{{Kind: "simulation", Passed: true, Summary: "12 invoices replayed", Detail: gen.EvidenceDetail{}, RecordedAt: stubDay,
			RecordedBy: id.me}},
		Notes: []gen.ChangeRequestNote{{Path: "tax.rate", Message: "Check the rate"}}}
}

// changeReqOpJSON is a simulation's operation in the status, with the
// result.
func changeReqOpJSON(t *testing.T, id changeReqIDs, kind, status, result string) *gen.Operation {
	t.Helper()
	op := &gen.Operation{ID: id.op, Kind: kind, Status: status, Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, UpdatedBy: id.me,
		Resource: gen.NilString{Value: "/v1/change-requests/" + id.req.String()}}
	if result != "" {
		r := gen.OperationResult{}
		if err := r.UnmarshalJSON([]byte(result)); err != nil {
			t.Fatal(err)
		}
		op.Result = gen.NewOptOperationResult(r)
	}
	if status == "failed" {
		op.Error = gen.NewOptProblem(gen.Problem{Type: "about:blank", Title: "Refused", Status: 422, Code: "config.validation_failed"})
	}
	return op
}

// changeReqSuiteJSON is a suite with an invoice's case.
func changeReqSuiteJSON(id changeReqIDs) *gen.RegressionSuite {
	return &gen.RegressionSuite{ID: id.suite, Version: 1, CreatedAt: stubDay, CreatedBy: id.me, UpdatedAt: stubDay, Number: "RS00000002",
		Name: "Before the tax change", ConfigVersion: 4, WindowDays: 90, CaseCount: 1, Strata: []string{"auto_post"},
		Cases: []gen.RegressionCase{{CaseNo: 1, SupplierInvoiceID: id.invoice, DocumentNumber: "SI00000009", Company: "2000", Why: "near the limit",
			ExpectedDecision: "auto_post", ExpectedIssues: []string{"price"}}}}
}

// changeReqStubs are the API's answers to the change requests' pages,
// the request in the status.
func changeReqStubs(t *testing.T, id changeReqIDs, status string, perms ...string) *stubbed {
	t.Helper()
	req := changeReqJSON(id, status)
	list := gen.ChangeRequestPage{Items: []gen.ChangeRequest{*req}, NextPageToken: gen.NewOptString("c2")}
	suites := gen.RegressionSuitePage{Items: []gen.RegressionSuite{*changeReqSuiteJSON(id)}, NextPageToken: gen.NewOptString("s2")}
	versions := gen.ConfigVersionPage{Items: []gen.ConfigVersion{{ID: uuid.New(), Number: 4, Source: "change_request", IsActive: true,
		Document: gen.ConfigVersionDocument(changeReqDocJSON()), ActivatedAt: stubDay, ActivatedBy: id.me}}}
	path := "/v1/change-requests/" + id.req.String()
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, materialMeJSON(id.me, perms...)),
		"GET /v1/principal-names":    answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: id.me, DisplayName: "Ada Admin", Kind: "human"}}}),
		"GET /v1/change-requests":    answerOf(t, &list),
		"GET /v1/change-requests/":   answerOf(t, req),
		"POST /v1/change-requests":   savedRepAnswerOf(t, 201, req),
		"PATCH " + path:              answerOf(t, req),
		"POST " + path + ":submit":   answerOf(t, req),
		"POST " + path + ":withdraw": answerOf(t, req),
		"POST " + path + ":activate": answerOf(t, req),
		"POST " + path + ":simulate": savedRepAnswerOf(t, 202, changeReqOpJSON(t, id, changeReqSimKind, "queued", "")),
		"GET /v1/operations/":        answerOf(t, changeReqOpJSON(t, id, changeReqSimKind, "running", "")),
		"GET /v1/config-versions":    answerOf(t, &versions),
		"GET /v1/regression-suites":  answerOf(t, &suites),
		"GET /v1/regression-suites/": answerOf(t, changeReqSuiteJSON(id)),
		"POST /v1/regression-suites": savedRepAnswerOf(t, 201, changeReqSuiteJSON(id)),
	}}
}

// changeReqAsked is the last value of the query's name the API was
// asked.
func changeReqAsked(st *stubbed, name string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	for i := len(st.queries) - 1; i >= 0; i-- {
		if v := st.queries[i].Get(name); v != "" {
			return v
		}
	}
	return ""
}

// changeReqFieldsOf are a form's own fields, as the page drew it, with
// more.
func changeReqFieldsOf(p page, action string, more url.Values) url.Values {
	form := p.form(action)
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, ui.FieldIdempotency: {field(form, ui.FieldIdempotency)}}
	if m := field(form, ui.FieldIfMatch); m != "" {
		v.Set(ui.FieldIfMatch, m)
	}
	for k, vs := range more {
		v[k] = vs
	}
	return v
}

// TestChangeReqListsStubbed: the requests' list asks for drafts first
// and each tab's status, shows each author by name and the next page,
// offers a new request to a person who may propose one; a status of no
// valid form is refused before the API, the API's refusal said in the
// table's place. The suites' list filters by version the same way.
func TestChangeReqListsStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, _ := stubStack(t, st)
	l := b.get(ui.ChangeRequestsPath)
	status(t, "the list", l, http.StatusOK)
	holds(t, "the list", l.page(t).mainText(), "CR00000007", "Raise the approval limit", "Ada Admin", "Drafts", "New change request")
	if !strings.Contains(l.body, "page=c2") {
		t.Error("the list: got no next page")
	}
	if got := changeReqAsked(st, "status"); got != "draft" {
		t.Errorf("the list: got status %q asked, want draft", got)
	}
	status(t, "a status of no form", b.get(ui.ChangeRequestsFor(url.Values{ui.FieldStatus: {"nonsense"}})), http.StatusBadRequest)
	st.routes["GET /v1/change-requests"] = savedRepDenied
	refused := b.get(ui.ChangeRequestsFor(url.Values{ui.FieldStatus: {"approved"}}))
	status(t, "the list refused", refused, http.StatusForbidden)
	holds(t, "the list refused", refused.page(t).mainText(), "identity.permission_missing")

	suites := b.get(ui.RegressionSuitesFor(url.Values{ui.FieldChangeReqVersion: {"4"}}))
	status(t, "the suites", suites, http.StatusOK)
	holds(t, "the suites", suites.page(t).mainText(), "RS00000002", "Before the tax change", "Capture a suite")
	if got := changeReqAsked(st, "config_version"); got != "4" {
		t.Errorf("the suites: got config_version %q asked, want 4", got)
	}
	status(t, "a version of no form", b.get(ui.RegressionSuitesFor(url.Values{ui.FieldChangeReqVersion: {"x"}})), http.StatusBadRequest)
	st.routes["GET /v1/regression-suites"] = savedRepDenied
	denied := b.get(ui.RegressionSuitesPath)
	status(t, "the suites refused", denied, http.StatusForbidden)
	holds(t, "the suites refused", denied.page(t).mainText(), "The regression suites could not be shown")
}

// TestChangeReqPageStubbed: a request's page shows its facts, its
// differences as the API wrote them, its evidence, notes, document and
// approval request, and the actions of its status: an approved one is
// withdrawn or activated, a draft simulated, submitted, withdrawn and
// edited; a person who may only read gets none. A request not found, an
// id of no form and the API's refusal are said.
func TestChangeReqPageStubbed(t *testing.T) {
	id := newChangeReqIDs()
	page := ui.ChangeRequestPath(id.req.String())
	cases := map[string]struct {
		status string
		perms  []string
		has    []string
		hasnt  []string
	}{
		"approved": {"approved", changeReqPerms, []string{"changereq-activate", "changereq-withdraw"},
			[]string{"changereq-submit", "changereq-simulate", "/edit"}},
		"draft": {"draft", changeReqPerms, []string{"changereq-submit", "changereq-simulate", "changereq-withdraw", "/edit"},
			[]string{"changereq-activate"}},
		"active":    {"active", changeReqPerms, nil, []string{"changereq-withdraw", "changereq-activate", "changereq-submit"}},
		"read only": {"approved", []string{permReadConfig}, nil, []string{"changereq-withdraw", "changereq-activate", "/approvals/"}},
	}
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, _ := stubStack(t, st)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st.routes = changeReqStubs(t, id, c.status, c.perms...).routes
			r := b.get(page)
			status(t, name, r, http.StatusOK)
			holds(t, name, r.page(t).mainText(), "CR00000007", "Raise the approval limit", "Growth", "Ada Admin", "approval.limit", `"1000.00"`,
				"12 invoices replayed", "Check the rate")
			holds(t, name, r.body, "0.1500000000000000001")
			for _, want := range c.has {
				if !strings.Contains(r.body, want) {
					t.Errorf("%s: got no %s", name, want)
				}
			}
			for _, unwanted := range c.hasnt {
				if strings.Contains(r.body, unwanted) {
					t.Errorf("%s: got %s, want none", name, unwanted)
				}
			}
		})
	}
	st.routes = changeReqStubs(t, id, "draft", changeReqPerms...).routes
	status(t, "an id of no form", b.get(ui.ChangeRequestPath("x")), http.StatusNotFound)
	st.routes["GET /v1/change-requests/"] = savedRepMissing
	status(t, "not found", b.get(page), http.StatusNotFound)
	st.routes["GET /v1/change-requests/"] = savedRepDenied
	refused := b.get(page)
	status(t, "refused", refused, http.StatusForbidden)
	holds(t, "refused", refused.page(t).mainText(), "The change request could not be shown")
}

// TestChangeReqActionsStubbed: each action posts at the version read with
// the form's key and leads to the page saying it was done; a simulation
// leads to its progress page, or for a person who may not read
// operations to the request's page saying it runs. A withdrawal without
// its reason is refused before the API and keeps the form's key; the
// API's refusal is said with the fields it names and gives the form a
// new key, and the form sent again sends the same key (the API replays
// it, nothing activated twice).
func TestChangeReqActionsStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	page := ui.ChangeRequestPath(id.req.String())
	keys := &savedRepKeys{}
	st := changeReqStubs(t, id, "approved", changeReqPerms...)
	path := "/v1/change-requests/" + id.req.String()
	st.routes["POST "+path+":activate"] = keys.answer(200, string(must(t, changeReqJSON(id, "active"))))
	_, b, _ := stubStack(t, st)
	doc := b.get(page).page(t)
	activate := ui.ChangeReqPart(id.req.String(), ui.ChangeReqActivate)
	sent := changeReqFieldsOf(doc, activate, nil)
	if got := sent.Get(ui.FieldIfMatch); got != `"3"` {
		t.Errorf("the activation: got If-Match %q, want the version read", got)
	}
	r := b.do(http.MethodPost, activate, sent)
	if r.status != http.StatusSeeOther || r.location() != page+"?done=activated" {
		t.Fatalf("activated: got %d to %q", r.status, r.location())
	}
	holds(t, "activated", b.get(r.location()).page(t).mainText(), "The configuration was activated for every company.")
	again := b.do(http.MethodPost, activate, sent)
	status(t, "activated again", again, http.StatusSeeOther)
	if len(keys.sent) != 2 || keys.sent[0] != keys.sent[1] || keys.sent[0] != sent.Get(ui.FieldIdempotency) {
		t.Errorf("the activation sent twice: got keys %v, want the form's twice", keys.sent)
	}

	withdraw := ui.ChangeReqPart(id.req.String(), ui.ChangeReqWithdraw)
	w := changeReqFieldsOf(doc, withdraw, url.Values{ui.FieldChangeReqReason: {"  "}})
	r = b.do(http.MethodPost, withdraw, w)
	status(t, "withdrawn without a reason", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(withdraw), ui.FieldIdempotency); got != w.Get(ui.FieldIdempotency) {
		t.Errorf("withdrawn without a reason: got key %q, want the form's %q kept", got, w.Get(ui.FieldIdempotency))
	}
	holds(t, "withdrawn without a reason", r.page(t).mainText(), "Say why the request is withdrawn")
	st.routes["POST "+path+":withdraw"] = answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"config.validation_failed",
		"detail":"the company 2000","errors":[{"field":"proposed.companies[0].trn","code":"trn_format","message":"15 digits"}]}`)
	w.Set(ui.FieldChangeReqReason, "No longer needed")
	r = b.do(http.MethodPost, withdraw, w)
	status(t, "withdrawal refused", r, http.StatusUnprocessableEntity)
	holds(t, "withdrawal refused", r.page(t).mainText(), "The request was not withdrawn", "proposed.companies[0].trn", "trn_format", "15 digits",
		"the company 2000")
	if got := field(r.page(t).form(withdraw), ui.FieldIdempotency); got == w.Get(ui.FieldIdempotency) {
		t.Error("withdrawal refused: got the refused key again, want a new one")
	}
	st.routes["POST "+path+":withdraw"] = answerOf(t, changeReqJSON(id, "withdrawn"))
	r = b.do(http.MethodPost, withdraw, w)
	if r.location() != page+"?done=withdrawn" {
		t.Errorf("withdrawn: got %d to %q", r.status, r.location())
	}
	status(t, "no key", b.do(http.MethodPost, withdraw, url.Values{"csrf_token": {w.Get("csrf_token")}}), http.StatusBadRequest)
	status(t, "an id of no form", b.do(http.MethodPost, ui.ChangeReqPart("x", ui.ChangeReqSubmit), w), http.StatusNotFound)
}

// TestChangeReqDraftActionsStubbed: a draft is submitted, and simulated
// to its progress page, or to its own page for a person who may not read
// operations.
func TestChangeReqDraftActionsStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	page := ui.ChangeRequestPath(id.req.String())
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, _ := stubStack(t, st)
	doc := b.get(page).page(t)
	submit := ui.ChangeReqPart(id.req.String(), ui.ChangeReqSubmit)
	if r := b.do(http.MethodPost, submit, changeReqFieldsOf(doc, submit, nil)); r.location() != page+"?done=submitted" {
		t.Errorf("submitted: got %d to %q", r.status, r.location())
	}
	simulate := ui.ChangeReqPart(id.req.String(), ui.ChangeReqSimulate)
	if r := b.do(http.MethodPost, simulate, changeReqFieldsOf(doc, simulate, nil)); r.location() != ui.ChangeReqSimulationPath(id.req.String(), id.op.String()) {
		t.Errorf("simulated: got %d to %q", r.status, r.location())
	}

	st.routes = changeReqStubs(t, id, "draft", permReadConfig, permChangeReqPropose).routes
	bdoc := b.get(page).page(t)
	if r := b.do(http.MethodPost, simulate, changeReqFieldsOf(bdoc, simulate, nil)); r.location() != page+"?done=simulating" {
		t.Errorf("simulated unseen: got %d to %q", r.status, r.location())
	}
}

// TestChangeReqSimulationStubbed: a simulation's page polls while it
// runs, answered 204, and once it has ended leads to itself; a draft's
// preview says passed or failed with its summary, a submitted request's
// that its evidence is on the request's page, a failed one its problem.
// An operation of another kind, an id of no form and the API's refusal
// are said.
func TestChangeReqSimulationStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, _ := stubStack(t, st)
	sim := ui.ChangeReqSimulationPath(id.req.String(), id.op.String())
	holds(t, "running", b.get(sim).page(t).mainText(), "The simulation is running", "Running")
	poll := b.get(ui.ChangeReqSimulationStatusPath(id.req.String(), id.op.String()), "HX-Request", "true")
	status(t, "polled while it runs", poll, http.StatusNoContent)
	cases := map[string]struct {
		status, result string
		wants          []string
	}{
		"preview passed": {"succeeded", `{"status":"draft","passed":true,"summary":"12 invoices replayed"}`, []string{"Passed", "12 invoices replayed"}},
		"preview failed": {"succeeded", `{"status":"draft","passed":false}`, []string{"Failed"}},
		"recorded":       {"succeeded", `{"status":"awaiting_evidence"}`, []string{"on the change request's page"}},
		"no result":      {"succeeded", "", []string{"on the change request's page"}},
		"failed":         {"failed", "", []string{"The simulation failed", "config.validation_failed"}},
	}
	for name, c := range cases {
		st.routes["GET /v1/operations/"] = answerOf(t, changeReqOpJSON(t, id, changeReqSimKind, c.status, c.result))
		ended := b.get(ui.ChangeReqSimulationStatusPath(id.req.String(), id.op.String()), "HX-Request", "true")
		if got := ended.header.Get("HX-Redirect"); got != sim {
			t.Errorf("%s polled: got HX-Redirect %q, want %q", name, got, sim)
		}
		holds(t, name, b.get(sim).page(t).mainText(), c.wants...)
	}
	st.routes["GET /v1/operations/"] = answerOf(t, changeReqOpJSON(t, id, "mrp.run", "running", ""))
	status(t, "another kind", b.get(sim), http.StatusNotFound)
	st.routes["GET /v1/operations/"] = savedRepDenied
	status(t, "refused", b.get(sim), http.StatusForbidden)
	refusedPoll := b.get(ui.ChangeReqSimulationStatusPath(id.req.String(), id.op.String()), "HX-Request", "true")
	if refusedPoll.header.Get("HX-Redirect") != sim {
		t.Errorf("refused polled: got %d, want the page loaded again", refusedPoll.status)
	}
	status(t, "an operation of no form", b.get(ui.ChangeReqSimulationPath(id.req.String(), "x")), http.StatusNotFound)
	status(t, "a request of no form", b.get(ui.ChangeReqSimulationPath("x", id.op.String())), http.StatusNotFound)
	st.routes["GET /v1/change-requests/"] = savedRepMissing
	status(t, "the request not found", b.get(sim), http.StatusNotFound)
}

// TestChangeReqFormsStubbed: the new request's form starts from the
// active version, its document as the API wrote it; without the
// versions' read, with none active or refused, it says so and lets the
// person type both. Sent, the document reaches the API value by value as
// typed; the form's own checks keep its key, the API's refusal names its
// fields and gives a new one. The edit form holds the draft and sends a
// merge patch at the version read. A person who may not propose is
// barred.
func TestChangeReqFormsStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	var sentBody string
	st.routes["POST /v1/change-requests"] = func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		sentBody = string(body)
		savedRepAnswerOf(t, 201, changeReqJSON(id, "draft"))(w, r)
	}
	_, b, token := stubStack(t, st)
	form := b.get(ui.NewChangeRequestPath)
	status(t, "the new form", form, http.StatusOK)
	holds(t, "the new form", form.body, "0.1500000000000000001", `value="4"`)
	doc := `{"tax": {"rate": 0.1500000000000000001}, "approval": {"limit": "1000.00"}}`
	v := changeReqFieldsOf(form.page(t), ui.NewChangeRequestPath, url.Values{ui.FieldChangeReqTitle: {"Raise"}, ui.FieldChangeReqBase: {"4"},
		ui.FieldChangeReqProposed: {doc}})
	r := b.do(http.MethodPost, ui.NewChangeRequestPath, v)
	if r.status != http.StatusSeeOther || r.location() != ui.ChangeRequestPath(id.req.String())+"?done=created" {
		t.Fatalf("created: got %d to %q: %s", r.status, r.location(), r.body)
	}
	holds(t, "the document sent", sentBody, "0.1500000000000000001", `"base_version":4`)

	wrong := map[string]url.Values{
		"no title":         {ui.FieldChangeReqTitle: {""}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"{}"}},
		"a long title":     {ui.FieldChangeReqTitle: {strings.Repeat("x", 201)}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"{}"}},
		"a long rationale": {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqRationale: {strings.Repeat("x", 10001)}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"{}"}},
		"no base":          {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"0"}, ui.FieldChangeReqProposed: {"{}"}},
		"an array":         {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"[1]"}},
		"null":             {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"null"}},
		"two objects":      {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"{} {}"}},
		"too large":        {ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {`{"a":"` + strings.Repeat("x", changeReqMaxDocument) + `"}`}},
	}
	for name, fields := range wrong {
		sent := changeReqFieldsOf(form.page(t), ui.NewChangeRequestPath, fields)
		r := b.do(http.MethodPost, ui.NewChangeRequestPath, sent)
		status(t, name, r, http.StatusUnprocessableEntity)
		if got := field(r.page(t).form(ui.NewChangeRequestPath), ui.FieldIdempotency); got != sent.Get(ui.FieldIdempotency) {
			t.Errorf("%s: got key %q, want the form's kept", name, got)
		}
	}
	st.routes["POST /v1/change-requests"] = answer(422, `{"type":"about:blank","title":"Invalid","status":422,"code":"request.validation_failed",
		"errors":[{"field":"title","code":"too_long","message":"at most 200"},{"field":"proposed.x","code":"unknown","message":"no"}]}`)
	r = b.do(http.MethodPost, ui.NewChangeRequestPath, v)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The draft was not created", "proposed.x", "too_long")
	if got := field(r.page(t).form(ui.NewChangeRequestPath), ui.FieldIdempotency); got == v.Get(ui.FieldIdempotency) {
		t.Error("refused: got the refused key again, want a new one")
	}
	status(t, "no key", b.do(http.MethodPost, ui.NewChangeRequestPath, url.Values{"csrf_token": {v.Get("csrf_token")}}), http.StatusBadRequest)

	st.routes["GET /v1/config-versions"] = answer(200, `{"items":[]}`)
	holds(t, "none active", b.get(ui.NewChangeRequestPath).page(t).mainText(), "There is no active configuration version yet.")
	st.routes["GET /v1/config-versions"] = savedRepDenied
	holds(t, "versions refused", b.get(ui.NewChangeRequestPath).page(t).mainText(), "The active configuration could not be read")

	st.routes = changeReqStubs(t, id, "draft", permReadConfig, permChangeReqPropose).routes
	holds(t, "versions unseen", b.get(ui.NewChangeRequestPath).page(t).mainText(), "Reading configuration versions needs")

	st.routes = changeReqStubs(t, id, "draft", permReadConfig).routes
	status(t, "barred", b.get(ui.NewChangeRequestPath), http.StatusForbidden)
	status(t, "barred sent", b.do(http.MethodPost, ui.NewChangeRequestPath, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusForbidden)
	status(t, "barred edit", b.get(ui.ChangeReqPart(id.req.String(), ui.ChangeReqEdit)), http.StatusForbidden)
}

// TestChangeReqEditStubbed: the edit form holds the draft and sends its
// fields at the version read; done, the page says so; the form's own
// checks keep the version and key, the API's refusal draws it at the
// version now with a new key.
func TestChangeReqEditStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, _ := stubStack(t, st)
	edit := ui.ChangeReqPart(id.req.String(), ui.ChangeReqEdit)
	form := b.get(edit)
	status(t, "the edit form", form, http.StatusOK)
	holds(t, "the edit form", form.body, "Raise the approval limit", "0.1500000000000000001", "Growth")
	v := changeReqFieldsOf(form.page(t), edit, url.Values{ui.FieldChangeReqTitle: {"Raise more"}, ui.FieldChangeReqBase: {"4"},
		ui.FieldChangeReqProposed: {`{"a": 1}`}})
	if r := b.do(http.MethodPost, edit, v); r.location() != ui.ChangeRequestPath(id.req.String())+"?done=updated" {
		t.Errorf("updated: got %d to %q", r.status, r.location())
	}
	bad := changeReqFieldsOf(form.page(t), edit, url.Values{ui.FieldChangeReqTitle: {"T"}, ui.FieldChangeReqBase: {"4"}, ui.FieldChangeReqProposed: {"x"}})
	r := b.do(http.MethodPost, edit, bad)
	status(t, "not JSON", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(edit), ui.FieldIdempotency); got != bad.Get(ui.FieldIdempotency) {
		t.Errorf("not JSON: got key %q, want the form's kept", got)
	}
	st.routes["PATCH /v1/change-requests/"+id.req.String()] = answer(412, problemJSON(412, "request.version_mismatch"))
	r = b.do(http.MethodPost, edit, v)
	status(t, "stale", r, http.StatusPreconditionFailed)
	holds(t, "stale", r.page(t).mainText(), "The request changed since you opened it.")
	status(t, "an id of no form", b.get(ui.ChangeReqPart("x", ui.ChangeReqEdit)), http.StatusNotFound)
	status(t, "an id of no form sent", b.do(http.MethodPost, ui.ChangeReqPart("x", ui.ChangeReqEdit), v), http.StatusNotFound)
	st.routes["GET /v1/change-requests/"] = savedRepMissing
	status(t, "not found", b.get(edit), http.StatusNotFound)
	status(t, "not found sent", b.do(http.MethodPost, edit, v), http.StatusNotFound)
	status(t, "no version", b.do(http.MethodPost, edit, url.Values{"csrf_token": {v.Get("csrf_token")}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusBadRequest)
}

// TestChangeReqSuitesStubbed: a suite's page shows its facts and cases,
// each invoice linked for a person who may read invoices; capturing one
// sends its bounds and leads to it; counts out of bounds are refused
// before the API keeping the key, the API's refusal said with a new one;
// a person who may not capture is barred.
func TestChangeReqSuitesStubbed(t *testing.T) {
	t.Parallel()
	id := newChangeReqIDs()
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, token := stubStack(t, st)
	suite := ui.RegressionSuitePath(id.suite.String())
	r := b.get(suite + "?done=captured")
	status(t, "the suite", r, http.StatusOK)
	holds(t, "the suite", r.page(t).mainText(), "RS00000002", "Before the tax change", "SI00000009", "near the limit", "Posted automatically", "price",
		"Ada Admin", "The suite was captured")
	if !strings.Contains(r.body, invoicePath(id.invoice)) {
		t.Error("the suite: got no link to the invoice")
	}
	form := b.get(ui.NewRegressionSuitePath)
	status(t, "the capture form", form, http.StatusOK)
	v := changeReqFieldsOf(form.page(t), ui.NewRegressionSuitePath, url.Values{ui.FieldChangeReqName: {"Before"}, ui.FieldChangeReqMaxCases: {"50"},
		ui.FieldChangeReqWindow: {"90"}, ui.FieldChangeReqEmpty: {"true"}})
	if r := b.do(http.MethodPost, ui.NewRegressionSuitePath, v); r.location() != suite+"?done=captured" {
		t.Errorf("captured: got %d to %q", r.status, r.location())
	}
	for name, fields := range map[string]url.Values{
		"no name":     {ui.FieldChangeReqName: {""}},
		"a long name": {ui.FieldChangeReqName: {strings.Repeat("x", 201)}},
		"cases":       {ui.FieldChangeReqName: {"S"}, ui.FieldChangeReqMaxCases: {"501"}},
		"window":      {ui.FieldChangeReqName: {"S"}, ui.FieldChangeReqWindow: {"x"}},
	} {
		sent := changeReqFieldsOf(form.page(t), ui.NewRegressionSuitePath, fields)
		r := b.do(http.MethodPost, ui.NewRegressionSuitePath, sent)
		status(t, name, r, http.StatusUnprocessableEntity)
		if got := field(r.page(t).form(ui.NewRegressionSuitePath), ui.FieldIdempotency); got != sent.Get(ui.FieldIdempotency) {
			t.Errorf("%s: got key %q, want the form's kept", name, got)
		}
	}
	st.routes["POST /v1/regression-suites"] = answer(422, problemJSON(422, "config.no_cases"))
	r = b.do(http.MethodPost, ui.NewRegressionSuitePath, v)
	status(t, "no cases", r, http.StatusUnprocessableEntity)
	holds(t, "no cases", r.page(t).mainText(), "The window has no invoices to capture.")
	if got := field(r.page(t).form(ui.NewRegressionSuitePath), ui.FieldIdempotency); got == v.Get(ui.FieldIdempotency) {
		t.Error("no cases: got the refused key again, want a new one")
	}
	status(t, "no key", b.do(http.MethodPost, ui.NewRegressionSuitePath, url.Values{"csrf_token": {v.Get("csrf_token")}}), http.StatusBadRequest)
	status(t, "an id of no form", b.get(ui.RegressionSuitePath("x")), http.StatusNotFound)
	st.routes["GET /v1/regression-suites/"] = savedRepMissing
	status(t, "not found", b.get(suite), http.StatusNotFound)
	st.routes["GET /v1/regression-suites/"] = savedRepDenied
	holds(t, "refused", b.get(suite).page(t).mainText(), "The regression suite could not be shown")

	st.routes = changeReqStubs(t, id, "draft", permReadConfig).routes
	unlinked := b.get(suite)
	if strings.Contains(unlinked.body, invoicePath(id.invoice)) {
		t.Error("a reader of no invoices: got a link to the invoice")
	}
	status(t, "barred", b.get(ui.NewRegressionSuitePath), http.StatusForbidden)
	status(t, "barred sent", b.do(http.MethodPost, ui.NewRegressionSuitePath, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}}),
		http.StatusForbidden)
}

// TestChangeReqAPIDownStubbed: while the API cannot say who the person
// is, or cannot answer a page's read, every page and form says the
// service is unavailable and sends nothing more.
func TestChangeReqAPIDownStubbed(t *testing.T) {
	id := newChangeReqIDs()
	req, op, suite := id.req.String(), id.op.String(), id.suite.String()
	gets := []string{ui.ChangeRequestsPath, ui.ChangeRequestPath(req), ui.ChangeReqPart(req, ui.ChangeReqEdit), ui.ChangeReqSimulationPath(req, op),
		ui.NewChangeRequestPath, ui.RegressionSuitesPath, ui.RegressionSuitePath(suite), ui.NewRegressionSuitePath}
	posts := []string{ui.ChangeReqPart(req, ui.ChangeReqSubmit), ui.ChangeReqPart(req, ui.ChangeReqEdit), ui.NewChangeRequestPath, ui.NewRegressionSuitePath}
	cases := map[string]struct{ down, paths, posts []string }{
		"who": {[]string{"GET /v1/me"}, gets, posts},
		"the reads": {[]string{"GET /v1/change-requests", "GET /v1/change-requests/", "GET /v1/config-versions", "GET /v1/regression-suites",
			"GET /v1/regression-suites/"}, gets[:7], nil},
		"the operation": {[]string{"GET /v1/operations/"}, []string{ui.ChangeReqSimulationPath(req, op)}, nil},
	}
	st := changeReqStubs(t, id, "draft", changeReqPerms...)
	_, b, token := stubStack(t, st)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			st.routes = changeReqStubs(t, id, "draft", changeReqPerms...).routes
			for _, route := range c.down {
				st.routes[route] = savedRepDown
			}
			for _, path := range c.paths {
				status(t, path, b.get(path), http.StatusServiceUnavailable)
			}
			for _, path := range c.posts {
				status(t, "sent "+path, b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()},
					ui.FieldIfMatch: {`"3"`}}), http.StatusServiceUnavailable)
			}
		})
	}
}

// TestChangeReqText: a document of a value that is not JSON, which the
// API never sends, is shown as it is rather than indented.
func TestChangeReqText(t *testing.T) {
	t.Parallel()
	if got := changeReqText(map[string]jx.Raw{"a": jx.Raw("{")}); got != `{"a":{}` {
		t.Errorf("got %q, want the document as it is", got)
	}
}
