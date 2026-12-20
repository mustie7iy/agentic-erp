package web

import (
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
)

// riskStub is a stub API holding the risk register: an open risk rated
// both ways with an active control and one retired since (R1), a closed
// one (R2) and one of a status the workspace does not know (R3); the
// control library's active control; and one other active person. perms
// are the person's permissions; writes answer by operation as the test
// sets them, and sent keeps each write's body and If-Match.
type riskStub struct {
	st                            *stubbed
	perms                         atomic.Value
	mu                            sync.Mutex
	answers                       map[string]orgUnitAnswer
	sent                          map[string]string
	writes                        atomic.Int32
	open, closed, odd             uuid.UUID
	active, retired, third, other uuid.UUID
	risks                         map[uuid.UUID]gen.Risk
}

// riskPerms are every permission the lane's screens hide by.
var riskPerms = []string{permRiskRead, permRiskWrite, permGrcControlRead, permReadAccess}

// stubbedRisk is a risk in the status, rated inherently 3 × 4.
func stubbedRisk(id uuid.UUID, title, status string) gen.Risk {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	by := uuid.New()
	return gen.Risk{ID: id, Version: 3, CreatedAt: at, CreatedBy: by, UpdatedAt: at, Title: title, Category: "Payments", OwnerID: by,
		OwnerName: "Carla Controller", Likelihood: 3, Impact: 4, Score: 12, RatedAt: at, RatedBy: by, RatedByName: "Carla Controller",
		Controls: []gen.RiskControl{}, Status: status}
}

// newRiskStub is the stub behind a signed-in browser, and its CSRF
// token; every write answers 200 or 201 until a test says otherwise.
func newRiskStub(t *testing.T) (*riskStub, *browser, string) {
	t.Helper()
	k := &riskStub{open: uuid.New(), closed: uuid.New(), odd: uuid.New(), active: uuid.New(), retired: uuid.New(), third: uuid.New(), other: uuid.New(),
		sent: map[string]string{}}
	k.perms.Store(riskPerms)
	open, closed, odd := stubbedRisk(k.open, "Duplicate payments", "open"), stubbedRisk(k.closed, "Old risk", "closed"),
		stubbedRisk(k.odd, "Odd risk", "archived")
	at := open.RatedAt
	open.ResidualLikelihood, open.ResidualImpact, open.ResidualScore = gen.NewOptInt32(1), gen.NewOptInt32(4), gen.NewOptInt32(4)
	open.ResidualRatedAt, open.ResidualRatedBy, open.ResidualRatedByName = gen.NewOptDateTime(at), gen.NewOptUUID(k.other), gen.NewOptString("Ben Buyer")
	open.Controls = []gen.RiskControl{{ControlID: k.active, Code: "PAY-01", Status: "active"}, {ControlID: k.retired, Code: "PAY-02", Status: "retired"}}
	closed.CloseReason, closed.ClosedAt, closed.ClosedBy = gen.NewOptString("Checked at entry"), gen.NewOptDateTime(at), gen.NewOptUUID(k.other)
	closed.ClosedByName = gen.NewOptString("Ben Buyer")
	k.risks = map[uuid.UUID]gen.Risk{k.open: open, k.closed: closed, k.odd: odd}
	risk := mustJSON(t, &open)
	k.answers = map[string]orgUnitAnswer{"createRisk": {201, risk}, "updateRisk": {200, risk}, "closeRisk": {200, risk},
		"createRiskRating": {201, `{"id":"` + uuid.NewString() + `","risk_id":"` + k.open.String() + `","kind":"residual","likelihood":1,"impact":2,` +
			`"score":2,"rated_by":"` + k.other.String() + `","rated_by_name":"Ben Buyer","rated_at":"2026-11-21T09:00:00Z"}`}}
	control := gen.Control{ID: k.active, Version: 1, CreatedAt: at, CreatedBy: k.other, UpdatedAt: at, Code: "PAY-01", Objective: "Release by another",
		Process: "Payments", OwnerID: k.other, OwnerName: "Ben Buyer", Frequency: "continuous", Nature: "automated", Status: "active",
		FrameworkReferences: []string{}, CurrentPeriod: "2026-11"}
	third := control
	third.ID, third.Code, third.Objective = k.third, "PAY-03", "Three-way match"
	person := gen.Principal{ID: k.other, Version: 1, CreatedAt: at, CreatedBy: k.other, UpdatedAt: at, Kind: "human", DisplayName: "Ben Buyer",
		Status: "active"}
	ratings := &gen.RiskRatingPage{Items: []gen.RiskRating{{ID: uuid.New(), RiskID: k.open, Kind: "residual", Likelihood: 1, Impact: 4, Score: 4,
		RatedBy: k.other, RatedByName: "Ben Buyer", RatedAt: at}, {ID: uuid.New(), RiskID: k.open, Kind: "target", Likelihood: 3, Impact: 4,
		Score: 12, RatedBy: k.other, RatedByName: "Carla Controller", RatedAt: at}}, NextPageToken: gen.NewOptString("r 2")}
	k.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(k.perms.Load().([]string)...))(w, r) },
		"GET /v1/risks":           answerOf(t, &gen.RiskPage{Items: []gen.Risk{open, closed, odd}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/risks/":          k.read(t, answerOf(t, ratings)),
		"GET /v1/controls":        answerOf(t, &gen.ControlPage{Items: []gen.Control{control, third}}),
		"GET /v1/principals":      answerOf(t, &gen.PrincipalPage{Items: []gen.Principal{person}}),
		"GET /v1/principal-names": answer(200, `{"items":[]}`),
		"POST /v1/risks":          k.write("createRisk"),
		"PATCH /v1/risks/":        k.write("updateRisk"),
		"POST /v1/risks/": func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ":close") {
				k.write("closeRisk")(w, r)
				return
			}
			k.write("createRiskRating")(w, r)
		},
	}}
	_, b, token := stubStack(t, k.st)
	return k, b, token
}

