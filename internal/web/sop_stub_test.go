package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// sopStub is a stub API holding three S&OP plan versions of one company (a
// draft, a fixed one approved through its request, one in a status the
// workspace does not know); perms are the person's permissions, down names
// the one call that answers 503 ("" for none), created, updated, fixed and
// submitted answer the four writes, counted in writes, and sent is the
// body of the last consensus sent.
type sopStub struct {
	st                                 *stubbed
	perms, down, sent                  atomic.Value
	created, updated, fixed, submitted atomic.Value
	writes                             atomic.Int32
	draft, done, odd, company          uuid.UUID
}

// sopPerms are every permission the S&OP screens hide by.
var sopPerms = []string{permReadSop, permWriteSop, permReadCompanies, permReadApprovals}

// stubbedSop is a version of the company in the status, of two lines of
// fasteners in EA, the second short.
func stubbedSop(id, company uuid.UUID, number int32, status string) gen.SopPlan {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }
	q := func(v string) gen.Quantity { return gen.Quantity{Value: v, Unit: "EA"} }
	line := func(month, forecast, projected string) gen.SopPlanLine {
		return gen.SopPlanLine{Key: "FASTENERS/EA/" + month, MaterialGroup: "FASTENERS", Unit: "EA", Month: month, FirstDay: day(23), LastDay: day(30),
			Materials: 2, Forecast: q(forecast), Orders: q("50"), OpeningStock: q("36"), PurchaseOrders: q("0"), StockTransports: q("0"), Proposals: q("40"),
			Consensus: q(forecast), ProjectedStock: q(projected)}
	}
	return gen.SopPlan{ID: id, Version: 3, CreatedAt: day(22), CreatedBy: company, UpdatedAt: day(22), LegalEntityID: company, CompanyCode: "2000",
		Number: number, Status: status, AsOf: day(22), FirstDay: day(23), LastDay: day(30), Months: 2,
		Lines: []gen.SopPlanLine{line("2026-11", "50", "26"), line("2026-12", "60.5", "-34.5")}}
}

// newSopStub is the stub behind a signed-in browser, and its CSRF token;
// the list has a next page, and every write answers 200 or 201 until a
// test says otherwise.
func newSopStub(t *testing.T) (*sopStub, *browser, string) {
	t.Helper()
	ss := &sopStub{draft: uuid.New(), done: uuid.New(), odd: uuid.New(), company: uuid.New()}
	ss.perms.Store(sopPerms)
	ss.down.Store("")
	ss.sent.Store("")
	draft := stubbedSop(ss.draft, ss.company, 3, "draft")
	done := stubbedSop(ss.done, ss.company, 2, "fixed")
	by, request := uuid.New(), uuid.New()
	done.FixedAt, done.FixedBy, done.ApprovalRequestID = gen.NewOptDateTime(draft.CreatedAt), gen.NewOptUUID(by), gen.NewOptUUID(request)
	odd := stubbedSop(ss.odd, ss.company, 1, "archived")
	plans := map[string]*gen.SopPlan{ss.draft.String(): &draft, ss.done.String(): &done, ss.odd.String(): &odd}
	created, err := draft.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	submitted := draft
	submitted.Status = "submitted"
	ss.created.Store(answer(201, string(created)))
	ss.updated.Store(answerOf(t, &draft))
	ss.fixed.Store(answerOf(t, &done))
	ss.submitted.Store(answerOf(t, &submitted))
	write := func(v *atomic.Value) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ss.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: an unread body fails the check that reads it
			ss.sent.Store(string(body))
			v.Load().(http.HandlerFunc)(w, r)
		}
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":              func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(ss.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities":  answer(200, `{"items":[`+masterEntityJSON(ss.company, "2000", "active")+`]}`),
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: by, DisplayName: "Carla", Kind: "human"}}}),
		"GET /v1/sop-plans": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("status") == "refused" {
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
				return
			}
			answerOf(t, &gen.SopPlanPage{Items: []gen.SopPlan{draft, done, odd}, NextPageToken: gen.NewOptString("n2")})(w, r)
		},
		"GET /v1/sop-plans/": func(w http.ResponseWriter, r *http.Request) {
			p, ok := plans[strings.TrimPrefix(r.URL.Path, "/v1/sop-plans/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, p)(w, r)
		},
		"POST /v1/sop-plans":   write(&ss.created),
		"PATCH /v1/sop-plans/": write(&ss.updated),
		"POST /v1/sop-plans/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ":fix") {
				write(&ss.fixed)(w, r)
				return
			}
			write(&ss.submitted)(w, r)
		},
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	ss.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		ss.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if ss.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, ss.st)
	return ss, b, token
}