// read answers a risk by its id, or its ratings with ratings (the stub's
// ratings, whichever risk is asked).
func (k *riskStub) read(t *testing.T, ratings http.HandlerFunc) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/ratings") {
			ratings(w, r)
			return
		}
		risk, ok := k.risks[uuid.MustParse(strings.TrimPrefix(r.URL.Path, "/v1/risks/"))]
		if !ok {
			answer(404, problemJSON(404, "request.not_found"))(w, r)
			return
		}
		answerOf(t, &risk)(w, r)
	}
}

// write answers a write of op as the test set it, keeping what it was
// sent and its If-Match.
func (k *riskStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		k.writes.Add(1)
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		k.mu.Lock()
		k.sent[op] = string(body) + " " + r.Header.Get("If-Match")
		a := k.answers[op]
		k.mu.Unlock()
		answer(a.status, a.body)(w, r)
	}
}

// refuse has the API refuse the write with the problem's code.
func (k *riskStub) refuse(op string, status int, code string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.answers[op] = orgUnitAnswer{status, problemJSON(status, code)}
}

// body is what the write was last sent, with its If-Match.
func (k *riskStub) body(op string) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.sent[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (k *riskStub) queried(key, value string) bool {
	k.st.mu.Lock()
	defer k.st.mu.Unlock()
	for _, q := range k.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// riskKeyKept checks the form to path on the answer holds the key sent,
// or a new one when kept is false.
func riskKeyKept(t *testing.T, what string, r response, path, key string, kept bool) {
	t.Helper()
	got := field(formTo(r.page(t), path), "idempotency_key")
	switch {
	case kept && got != key:
		t.Errorf("%s: the key %q, want the one sent kept", what, got)
	case !kept && (got == key || got == ""):
		t.Errorf("%s: the key %q, want a new one", what, got)
	}
}

// TestRisksStubbed: the register shows each risk with both its scores
// (the dash where it has no residual one), its owner, its controls and
// its status (one the workspace does not know as it is), with the next
// page asked for by the API's token, the filters passed on and the way to
// a new risk for a writer alone; a least score or an order that is none
// is refused before the API is asked; the API's refusal is explained and
// the API down fails the page.
func TestRisksStubbed(t *testing.T) {
	t.Parallel()
	k, b, _ := newRiskStub(t)
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"the list": {"/risks?page=n1&status=open&category=Payments&score_min=8&order_by=residual_score", http.StatusOK, []string{"Duplicate payments",
			"12 (3 × 4)", "4 (1 × 4)", "Carla Controller", "archived", `href="/risks/` + k.open.String() + `"`, `href="/risks/new"`, `page=n2`}, nil},
		"a score":  {"/risks?score_min=30", http.StatusBadRequest, []string{"A filter in the address is not valid"}, nil},
		"no score": {"/risks?score_min=x", http.StatusBadRequest, nil, nil},
		"an order": {"/risks?order_by=title", http.StatusBadRequest, nil, nil},
	})
	for key, value := range map[string]string{"page_token": "n1", "status": "open", "category": "Payments", "score_min": "8",
		"order_by": "residual_score desc"} {
		if !k.queried(key, value) {
			t.Errorf("the list: got no call with %s=%s", key, value)
		}
	}
	k.perms.Store([]string{permRiskRead})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"a reader": {"/risks", http.StatusOK, nil, []string{`href="/risks/new"`}}})
	k.st.routes["GET /v1/risks"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/risks")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The risks could not be shown", "identity.permission_missing")
	k.st.routes["GET /v1/risks"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/risks"), http.StatusServiceUnavailable)
	k.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	id := "/risks/" + k.open.String()
	for _, page := range []string{"/risks", "/risks/new", id, id + "/edit"} {
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
}

// TestRisksWeigh: a full page of 25 risks stays well under the page
// budget.
func TestRisksWeigh(t *testing.T) {
	t.Parallel()
	k, b, _ := newRiskStub(t)
	items := make([]gen.Risk, 0, riskPageSize)
	for range riskPageSize {
		r := stubbedRisk(uuid.New(), strings.Repeat("Duplicate payments to suppliers ", 4), "open")
		r.Controls = []gen.RiskControl{{ControlID: k.active, Code: "PAY-01", Status: "active"}}
		items = append(items, r)
	}
	k.st.routes["GET /v1/risks"] = answerOf(t, &gen.RiskPage{Items: items, NextPageToken: gen.NewOptString("n")})
	if got := len(b.get("/risks").page(t).raw); got > 100_000 {
		t.Errorf("the register of 25: got %d bytes, want under 100 KB", got)
	}
}

// TestRiskStubbed: an open risk's page shows its facts, controls (a
// retired one said so) and ratings with their next page, what was just
// done, its change form and both decisions to a writer; a reader is
// offered none, nor is a closed risk (which says why it was closed) or
// one of a status the workspace does not know; its ratings unread are
// said so; one not found or not an id is not found, one refused is
// explained on a page of its own.
func TestRiskStubbed(t *testing.T) {
	t.Parallel()
	k, b, _ := newRiskStub(t)
	open := "/risks/" + k.open.String()
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"open": {open + "?done=rate", http.StatusOK, []string{"The rating is recorded.", "PAY-01", "PAY-02", "Retired", "Ben Buyer", "target",
			`href="` + open + `?ratings=r+2"`, `href="` + open + `/edit"`, `action="` + open + `/rate"`, `action="` + open + `/close"`}, nil},
		"closed":    {"/risks/" + k.closed.String(), http.StatusOK, []string{"Checked at entry", "Ben Buyer"}, []string{`action="/risks/`, "/edit"}},
		"odd":       {"/risks/" + k.odd.String(), http.StatusOK, []string{"archived"}, []string{`action="/risks/`}},
		"not found": {"/risks/" + uuid.NewString(), http.StatusNotFound, nil, nil},
		"no id":     {"/risks/x", http.StatusNotFound, nil, nil},
	})
	if !k.queried("page_token", "") {
		t.Error("the open risk: got no call for its ratings' first page")
	}
	b.get(open + "?ratings=r2")
	if !k.queried("page_token", "r2") {
		t.Error("the ratings' next page: got no call with its token")
	}
	k.perms.Store([]string{permRiskRead})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"a reader": {open, http.StatusOK, nil, []string{open + "/edit", open + "/close"}}})
	reads := k.st.routes["GET /v1/risks/"]
	k.st.routes["GET /v1/risks/"] = k.read(t, answer(503, problemJSON(503, "platform.unavailable")))
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"ratings unread": {open, http.StatusOK, []string{`id="risk-ratings-unread"`}, nil}})
	k.st.routes["GET /v1/risks/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(open)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The risk could not be shown", "Back to the risks")
	k.st.routes["GET /v1/risks/"] = reads
}

// riskPost posts a form to path with the values, a key and If-Match
// unless they are given.
func riskPost(b *browser, token, path string, v url.Values) response {
	return orgUnitPost(b, token, path, v)
}

// TestRiskDecisionsStubbed: a rating is sent with its kind and levels and
// lands on the risk's page saying so; one without its levels stays on the
// page with its key kept and nothing sent; the API's refusal is explained
// with a new key; a closing is sent with its reason at the version read;
// one without its reason or with one too long stays with its key kept;
// refused, it is explained with a new key; a form without its key or
// If-Match is refused; one of an id that is none is not found; the API
// down fails the page.
func TestRiskDecisionsStubbed(t *testing.T) {
	t.Parallel()
	k, b, token := newRiskStub(t)
	open := "/risks/" + k.open.String()
	r := riskPost(b, token, open+"/rate", url.Values{"kind": {"residual"}, "likelihood": {"1"}, "impact": {"2"}})
	status(t, "rated", r, http.StatusSeeOther)
	holds(t, "rated", r.location(), open+"?done=rate")
	holds(t, "rated", k.body("createRiskRating"), `{"kind":"residual","likelihood":1,"impact":2}`)
	r = riskPost(b, token, open+"/close", url.Values{"comment": {" Checked at entry "}})
	status(t, "closed", r, http.StatusSeeOther)
	holds(t, "closed", r.location(), open+"?done=close")
	holds(t, "closed", k.body("closeRisk"), `{"reason":"Checked at entry"} "3"`)
	writes, key := k.writes.Load(), uuid.NewString()
	for name, tc := range map[string]struct {
		verb  string
		v     url.Values
		wants []string
	}{
		"no levels":  {"rate", url.Values{"kind": {"inherent"}, "likelihood": {"6"}}, []string{"Choose the likelihood", "Choose the impact"}},
		"no reason":  {"close", url.Values{"comment": {" "}}, []string{"Enter the reason."}},
		"a long one": {"close", url.Values{"comment": {strings.Repeat("x", 1001)}}, []string{"at most 1,000 characters"}},
	} {
		tc.v.Set("idempotency_key", key)
		r := riskPost(b, token, open+"/"+tc.verb, tc.v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.wants...)
		riskKeyKept(t, name, r, open+"/"+tc.verb, key, true)
	}
	if k.writes.Load() != writes {
		t.Error("decisions not valid: got a write, want none")
	}
	k.refuse("createRiskRating", 422, "grc.residual_above_inherent")
	r = riskPost(b, token, open+"/rate", url.Values{"idempotency_key": {key}, "kind": {"residual"}, "likelihood": {"5"}, "impact": {"5"}})
	status(t, "rating refused", r, http.StatusUnprocessableEntity)
	holds(t, "rating refused", r.page(t).mainText(), "The risk was not changed", "never raise it")
	riskKeyKept(t, "rating refused", r, open+"/rate", key, false)
	k.refuse("closeRisk", 409, "grc.risk_closed")
	r = riskPost(b, token, open+"/close", url.Values{"idempotency_key": {key}, "comment": {"Again"}})
	status(t, "closing refused", r, http.StatusConflict)
	holds(t, "closing refused", r.page(t).mainText(), "The risk is closed")
	riskKeyKept(t, "closing refused", r, open+"/close", key, false)
	k.refuse("closeRisk", 503, "platform.unavailable")
	k.refuse("createRiskRating", 503, "platform.unavailable")
	status(t, "closing, the API down", riskPost(b, token, open+"/close", url.Values{"comment": {"x"}}), http.StatusServiceUnavailable)
	status(t, "rating, the API down", riskPost(b, token, open+"/rate", url.Values{"likelihood": {"1"}, "impact": {"1"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", b.do(http.MethodPost, open+"/close", url.Values{"csrf_token": {token}, "idempotency_key": {key}}), http.StatusBadRequest)
	status(t, "no key", b.do(http.MethodPost, open+"/rate", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	for _, path := range []string{"/risks/x/rate", "/risks/x/close"} {
		status(t, path, riskPost(b, token, path, url.Values{}), http.StatusNotFound)
	}
	k.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	for _, path := range []string{open + "/rate", open + "/close"} {
		status(t, path+": the person unread", riskPost(b, token, path, url.Values{}), http.StatusServiceUnavailable)
	}
}

// TestRiskFormsStubbed: the new risk's form offers the tenant's active
// people and the person themselves as owners, the person chosen, and the
// library's active controls; the change form holds the risk as it is,
// its controls ticked and the retired one offered to untick; without the
// right to read access or the library, the person themselves and the
// risk's own controls are offered, the library said unread; an owner
// without a name is offered by its id; a person who may not write risks
// gets no form and nothing is sent; one of a risk not found or not an id
// is not found.
func TestRiskFormsStubbed(t *testing.T) {
	t.Parallel()
	k, b, token := newRiskStub(t)
	edit := "/risks/" + k.open.String() + "/edit"
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"new": {"/risks/new", http.StatusOK, []string{"Ben Buyer", "PAY-01 — Release by another", "Record the risk", `name="control_` + k.active.String()},
			[]string{"PAY-02"}},
		"edit": {edit, http.StatusOK, []string{`value="Duplicate payments"`, `name="if_match"`, "Carla Controller", "PAY-02 (retired",
			`checked id="risk-edit-control_` + k.retired.String()}, nil},
		"edit gone":  {"/risks/" + uuid.NewString() + "/edit", http.StatusNotFound, nil, nil},
		"edit no id": {"/risks/x/edit", http.StatusNotFound, nil, nil},
	})
	nameless := k.risks[k.open]
	nameless.OwnerName = ""
	k.risks[k.open] = nameless
	owner := nameless.OwnerID.String()
	holds(t, "an owner without a name", b.get(edit).page(t).raw, `value="`+owner+`">`+owner+`</option>`)
	status(t, "save not an id", riskPost(b, token, "/risks/x/edit", url.Values{}), http.StatusNotFound)
	k.perms.Store([]string{permRiskRead, permRiskWrite})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"no library": {edit, http.StatusOK, []string{"could not be read, or you may not read it", "PAY-01"},
		[]string{"Ben Buyer", "Release by another"}}})
	k.perms.Store(riskPerms)
	k.st.routes["GET /v1/controls"] = answer(503, problemJSON(503, "platform.unavailable"))
	k.st.routes["GET /v1/principals"] = answer(503, problemJSON(503, "platform.unavailable"))
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"lists unread": {"/risks/new", http.StatusOK, []string{"could not be read"}, []string{"Ben Buyer"}}})
	k.perms.Store([]string{permRiskRead})
	for name, path := range map[string]string{"new": "/risks/new", "edit": edit} {
		r := b.get(path)
		status(t, name+" barred", r, http.StatusForbidden)
		holds(t, name+" barred", r.page(t).mainText(), "grc.risk.write")
		status(t, name+" barred send", riskPost(b, token, path, url.Values{"title": {"x"}}), http.StatusForbidden)
	}
	if k.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
}