// TestSopStubbed: the list with a next page asked for by the API's
// token, its company named, a filter that is not an id refused before
// the API is asked, the API's refusal said; a draft with its two
// decisions and the way to its consensus, its lines as the API counted
// them; a fixed version with who fixed it and its approval request and no
// decision; one in a status the workspace does not know as it is; a
// reader who may not change plans is told so and offered nothing.
func TestSopStubbed(t *testing.T) {
	ss, b, _ := newSopStub(t)
	draft, done := sopPlanPath(ss.draft), sopPlanPath(ss.done)
	for name, tc := range map[string]struct {
		path  string
		code  int
		wants []string
	}{
		"the list": {"/planning/sop?page=n1", http.StatusOK, []string{"2000 Acme 2000", "Draft", "Fixed", "archived", `href="/planning/sop?page=n2"`,
			`href="` + draft + `"`, `href="/planning/sop/new"`}},
		"a filter":  {"/planning/sop?legal_entity_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"refused":   {"/planning/sop?status=refused", http.StatusForbidden, []string{"The S&OP plans could not be shown", "identity.permission_missing"}},
		"a status":  {"/planning/sop?status=draft", http.StatusOK, []string{`aria-current="page"`}},
		"the draft": {draft + "?done=created", http.StatusOK, []string{"The review was started", "FASTENERS", "2026-12", "60.5", "34.5", `href="` + draft + `/edit"`, `action="` + draft + `/fix"`, `action="` + draft + `/submit"`}},
		"fixed":     {done + "?done=fixed", http.StatusOK, []string{"The plan was fixed", "Carla", `href="/approvals/`, "it changes no more"}},
		"odd":       {sopPlanPath(ss.odd), http.StatusOK, []string{"archived"}},
		"not found": {sopPlanPath(uuid.New()), http.StatusNotFound, nil},
		"no id":     {"/planning/sop/x", http.StatusNotFound, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.get(tc.path)
			status(t, name, r, tc.code)
			p := r.page(t)
			for _, want := range tc.wants {
				if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
					t.Errorf("got no %q in %s", want, p.mainText())
				}
			}
		})
	}
	for _, id := range []uuid.UUID{ss.done, ss.odd} {
		if p := b.get(sopPlanPath(id)).page(t); strings.Contains(p.raw, `/fix"`) || strings.Contains(p.raw, `/edit"`) {
			t.Errorf("version %s: got a decision offered, want none", id)
		}
	}
	ss.perms.Store([]string{permReadSop})
	p := b.get(draft).page(t)
	holds(t, "a reader's draft", p.mainText(), "You may read S&OP plans but not change, submit or fix them.")
	if strings.Contains(p.raw, `/edit"`) || strings.Contains(p.raw, `/fix"`) || strings.Contains(p.raw, "/approvals/") {
		t.Errorf("a reader's draft: got a link or a form they may not use in %s", p.mainText())
	}
	if l := b.get("/planning/sop").page(t); strings.Contains(l.raw, `href="/planning/sop/new"`) {
		t.Error("a reader's list: got a new review offered, want none without mrp.sop.write")
	}
	if l := b.get(done).page(t); strings.Contains(l.raw, "/approvals/") {
		t.Error("a reader's fixed version: got its approval request linked, want none without workflow.request.read")
	}
}