// TestRiskCreateStubbed: a risk is recorded with its texts trimmed, its
// owner, levels and the controls ticked, and its page says so; fields
// missing or wrong stay on the form with nothing sent and the key kept;
// the API's refusal is said above the form with a new key; a form
// without its key is refused; the API down fails the page.
func TestRiskCreateStubbed(t *testing.T) {
	t.Parallel()
	k, b, token := newRiskStub(t)
	good := url.Values{"title": {" Duplicate payments "}, "category": {"Payments"}, "owner_id": {k.other.String()}, "likelihood": {"3"},
		"impact": {"4"}, "control_" + k.active.String(): {"true"}, "control_" + uuid.NewString(): {"true"}}
	r := riskPost(b, token, "/risks/new", good)
	status(t, "created", r, http.StatusSeeOther)
	holds(t, "created", r.location(), "/risks/"+k.open.String()+"?done=created")
	holds(t, "created", k.body("createRisk"), `{"title":"Duplicate payments","category":"Payments","owner_id":"`+k.other.String()+
		`","likelihood":3,"impact":4,"control_ids":["`+k.active.String()+`"]}`)
	writes, key := k.writes.Load(), uuid.NewString()
	for name, v := range map[string]url.Values{
		"empty":    {"idempotency_key": {key}, "owner_id": {""}},
		"an owner": {"idempotency_key": {key}, "title": {"T"}, "category": {"C"}, "owner_id": {"x"}, "likelihood": {"1"}, "impact": {"1"}},
	} {
		r := riskPost(b, token, "/risks/new", v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), "Correct the fields below", "Choose the risk's owner.")
		riskKeyKept(t, name, r, "/risks/new", key, true)
	}
	if k.writes.Load() != writes {
		t.Error("forms not valid: got a write, want none")
	}
	k.refuse("createRisk", 422, "grc.invalid_owner")
	good.Set("idempotency_key", key)
	r = riskPost(b, token, "/risks/new", good)
	status(t, "refused", r, http.StatusUnprocessableEntity)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The risk was not recorded", "not an agent or a service")
	holds(t, "refused", p.raw, `value="Duplicate payments"`)
	riskKeyKept(t, "refused", r, "/risks/new", key, false)
	status(t, "no key", b.do(http.MethodPost, "/risks/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	k.refuse("createRisk", 503, "platform.unavailable")
	good.Del("idempotency_key")
	status(t, "the API down", riskPost(b, token, "/risks/new", good), http.StatusServiceUnavailable)
	k.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the person unread", riskPost(b, token, "/risks/new", good), http.StatusServiceUnavailable)
}

// TestRiskChangeStubbed: a change sends what differs as a merge patch at
// the version read (a title alone, another owner, the controls as a whole
// and every control removed as an empty list) and lands on the risk's
// page; nothing changed or no title stays on the form with nothing sent;
// the API's refusal is said on the form drawn again on the risk as it is
// now with a new key; the risk gone meanwhile is not found; the API down
// fails the page.
func TestRiskChangeStubbed(t *testing.T) {
	t.Parallel()
	k, b, token := newRiskStub(t)
	edit := "/risks/" + k.open.String() + "/edit"
	owner := k.risks[k.open].OwnerID.String()
	both := url.Values{"control_" + k.active.String(): {"true"}, "control_" + k.retired.String(): {"true"}}
	with := func(v url.Values, more url.Values) url.Values {
		for name, vs := range more {
			v[name] = vs
		}
		return v
	}
	for name, tc := range map[string]struct {
		v    url.Values
		want string
	}{
		"a title":    {with(url.Values{"title": {"Late payments"}, "category": {"Payments"}, "owner_id": {owner}}, both), `{"title":"Late payments"} "3"`},
		"an owner":   {with(url.Values{"title": {"Duplicate payments"}, "category": {"Treasury"}, "owner_id": {k.other.String()}}, both), `{"category":"Treasury","owner_id":"` + k.other.String() + `"}`},
		"no retired": {url.Values{"title": {"Duplicate payments"}, "category": {"Payments"}, "owner_id": {owner}, "control_" + k.active.String(): {"true"}}, `{"control_ids":["` + k.active.String() + `"]}`},
		"swapped": {url.Values{"title": {"Duplicate payments"}, "category": {"Payments"}, "owner_id": {owner}, "control_" + k.active.String(): {"true"},
			"control_" + k.third.String(): {"true"}}, `{"control_ids":["` + k.active.String() + `","` + k.third.String() + `"]}`},
		"no controls": {url.Values{"title": {"Duplicate payments"}, "category": {"Payments"}, "owner_id": {owner}}, `{"control_ids":[]}`},
	} {
		r := riskPost(b, token, edit, tc.v)
		status(t, name, r, http.StatusSeeOther)
		holds(t, name, r.location(), "?done=changed")
		holds(t, name, k.body("updateRisk"), tc.want)
	}
	writes := k.writes.Load()
	for name, v := range map[string]url.Values{
		"nothing":  with(url.Values{"title": {"Duplicate payments"}, "category": {"Payments"}, "owner_id": {owner}}, both),
		"no title": {"title": {""}, "category": {"Payments"}, "owner_id": {owner}},
	} {
		status(t, name, riskPost(b, token, edit, v), http.StatusUnprocessableEntity)
	}
	if k.writes.Load() != writes {
		t.Error("changes not valid: got a write, want none")
	}
	k.refuse("updateRisk", 412, "request.version_mismatch")
	key := uuid.NewString()
	r := riskPost(b, token, edit, url.Values{"idempotency_key": {key}, "title": {"Late"}, "category": {"Payments"}, "owner_id": {owner}})
	status(t, "refused", r, http.StatusPreconditionFailed)
	holds(t, "refused", r.page(t).mainText(), "The risk was not changed", "changed or rated since this page was read")
	riskKeyKept(t, "refused", r, edit, key, false)
	k.refuse("updateRisk", 503, "platform.unavailable")
	status(t, "the API down", riskPost(b, token, edit, url.Values{"title": {"Late"}, "category": {"Payments"}, "owner_id": {owner}}),
		http.StatusServiceUnavailable)
	k.refuse("updateRisk", 409, "grc.risk_closed")
	reads := 0
	risks := k.st.routes["GET /v1/risks/"]
	k.st.routes["GET /v1/risks/"] = func(w http.ResponseWriter, r *http.Request) {
		if reads++; reads > 1 {
			answer(404, problemJSON(404, "request.not_found"))(w, r)
			return
		}
		risks(w, r)
	}
	late := url.Values{"title": {"Late"}, "category": {"Payments"}, "owner_id": {owner}}
	status(t, "gone meanwhile", riskPost(b, token, edit, late), http.StatusNotFound)
	status(t, "gone", riskPost(b, token, edit, late), http.StatusNotFound)
	status(t, "no If-Match", b.do(http.MethodPost, edit, url.Values{"csrf_token": {token}, "idempotency_key": {key}}), http.StatusBadRequest)
}

// TestRiskInstantsOwn: a residual rating or a closing whose instant the
// API leaves out is shown without one, never with another field's (the
// inherent rating's, the last change's); the rating form sends the kind
// it shows, inherent until another is chosen.
func TestRiskInstantsOwn(t *testing.T) {
	t.Parallel()
	k, b, _ := newRiskStub(t)
	closed := k.risks[k.closed]
	closed.UpdatedAt = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	closed.ClosedAt = gen.OptDateTime{}
	closed.ResidualScore, closed.ResidualLikelihood, closed.ResidualImpact = gen.NewOptInt32(4), gen.NewOptInt32(1), gen.NewOptInt32(4)
	closed.ResidualRatedByName = gen.NewOptString("Ben Buyer")
	k.risks[k.closed] = closed
	k.st.routes["GET /v1/risks/"] = k.read(t, answer(503, problemJSON(503, "platform.unavailable"))) // no ratings' instants
	got := b.get("/risks/" + k.closed.String()).page(t).raw
	for _, instant := range []string{"2026-11-20T09:00:00Z", "2026-11-25T09:00:00Z"} {
		if n := strings.Count(got, `datetime="`+instant+`"`); n != 1 {
			t.Errorf("the instant %s: got it %d times, want once (its own field alone)", instant, n)
		}
	}
	open := b.get("/risks/" + k.open.String()).page(t).raw
	holds(t, "the rating's kind", open, `<option selected value="inherent">`)
}