// TestSopFormsStubbed: the new review's form offers the companies and
// three months; the consensus form holds each line's consensus, named by
// its group, unit, month and forecast; a version that is no draft says it
// changes no more; a person who may not change plans gets no form and
// nothing is sent.
func TestSopFormsStubbed(t *testing.T) {
	t.Parallel()
	ss, b, token := newSopStub(t)
	form := b.get("/planning/sop/new?legal_entity_id=" + ss.company.String())
	status(t, "the form", form, http.StatusOK)
	holds(t, "the form", form.page(t).raw, "Acme 2000", `value="3"`, "Start the review", `selected`)
	edit := b.get(sopPlanPath(ss.draft) + "/edit")
	status(t, "the consensus", edit, http.StatusOK)
	holds(t, "the consensus", edit.page(t).raw, "FASTENERS, EA, 2026-12 (forecast 60.5)", `value="60.5"`, `name="consensus:FASTENERS/EA/2026-11"`,
		"Version 3 of 2000")
	closed := b.get(sopPlanPath(ss.done) + "/edit")
	status(t, "a fixed version's consensus", closed, http.StatusOK)
	holds(t, "a fixed version's consensus", closed.page(t).mainText(), "This version changes no more")
	status(t, "no id", b.get("/planning/sop/x/edit"), http.StatusNotFound)
	status(t, "not found", b.get(sopPlanPath(uuid.New())+"/edit"), http.StatusNotFound)

	ss.perms.Store([]string{permReadSop})
	for name, path := range map[string]string{"new": "/planning/sop/new", "edit": sopPlanPath(ss.draft) + "/edit"} {
		r := b.get(path)
		status(t, name+" barred", r, http.StatusForbidden)
		holds(t, name+" barred", r.page(t).mainText(), "You cannot")
	}
	sent := map[string]url.Values{
		"/planning/sop/new":             {"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {ss.company.String()}, "months": {"3"}},
		sopPlanPath(ss.draft) + "/edit": {"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}, "consensus:FASTENERS/EA/2026-11": {"55"}},
	}
	for path, v := range sent {
		status(t, path+" barred, sent", b.do(http.MethodPost, path, v), http.StatusForbidden)
	}
	if n := ss.writes.Load(); n != 0 {
		t.Errorf("barred: got %d writes, want none", n)
	}
}

// TestSopWritesStubbed: a review started leads to its version, whose page
// says so; a company or months not valid are refused before the API is
// asked, the API's refusal explained with what was typed; a consensus
// sends only the lines changed and leads back to the version; a quantity
// that is none, or no line changed, is refused before the API is asked;
// someone else's change meanwhile shows the version as it is now; a
// version that is no draft is not sent; fixing and submitting lead back
// to the version, which says which it became, and a refusal is explained.
func TestSopWritesStubbed(t *testing.T) {
	ss, b, token := newSopStub(t)
	draft := sopPlanPath(ss.draft)
	post := func(path string, v url.Values) response {
		form := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "if_match": {`"3"`}}
		for k, vs := range v {
			form[k] = vs
		}
		return b.do(http.MethodPost, path, form)
	}
	lines := func(nov, dec string) url.Values {
		return url.Values{"consensus:FASTENERS/EA/2026-11": {nov}, "consensus:FASTENERS/EA/2026-12": {dec}}
	}
	if r := post("/planning/sop/new", url.Values{"legal_entity_id": {ss.company.String()}, "months": {"2"}}); r.status != http.StatusSeeOther || r.location() != draft+"?done=created" {
		t.Errorf("started: got %d to %q, want 303 to the version", r.status, r.location())
	}
	if r := post(draft+"/edit", lines("50", "65.25")); r.status != http.StatusSeeOther || r.location() != draft+"?done=updated" {
		t.Errorf("saved: got %d to %q, want 303 to the version", r.status, r.location())
	}
	if got, want := ss.sent.Load().(string), `{"consensus":{"FASTENERS/EA/2026-12":"65.25"}}`; got != want {
		t.Errorf("the consensus sent: got %s, want %s", got, want)
	}
	if r := post(draft+"/fix", nil); r.location() != draft+"?done=fixed" {
		t.Errorf("fixed: got %d to %q, want 303 to the version, fixed", r.status, r.location())
	}
	if r := post(draft+"/submit", nil); r.location() != draft+"?done=submitted" {
		t.Errorf("submitted: got %d to %q, want 303 to the version, submitted", r.status, r.location())
	}
	ss.submitted.Store(ss.fixed.Load())
	if r := post(draft+"/submit", nil); r.location() != draft+"?done=fixed" {
		t.Errorf("submitted without approval: got %d to %q, want 303 to the version, fixed", r.status, r.location())
	}
	ss.created.Store(answer(422, problemJSON(422, "mrp.sop_plan_empty")))
	ss.fixed.Store(answer(409, problemJSON(409, "mrp.sop_approval_required")))
	for name, tc := range map[string]struct {
		r     func() response
		code  int
		wants []string
		sent  bool
	}{
		"nothing planned": {func() response {
			return post("/planning/sop/new", url.Values{"legal_entity_id": {ss.company.String()}, "months": {"4"}})
		}, http.StatusUnprocessableEntity, []string{"plans no material to review", `value="4"`}, true},
		"no company": {func() response { return post("/planning/sop/new", url.Values{"months": {"3"}}) }, http.StatusUnprocessableEntity, []string{"Choose a company."}, false},
		"13 months": {func() response {
			return post("/planning/sop/new", url.Values{"legal_entity_id": {ss.company.String()}, "months": {"13"}})
		}, http.StatusUnprocessableEntity, []string{"from 1 to 12"}, false},
		"no key":              {func() response { return post("/planning/sop/new", url.Values{"idempotency_key": {""}}) }, http.StatusBadRequest, nil, false},
		"unchanged":           {func() response { return post(draft+"/edit", lines("50", "60.5")) }, http.StatusUnprocessableEntity, []string{"Change the consensus of at least one line."}, false},
		"not one":             {func() response { return post(draft+"/edit", lines("5O", "-1")) }, http.StatusUnprocessableEntity, []string{"Enter a quantity of zero or more", `value="5O"`}, false},
		"not a draft":         {func() response { return post(sopPlanPath(ss.done)+"/edit", lines("1", "2")) }, http.StatusConflict, []string{"This version changes no more"}, false},
		"no version":          {func() response { return post(draft+"/edit", url.Values{"if_match": {""}}) }, http.StatusBadRequest, nil, false},
		"no decision version": {func() response { return post(draft+"/submit", url.Values{"if_match": {""}}) }, http.StatusBadRequest, nil, false},
		"approved":            {func() response { return post(draft+"/fix", nil) }, http.StatusConflict, []string{"The plan was not fixed", "submit the version for approval"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			was := ss.writes.Load()
			r := tc.r()
			status(t, name, r, tc.code)
			if tc.wants != nil {
				holds(t, name, r.page(t).raw, tc.wants...)
			}
			if sent := ss.writes.Load() != was; sent != tc.sent {
				t.Errorf("sent to the API: got %v, want %v", sent, tc.sent)
			}
		})
	}
	ss.updated.Store(answer(409, problemJSON(409, "mrp.sop_plan_submitted")))
	held := post(draft+"/edit", lines("70", "60.5"))
	status(t, "submitted meanwhile", held, http.StatusConflict)
	holds(t, "submitted meanwhile", held.page(t).raw, "Withdraw its request", `value="70"`)
	ss.updated.Store(answer(412, problemJSON(412, "request.version_mismatch")))
	moved := post(draft+"/edit", lines("70", "60.5"))
	status(t, "changed meanwhile", moved, http.StatusPreconditionFailed)
	if p := moved.page(t).raw; !strings.Contains(p, "Someone changed the plan meanwhile") || strings.Contains(p, `value="70"`) {
		t.Errorf("changed meanwhile: got %s, want the refusal and the version as it is now", moved.page(t).mainText())
	}
	status(t, "an action on no id", b.do(http.MethodPost, "/planning/sop/x/fix", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "a consensus on no id", b.do(http.MethodPost, "/planning/sop/x/edit", url.Values{"csrf_token": {token}}), http.StatusNotFound)
}

// TestSopUnavailable: an API that cannot answer makes each S&OP page
// unavailable, never half a page, and each write too: who the person is,
// the page's own read, or the write.
func TestSopUnavailable(t *testing.T) {
	ss, b, token := newSopStub(t)
	doc := sopPlanPath(ss.draft)
	sent := url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()}, "legal_entity_id": {ss.company.String()},
		"months": {"3"}, "consensus:FASTENERS/EA/2026-11": {"55"}, "consensus:FASTENERS/EA/2026-12": {"60.5"}}
	const me, list, one, create, update, decide = "GET /v1/me", "GET /v1/sop-plans", "GET /v1/sop-plans/", "POST /v1/sop-plans", "PATCH /v1/sop-plans/",
		"POST /v1/sop-plans/"
	for name, tc := range map[string]struct{ down, method, path string }{
		"the list: who am I":         {me, http.MethodGet, "/planning/sop"},
		"the list":                   {list, http.MethodGet, "/planning/sop"},
		"a version: who am I":        {me, http.MethodGet, doc},
		"a version":                  {one, http.MethodGet, doc},
		"the form: who am I":         {me, http.MethodGet, "/planning/sop/new"},
		"the consensus: who am I":    {me, http.MethodGet, doc + "/edit"},
		"the consensus":              {one, http.MethodGet, doc + "/edit"},
		"a review: who am I":         {me, http.MethodPost, "/planning/sop/new"},
		"a review":                   {create, http.MethodPost, "/planning/sop/new"},
		"a consensus: who am I":      {me, http.MethodPost, doc + "/edit"},
		"a consensus: the version":   {one, http.MethodPost, doc + "/edit"},
		"a consensus":                {update, http.MethodPost, doc + "/edit"},
		"a decision: who am I":       {me, http.MethodPost, doc + "/fix"},
		"a decision":                 {decide, http.MethodPost, doc + "/submit"},
		"a decision refused, reread": {one, http.MethodPost, doc + "/fix"},
	} {
		t.Run(name, func(t *testing.T) {
			ss.down.Store(tc.down)
			defer ss.down.Store("")
			if name == "a decision refused, reread" {
				ss.fixed.Store(answer(409, problemJSON(409, "mrp.sop_plan_fixed")))
			}
			var r response
			if tc.method == http.MethodPost {
				r = b.do(tc.method, tc.path, sent)
			} else {
				r = b.get(tc.path)
			}
			status(t, name, r, http.StatusServiceUnavailable)
		})
	}
}
