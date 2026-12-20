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

// profitCtrStub is a stub API holding profit center PC10 (active, of
// segment SEG1 and company 2000, with a change waiting), PC20 (pending,
// of no segment), PC30 (rejected), segments SEG1 and SEG2, and companies
// 2000 and 1000. perms are the person's permissions, down names the one
// call that answers 503 ("" for none), answers the writes by operation,
// and bodies keeps what each write was sent.
type profitCtrStub struct {
	st                          *stubbed
	perms, down                 atomic.Value
	mu                          sync.Mutex
	answers                     map[string]http.HandlerFunc
	bodies                      map[string]string
	writes                      atomic.Int32
	pc, pending, rejected       uuid.UUID
	seg, seg2, co1, co2, change uuid.UUID
}

// profitCtrPerms are every permission the lane's screens hide by.
var profitCtrPerms = []string{permReadCenters, permChangeCenters, permReadCompanies, permReadApprovals, permReadAudit}

// profitCtrDay is a day of 2026.
func profitCtrOn(month time.Month, d int) time.Time {
	return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC)
}

// stubbedProfitCtr is a profit center as the API answers it.
func stubbedProfitCtr(id uuid.UUID, code, status string, companies ...uuid.UUID) gen.ProfitCenter {
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	return gen.ProfitCenter{ID: id, Version: 3, CreatedAt: at, CreatedBy: id, UpdatedAt: at, Code: code, Name: "Center " + code, Responsible: "Jane Doe",
		Status: status, LegalEntityIds: companies, Periods: []gen.ProfitCenterPeriod{}}
}

// stubbedSegment is a segment as the API answers it.
func stubbedSegment(id uuid.UUID, code, name string) gen.Segment {
	at := time.Date(2026, 10, 21, 9, 0, 0, 0, time.UTC)
	return gen.Segment{ID: id, Version: 2, CreatedAt: at, CreatedBy: id, UpdatedAt: at, Code: code, Name: name}
}

// stubbedChange is a center change as the API answers it.
func stubbedChange(id, center uuid.UUID, kind, status string) gen.CenterChange {
	at := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	return gen.CenterChange{ID: id, Version: 1, CreatedAt: at, CreatedBy: center, UpdatedAt: at, ProfitCenterID: gen.NewOptUUID(center), Kind: kind,
		Payload: gen.CenterChangePayload{}, Reason: "Region closes", Status: status, RequestedBy: center}
}

// newProfitCtrStub is the stub behind a signed-in browser, and its CSRF
// token; every write answers 200 or 201 until a test says otherwise.
func newProfitCtrStub(t *testing.T) (*profitCtrStub, *browser, string) {
	t.Helper()
	ps := &profitCtrStub{pc: uuid.New(), pending: uuid.New(), rejected: uuid.New(), seg: uuid.New(), seg2: uuid.New(), co1: uuid.New(), co2: uuid.New(),
		change: uuid.New(), bodies: map[string]string{}}
	ps.perms.Store(profitCtrPerms)
	ps.down.Store("")
	pc := stubbedProfitCtr(ps.pc, "PC10", "active", ps.co1)
	pc.Description, pc.SegmentID, pc.PendingChangeID = gen.NewOptString("North"), gen.NewOptUUID(ps.seg), gen.NewOptUUID(ps.change)
	pc.ValidFrom, pc.Periods = gen.NewOptDate(profitCtrOn(1, 1)), []gen.ProfitCenterPeriod{
		{ValidFrom: profitCtrOn(1, 1), ValidTo: gen.NewOptDate(profitCtrOn(7, 1)), Locked: true}, {ValidFrom: profitCtrOn(7, 1)}}
	pending := stubbedProfitCtr(ps.pending, "PC20", "pending", ps.co1, uuid.New())
	pending.ValidTo = gen.NewOptDate(profitCtrOn(12, 31))
	odd := stubbedProfitCtr(uuid.New(), "PC40", "frozen")
	centers := map[string]*gen.ProfitCenter{ps.pc.String(): &pc, ps.pending.String(): &pending}
	rejected := stubbedProfitCtr(ps.rejected, "PC30", "rejected", ps.co1)
	centers[ps.rejected.String()] = &rejected
	seg, seg2 := stubbedSegment(ps.seg, "SEG1", "Segment one"), stubbedSegment(ps.seg2, "SEG2", "Segment two")
	seg.Description = gen.NewOptString("Retail")
	segments := map[string]*gen.Segment{ps.seg.String(): &seg, ps.seg2.String(): &seg2}
	waiting := stubbedChange(ps.change, ps.pc, "redate", "pending")
	applied := stubbedChange(uuid.New(), ps.pc, "split", "odd")
	applied.AppliedAt = gen.NewOptDateTime(time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC))
	ps.answers = map[string]http.HandlerFunc{
		"createProfitCenter": answer(201, mustJSON(t, &pending)), "updateProfitCenter": answerOf(t, &pc),
		"redateProfitCenter": answerOf(t, &waiting), "lockProfitCenter": answerOf(t, &waiting), "moveProfitCenter": answerOf(t, &waiting),
		"assignProfitCenter": answerOf(t, &waiting), "createSegment": answer(201, mustJSON(t, &seg2)), "updateSegment": answerOf(t, &seg),
	}
	write := func(op string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			ps.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			ps.mu.Lock()
			ps.bodies[op] = string(body)
			h := ps.answers[op]
			ps.mu.Unlock()
			h(w, r)
		}
	}
	verbs := map[string]string{":redate": "redateProfitCenter", ":lock": "lockProfitCenter", ":move": "moveProfitCenter", ":assign": "assignProfitCenter"}
	notFound := answer(404, problemJSON(404, "request.not_found"))
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(ps.perms.Load().([]string)...))(w, r) },
		"GET /v1/profit-centers": answerOf(t, &gen.ProfitCenterPage{Items: []gen.ProfitCenter{pc, pending, odd},
			NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/profit-centers/": func(w http.ResponseWriter, r *http.Request) {
			id, paths := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/profit-centers/"), "/hierarchy-paths")
			if paths && id == ps.pending.String() {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			if paths {
				ps.routeOf("paths")(w, r)
				return
			}
			c, ok := centers[id]
			if !ok {
				notFound(w, r)
				return
			}
			answerOf(t, c)(w, r)
		},
		"paths": answerOf(t, &gen.CenterPathPage{Items: []gen.CenterPath{
			{HierarchyID: uuid.New(), HierarchyCode: "STANDARD", IsStandard: true, Nodes: []gen.CenterPathNode{{ID: uuid.New(), Code: "ROOT", Name: "Root"},
				{ID: uuid.New(), Code: "LEAF", Name: "Leaf"}}},
			{HierarchyID: uuid.New(), HierarchyCode: "ALT", Nodes: []gen.CenterPathNode{{ID: uuid.New(), Code: "R2", Name: "Other"}}},
		}, NextPageToken: gen.NewOptString("p2")}),
		"POST /v1/profit-centers": write("createProfitCenter"),
		"POST /v1/profit-centers/": func(w http.ResponseWriter, r *http.Request) {
			for suffix, op := range verbs {
				if strings.HasSuffix(r.URL.Path, suffix) {
					write(op)(w, r)
					return
				}
			}
			notFound(w, r)
		},
		"PATCH /v1/profit-centers/": write("updateProfitCenter"),
		"GET /v1/center-changes": answerOf(t, &gen.CenterChangePage{Items: []gen.CenterChange{waiting, applied},
			NextPageToken: gen.NewOptString("c2")}),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(ps.co1, "2000", "Acme GmbH", "DE", "EUR")+`,`+
			companyJSON(ps.co2, "1000", "Acme Inc", "US", "USD")+`]}`),
		"GET /v1/legal-entities/": func(w http.ResponseWriter, r *http.Request) {
			answer(200, `{"legal_entity_id":"`+ps.co1.String()+`","date":"2026-12-13","time_zone":"Europe/Berlin"}`)(w, r)
		},
		"GET /v1/segments": answerOf(t, &gen.SegmentPage{Items: []gen.Segment{seg, seg2}, NextPageToken: gen.NewOptString("s2")}),
		"GET /v1/segments/": func(w http.ResponseWriter, r *http.Request) {
			sg, ok := segments[strings.TrimPrefix(r.URL.Path, "/v1/segments/")]
			if !ok {
				notFound(w, r)
				return
			}
			answerOf(t, sg)(w, r)
		},
		"POST /v1/segments":   write("createSegment"),
		"PATCH /v1/segments/": write("updateSegment"),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	ps.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		ps.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if ps.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, ps.st)
	return ps, b, token
}

// routeOf is a route of the stub by its key; a key with no method is
// one a route calls itself (the hierarchy paths).
func (ps *profitCtrStub) routeOf(key string) http.HandlerFunc { return ps.st.routes[key] }

// answerWith sets the answer of a write.
func (ps *profitCtrStub) answerWith(op string, h http.HandlerFunc) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.answers[op] = h
}

// body is what the write was last sent.
func (ps *profitCtrStub) body(op string) string {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.bodies[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (ps *profitCtrStub) queried(key, value string) bool {
	ps.st.mu.Lock()
	defer ps.st.mu.Unlock()
	for _, q := range ps.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// profitCtrCheck is one page of the stub: its address, the status and
// what it holds (its text or its markup).
type profitCtrCheck struct {
	path  string
	code  int
	wants []string
}

// checkProfitCtrPages gets each page and checks it.
func checkProfitCtrPages(t *testing.T, b *browser, cases map[string]profitCtrCheck) {
	t.Helper()
	for name, tc := range cases {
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
}

// TestProfitCtrListStubbed: the list opens on the active profit centers
// by code with a next page asked for by the API's token, each with its
// segment, its companies by name and its status (one the workspace does
// not know as it is), the way to a new one and the filters; a tab asks
// for its status, all asks for none; a code is sent in capitals and one
// not of the API's shape is said on its field; a company that is no id is
// refused before the API is asked; a reader is offered no new one;
// segments that cannot be read are not offered; the API's refusal is
// explained and its failure fails the page.
func TestProfitCtrListStubbed(t *testing.T) {
	ps, b, _ := newProfitCtrStub(t)
	checkProfitCtrPages(t, b, map[string]profitCtrCheck{
		"the list": {"/profit-centers?page=n1", http.StatusOK, []string{"PC10", "Center PC10", "SEG1", "Acme GmbH", "Change waiting", "frozen",
			`href="/profit-centers?page=n2"`, `href="/profit-centers/` + ps.pc.String() + `"`, `href="/profit-centers/new"`, "SEG2 Segment two",
			`href="/segments"`}},
		"pending": {"/profit-centers?status=pending", http.StatusOK, []string{"PC20"}},
		"all":     {"/profit-centers?status=all&code=pc10", http.StatusOK, []string{"PC10"}},
		"a code":  {"/profit-centers?code=x!", http.StatusBadRequest, []string{"A code is one to ten capital letters"}},
		"an id":   {"/profit-centers?legal_entity_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"by tab":  {"/profit-centers?status=active", http.StatusOK, []string{`aria-current`}},
	})
	for key, value := range map[string]string{"status": "pending", "code": "PC10", "page_token": "n1"} {
		if !ps.queried(key, value) {
			t.Errorf("the list: got no call with %s=%s", key, value)
		}
	}
	if !ps.queried("status", "active") {
		t.Error("the list: got no call for the active ones, want them by default")
	}
	ps.down.Store("GET /v1/segments")
	if p := b.get("/profit-centers").page(t); strings.Contains(p.raw, `name="segment_id"`) {
		t.Error("segments unread: got a segment filter, want none")
	}
	ps.down.Store("")
	ps.perms.Store([]string{permReadCenters})
	if p := b.get("/profit-centers").page(t); strings.Contains(p.raw, `href="/profit-centers/new"`) || strings.Contains(p.raw, `name="segment_id"`) == false {
		t.Error("a reader: got the way to a new one, or no segment filter")
	}
	ps.perms.Store(profitCtrPerms)
	ps.down.Store("GET /v1/profit-centers")
	status(t, "the API down", b.get("/profit-centers"), http.StatusServiceUnavailable)
	ps.down.Store("")
	ps.st.routes["GET /v1/profit-centers"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/profit-centers")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The profit centers cannot be shown", "identity.permission_missing")
	ps.down.Store("GET /v1/me")
	for _, page := range []string{"/profit-centers", "/profit-centers/" + ps.pc.String(), "/profit-centers/new", "/segments", "/segments/new",
		"/segments/" + ps.seg.String()} {
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
}

// TestProfitCtrDocumentStubbed: a profit center's page with what was
// just done, its change waiting with the ways to it and to the
// approvals, its requests, its segment by code and name, its periods
// (one locked), its hierarchies from the top and its changes (a kind
// and status the workspace does not know as they are), the next pages of
// both lists; a pending center offers its texts alone, a rejected one
// nothing, nor does a reader's; either list refused is explained in its
// place, and either down fails the page; a segment that cannot be read is
// shown by its id; one not found or not an id is not found, one refused
// is explained on a page of its own.
func TestProfitCtrDocumentStubbed(t *testing.T) {
	ps, b, _ := newProfitCtrStub(t)
	path := "/profit-centers/" + ps.pc.String()
	checkProfitCtrPages(t, b, map[string]profitCtrCheck{
		"the center": {path + "?done=lock", http.StatusOK, []string{"Your request waits for approval.", "A change waits for approval",
			`href="/center-changes/` + ps.change.String() + `"`, `href="/approvals"`, `href="` + path + `/redate"`, `href="` + path + `/lock"`,
			`href="` + path + `/move"`, `href="` + path + `/assign"`, `href="` + path + `/edit"`, "SEG1 Segment one", `href="/segments/` + ps.seg.String() + `"`,
			"North", "Acme GmbH", "Locked", "Allowed", "STANDARD", "ROOT Root › LEAF Leaf", "New validity", "split", "odd", "Region closes",
			`href="` + path + `?paths_page=p2"`, `href="` + path + `?changes_page=c2"`, `href="/hierarchies/`, "Show its audit history"}},
		"pending":   {"/profit-centers/" + ps.pending.String(), http.StatusOK, []string{"Waiting for approval", `/edit"`}},
		"its texts": {"/profit-centers/" + ps.pending.String() + "/edit", http.StatusOK, []string{`value="Center PC20"`}},
		"not found": {"/profit-centers/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":     {"/profit-centers/x", http.StatusNotFound, nil},
	})
	for name, id := range map[string]uuid.UUID{"pending": ps.pending, "rejected": ps.rejected} {
		p := b.get("/profit-centers/" + id.String()).page(t)
		if strings.Contains(p.raw, "/redate\"") {
			t.Errorf("a %s center: got its requests, want none", name)
		}
		if name == "rejected" && strings.Contains(p.raw, "/edit\"") {
			t.Error("a rejected center: got the form of its texts, want none")
		}
	}
	b.get(path + "?paths_page=p2&changes_page=c2")
	if !ps.queried("page_token", "p2") || !ps.queried("page_token", "c2") || !ps.queried("order_by", "created_at desc") {
		t.Error("next pages: got no list asked for by its token, or the changes not newest first")
	}
	ps.perms.Store([]string{permReadCenters})
	p := b.get(path).page(t)
	for _, barred := range []string{`/redate"`, `/edit"`, `href="/approvals"`, "Show its audit history"} {
		if strings.Contains(p.raw, barred) {
			t.Errorf("a reader: got %q, want nothing they may not use", barred)
		}
	}
	ps.perms.Store(profitCtrPerms)
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for _, list := range []string{"paths", "GET /v1/center-changes"} {
		was := ps.st.routes[list]
		ps.st.routes[list] = refused
		r := b.get(path)
		status(t, list+" refused", r, http.StatusOK)
		holds(t, list+" refused", r.page(t).mainText(), "cannot be shown", "identity.permission_missing")
		ps.st.routes[list] = answer(503, problemJSON(503, "platform.unavailable"))
		status(t, list+" down", b.get(path), http.StatusServiceUnavailable)
		ps.st.routes[list] = was
	}
	ps.down.Store("GET /v1/segments/")
	holds(t, "the segment unread", b.get(path).page(t).mainText(), ps.seg.String())
	ps.down.Store("GET /v1/profit-centers/")
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
	ps.down.Store("")
	ps.st.routes["GET /v1/profit-centers/"] = refused
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The profit center cannot be shown", "Back to the profit centers")
}

// profitCtrPost posts a form to the address with the values, the CSRF
// token and, unless they hold one, a fresh idempotency key.
func profitCtrPost(b *browser, token, path string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, path, v)
}

// TestProfitCtrNewStubbed: the form offers the segments and the
// companies, the one company of a person who sees one ticked and its
// today the first day; a profit center is sent as typed (its code in
// capitals, its segment and companies by id) and its page says it was
// requested; what is wrong stays on the form with nothing sent; the
// API's refusal is said above the form and beside the fields it names;
// a form without its key is refused; a person who may not request one
// gets no form and nothing is read or sent; the API down fails the page.
func TestProfitCtrNewStubbed(t *testing.T) {
	ps, b, token := newProfitCtrStub(t)
	checkProfitCtrPages(t, b, map[string]profitCtrCheck{
		"the form": {"/profit-centers/new", http.StatusOK, []string{"SEG1 Segment one", "Acme GmbH", "Acme Inc", `name="legal_entity_ids"`,
			"Send the request"}},
	})
	good := func() url.Values {
		return url.Values{"code": {"pc50"}, "name": {"North"}, "description": {"Sales"}, "responsible": {"Jane Doe"}, "segment_id": {ps.seg.String()},
			"valid_from": {"2026-01-01"}, "valid_to": {"2027-01-01"}, "legal_entity_ids": {ps.co1.String(), ps.co2.String()}, "reason": {"New region"}}
	}
	done := profitCtrPost(b, token, "/profit-centers/new", good())
	status(t, "requested", done, http.StatusSeeOther)
	if got, want := done.location(), "/profit-centers/"+ps.pending.String()+"?done=created"; got != want {
		t.Errorf("requested: got %q, want %q", got, want)
	}
	want := `{"code":"PC50","name":"North","description":"Sales","responsible":"Jane Doe","segment_id":"` + ps.seg.String() + `","legal_entity_ids":["` +
		ps.co1.String() + `","` + ps.co2.String() + `"],"valid_from":"2026-01-01","valid_to":"2027-01-01","reason":"New region"}`
	if got := ps.body("createProfitCenter"); got != want {
		t.Errorf("requested: sent %s, want %s", got, want)
	}
	holds(t, "requested", b.get(done.location()).page(t).mainText(), "The profit center was requested.")
	writes := ps.writes.Load()
	long := strings.Repeat("x", 101)
	for name, tc := range map[string]struct {
		set   url.Values
		wants []string
	}{
		"empty": {url.Values{"code": {""}, "name": {""}, "responsible": {""}, "valid_from": {""}, "reason": {""}, "legal_entity_ids": nil},
			[]string{"Fill this in.", "Choose at least one company.", "Enter the reason."}},
		"shapes": {url.Values{"code": {"x!"}, "name": {long}, "valid_from": {"1 Jan"}, "segment_id": {"x"}, "legal_entity_ids": {"x"}},
			[]string{"A code is one to ten", "This text is too long", "Enter a date as year-month-day", "Choose a segment from the list.",
				"Choose at least one company."}},
	} {
		v := good()
		for k, vals := range tc.set {
			v[k] = vals
		}
		key := uuid.NewString()
		v.Set("idempotency_key", key)
		r := profitCtrPost(b, token, "/profit-centers/new", v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), append([]string{"Check these fields"}, tc.wants...)...)
		if got := field(r.page(t).form("/profit-centers/new"), "idempotency_key"); got != key {
			t.Errorf("%s: got key %q, want the one sent, %q (nothing was sent under it)", name, got, key)
		}
	}
	if got := ps.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	ps.answerWith("createProfitCenter", answer(409, `{"type":"about:blank","title":"Stubbed","status":409,"code":"ledger.profit_center_exists",`+
		`"errors":[{"field":"code","code":"taken","message":"taken"},{"field":"legal_entity_ids[0]","code":"x","message":"x"},{"field":"other","code":"x","message":"x"}]}`))
	r := profitCtrPost(b, token, "/profit-centers/new", good())
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The profit center was not requested", "Another profit center already has this code.", "Check these fields")
	if got := field(formTo(p, "/profit-centers/new"), "code"); got != "PC50" {
		t.Errorf("refused: the code typed kept as %q, want PC50", got)
	}
	status(t, "no key", b.do(http.MethodPost, "/profit-centers/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	ps.answerWith("createProfitCenter", answer(409, problemJSON(409, "ledger.profit_center_exists")))
	holds(t, "refused without a field", profitCtrPost(b, token, "/profit-centers/new", good()).page(t).raw, `id="profitctr-code-error"`)
	ps.answerWith("createProfitCenter", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", profitCtrPost(b, token, "/profit-centers/new", good()), http.StatusServiceUnavailable)
	ps.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(ps.co1, "2000", "Acme GmbH", "DE", "EUR")+`]}`)
	holds(t, "one company", b.get("/profit-centers/new").page(t).raw, `value="2026-12-13"`, `checked`)
	ps.perms.Store([]string{permReadCenters})
	writes = ps.writes.Load()
	for name, r := range map[string]response{"the form": b.get("/profit-centers/new"), "a send": profitCtrPost(b, token, "/profit-centers/new", good())} {
		status(t, "barred "+name, r, http.StatusForbidden)
		holds(t, "barred "+name, r.page(t).mainText(), "You may not request profit centers")
	}
	if ps.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// profitCtrSend posts a profit center's form verb with the values, its
// If-Match and a fresh key.
func profitCtrSend(b *browser, token string, id uuid.UUID, verb string, v url.Values) response {
	v.Set("if_match", `"3"`)
	return profitCtrPost(b, token, "/profit-centers/"+id.String()+"/"+verb, v)
}

// TestProfitCtrRequestsStubbed: each form is filled with what the
// center holds (a move's segments, an assignment's companies but those
// it has), and sends what its operation takes: the texts as a merge patch
// of what differs (a description emptied cleared, nothing changed an
// empty patch), a validity with an empty end open-ended, a lock or its
// lifting, a move to no segment or to one, further companies; done, the
// center's page says so; what is wrong stays on the form with nothing
// sent; the API's refusal is explained with what was typed kept; a form
// without its If-Match is refused, one of a center not found or not an id
// is not found; a person who may not change centers gets no form and
// nothing is sent; the API down fails the page.
func TestProfitCtrRequestsStubbed(t *testing.T) {
	ps, b, token := newProfitCtrStub(t)
	path := "/profit-centers/" + ps.pc.String()
	checkProfitCtrPages(t, b, map[string]profitCtrCheck{
		"edit":      {path + "/edit", http.StatusOK, []string{`value="Center PC10"`, "North", `value="Jane Doe"`, `name="if_match" type="hidden" value="&#34;3&#34;"`}},
		"redate":    {path + "/redate", http.StatusOK, []string{`value="2026-01-01"`}},
		"lock":      {path + "/lock", http.StatusOK, []string{"Lock postings", "erp-btn--danger"}},
		"move":      {path + "/move", http.StatusOK, []string{"SEG2 Segment two", "No segment"}},
		"assign":    {path + "/assign", http.StatusOK, []string{"Acme Inc", "Assigned to"}},
		"not found": {"/profit-centers/" + uuid.New().String() + "/move", http.StatusNotFound, nil},
		"no id":     {"/profit-centers/x/move", http.StatusNotFound, nil},
	})
	if p := b.get(path + "/assign").page(t); strings.Contains(p.raw, `value="`+ps.co1.String()+`"`) {
		t.Error("assign: got the company it has, want only further ones")
	}
	for name, tc := range map[string]struct {
		verb string
		v    url.Values
		op   string
		want string
	}{
		"texts":       {"edit", url.Values{"name": {"North"}, "description": {""}, "responsible": {"Jane Doe"}}, "updateProfitCenter", `{"name":"North","description":null}`},
		"no change":   {"edit", url.Values{"name": {"Center PC10"}, "description": {"North"}, "responsible": {"Jane Doe"}}, "updateProfitCenter", `{}`},
		"description": {"edit", url.Values{"name": {"Center PC10"}, "description": {"South"}, "responsible": {"Joe"}}, "updateProfitCenter", `{"description":"South","responsible":"Joe"}`},
		"validity": {"redate", url.Values{"valid_from": {"2026-02-01"}, "valid_to": {"2027-01-01"}, "reason": {"r"}}, "redateProfitCenter",
			`{"valid_from":"2026-02-01","valid_to":"2027-01-01","reason":"r"}`},
		"open-ended": {"redate", url.Values{"reason": {"r"}}, "redateProfitCenter", `{"valid_to":null,"reason":"r"}`},
		"lock": {"lock", url.Values{"locked": {"true"}, "valid_from": {"2026-11-01"}, "reason": {"r"}}, "lockProfitCenter",
			`{"valid_from":"2026-11-01","locked":true,"reason":"r"}`},
		"unlock": {"lock", url.Values{"locked": {"false"}, "valid_from": {"2026-11-01"}, "valid_to": {"2026-12-01"}, "reason": {"r"}}, "lockProfitCenter",
			`{"valid_from":"2026-11-01","valid_to":"2026-12-01","locked":false,"reason":"r"}`},
		"no segment": {"move", url.Values{"segment_id": {""}, "reason": {"r"}}, "moveProfitCenter", `{"segment_id":null,"reason":"r"}`},
		"a segment":  {"move", url.Values{"segment_id": {ps.seg2.String()}, "reason": {"r"}}, "moveProfitCenter", `{"segment_id":"` + ps.seg2.String() + `","reason":"r"}`},
		"companies":  {"assign", url.Values{"legal_entity_ids": {ps.co2.String()}, "reason": {"r"}}, "assignProfitCenter", `{"legal_entity_ids":["` + ps.co2.String() + `"],"reason":"r"}`},
	} {
		r := profitCtrSend(b, token, ps.pc, tc.verb, tc.v)
		status(t, name, r, http.StatusSeeOther)
		if got, want := r.location(), path+"?done="+tc.verb; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
		if got := ps.body(tc.op); got != tc.want {
			t.Errorf("%s: sent %s, want %s", name, got, tc.want)
		}
	}
	holds(t, "edited", b.get(path+"?done=edit").page(t).mainText(), "The texts were saved.")
	writes := ps.writes.Load()
	for name, tc := range map[string]struct {
		verb string
		v    url.Values
		want string
	}{
		"no name":      {"edit", url.Values{"name": {""}, "responsible": {"J"}}, "Fill this in."},
		"no reason":    {"redate", url.Values{"valid_to": {"x"}}, "Enter a date as year-month-day"},
		"lock what":    {"lock", url.Values{"locked": {"maybe"}, "reason": {"r"}}, "Choose whether to lock"},
		"lock from":    {"lock", url.Values{"locked": {"true"}, "reason": {"r"}}, "Fill this in."},
		"move where":   {"move", url.Values{"segment_id": {"x"}, "reason": {"r"}}, "Choose a segment from the list."},
		"assign none":  {"assign", url.Values{"reason": {"r"}}, "Choose at least one company."},
		"assign shape": {"assign", url.Values{"legal_entity_ids": {"x"}}, "Choose at least one company."},
	} {
		key := uuid.NewString()
		tc.v.Set("idempotency_key", key)
		r := profitCtrSend(b, token, ps.pc, tc.verb, tc.v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), "Check these fields", tc.want)
		if got := field(r.page(t).form("/profit-centers/"+ps.pc.String()+"/"+tc.verb), "idempotency_key"); got != key {
			t.Errorf("%s: got key %q, want the one sent, %q (nothing was sent under it)", name, got, key)
		}
	}
	if got := ps.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	ps.answerWith("redateProfitCenter", answer(409, `{"type":"about:blank","title":"Stubbed","status":409,"code":"ledger.center_change_pending",`+
		`"errors":[{"field":"reason","code":"x","message":"x"}]}`))
	r := profitCtrSend(b, token, ps.pc, "redate", url.Values{"valid_to": {"2027-01-01"}, "reason": {"Ends"}})
	status(t, "pending", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "pending", p.mainText(), "The change was not made", "already waits for approval")
	if got := field(formTo(p, path+"/redate"), "valid_to"); got != "2027-01-01" {
		t.Errorf("pending: the end typed kept as %q, want 2027-01-01", got)
	}
	ps.answerWith("moveProfitCenter", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", profitCtrSend(b, token, ps.pc, "move", url.Values{"reason": {"r"}}), http.StatusServiceUnavailable)
	status(t, "no If-Match", profitCtrPost(b, token, path+"/move", url.Values{"reason": {"r"}}), http.StatusBadRequest)
	status(t, "not found", profitCtrSend(b, token, uuid.New(), "move", url.Values{"reason": {"r"}}), http.StatusNotFound)
	status(t, "not an id", b.do(http.MethodPost, "/profit-centers/x/move", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	ps.perms.Store([]string{permReadCenters})
	writes = ps.writes.Load()
	for name, r := range map[string]response{"the form": b.get(path + "/lock"), "a send": profitCtrSend(b, token, ps.pc, "lock", url.Values{"reason": {"r"}})} {
		status(t, "barred "+name, r, http.StatusForbidden)
		holds(t, "barred "+name, r.page(t).mainText(), "You may not change profit centers")
	}
	if ps.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
	ps.perms.Store(profitCtrPerms)
	ps.down.Store("GET /v1/me")
	status(t, "the person unread", b.get(path+"/edit"), http.StatusServiceUnavailable)
}

// TestProfitCtrSegmentsStubbed: the segments' list with a next page, a
// code sent in capitals and one not of the API's shape said on its field;
// a segment's page with its profit centers and the ways to its texts and
// to its centers in the list; the new segment's and the texts' forms sent
// as typed (the texts a merge patch of what differs), done, refused or not
// valid; a reader gets no way to change them and no form; a segment not
// found, not an id or refused; the API down.
func TestProfitCtrSegmentsStubbed(t *testing.T) {
	ps, b, token := newProfitCtrStub(t)
	path := "/segments/" + ps.seg.String()
	checkProfitCtrPages(t, b, map[string]profitCtrCheck{
		"the list": {"/segments?code=seg1", http.StatusOK, []string{"SEG1", "Segment one", "Retail", `href="/segments?code=seg1&amp;page=s2"`,
			`href="/segments/new"`, `href="` + path + `"`}},
		"next":   {"/segments?page=s2", http.StatusOK, []string{"SEG2"}},
		"a code": {"/segments?code=x!", http.StatusBadRequest, []string{"A code is one to ten"}},
		"the segment": {path + "?done=created&page=t", http.StatusOK, []string{"The segment was created.", "Retail", "PC10", `href="` + path + `/edit"`,
			`href="/profit-centers?segment_id=` + ps.seg.String() + `&amp;status=all"`, `href="` + path + `?page=n2"`}},
		"not found": {"/segments/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":     {"/segments/x", http.StatusNotFound, nil},
		"new":       {"/segments/new", http.StatusOK, []string{"Create the segment"}},
		"edit":      {path + "/edit", http.StatusOK, []string{`value="Segment one"`, "Retail"}},
		"edit none": {"/segments/" + uuid.New().String() + "/edit", http.StatusNotFound, nil},
		"edit x":    {"/segments/x/edit", http.StatusNotFound, nil},
	})
	if !ps.queried("code", "SEG1") || !ps.queried("segment_id", ps.seg.String()) {
		t.Error("segments: got no list by the code in capitals, or no centers of the segment")
	}
	created := profitCtrPost(b, token, "/segments/new", url.Values{"code": {"seg3"}, "name": {"Three"}})
	status(t, "created", created, http.StatusSeeOther)
	if got := ps.body("createSegment"); got != `{"code":"SEG3","name":"Three"}` {
		t.Errorf("created: sent %s", got)
	}
	update := func(v url.Values) response {
		v.Set("if_match", `"2"`)
		return profitCtrPost(b, token, path+"/edit", v)
	}
	status(t, "updated", update(url.Values{"name": {"Segment one"}, "description": {""}}), http.StatusSeeOther)
	if got := ps.body("updateSegment"); got != `{"description":null}` {
		t.Errorf("updated: sent %s, want the description cleared", got)
	}
	status(t, "renamed", update(url.Values{"name": {"Retail"}, "description": {"Retail"}}), http.StatusSeeOther)
	if got := ps.body("updateSegment"); got != `{"name":"Retail"}` {
		t.Errorf("renamed: sent %s, want the name alone", got)
	}
	writes := ps.writes.Load()
	key := uuid.NewString()
	notValid := profitCtrPost(b, token, "/segments/new", url.Values{"code": {""}, "name": {""}, "idempotency_key": {key}}).page(t)
	holds(t, "new not valid", notValid.mainText(), "Fill this in.")
	if got := field(notValid.form("/segments/new"), "idempotency_key"); got != key {
		t.Errorf("new not valid: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	notValid = update(url.Values{"name": {""}, "idempotency_key": {key}}).page(t)
	holds(t, "edit not valid", notValid.mainText(), "Fill this in.")
	if got := field(notValid.form(path+"/edit"), "idempotency_key"); got != key {
		t.Errorf("edit not valid: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	if got := ps.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	ps.answerWith("createSegment", answer(409, problemJSON(409, "ledger.segment_exists")))
	exists := profitCtrPost(b, token, "/segments/new", url.Values{"code": {"SEG1"}, "name": {"x"}}).page(t)
	holds(t, "exists", exists.mainText(), "The segment was not created", "Another segment already has this code.")
	holds(t, "exists at its field", exists.raw, `id="segment-code-error"`, `aria-invalid="true"`)
	ps.answerWith("updateSegment", answer(412, problemJSON(412, "request.version_mismatch")))
	holds(t, "outdated", update(url.Values{"name": {"x"}}).page(t).mainText(), "The segment was not changed", "changed by someone else")
	ps.answerWith("createSegment", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "create down", profitCtrPost(b, token, "/segments/new", url.Values{"code": {"SEG9"}, "name": {"x"}}), http.StatusServiceUnavailable)
	ps.answerWith("updateSegment", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "update down", update(url.Values{"name": {"x"}}), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, "/segments/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	status(t, "no If-Match", profitCtrPost(b, token, path+"/edit", url.Values{}), http.StatusBadRequest)
	status(t, "update not an id", b.do(http.MethodPost, "/segments/x/edit", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	status(t, "update not found", profitCtrPost(b, token, "/segments/"+uuid.NewString()+"/edit", url.Values{"if_match": {`"2"`}}), http.StatusNotFound)
	ps.st.routes["GET /v1/profit-centers"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "centers refused", b.get(path).page(t).mainText(), "The profit centers cannot be shown")
	ps.st.routes["GET /v1/profit-centers"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "centers down", b.get(path), http.StatusServiceUnavailable)
	ps.st.routes["GET /v1/segments"] = answer(403, problemJSON(403, "identity.permission_missing"))
	holds(t, "list refused", b.get("/segments").page(t).mainText(), "The segments cannot be shown")
	ps.st.routes["GET /v1/segments"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "list down", b.get("/segments"), http.StatusServiceUnavailable)
	ps.st.routes["GET /v1/segments/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The segment cannot be shown", "Back to the segments")
	ps.perms.Store([]string{permReadCenters})
	if p := b.get("/segments").page(t); strings.Contains(p.raw, `href="/segments/new"`) {
		t.Error("a reader: got the way to a new segment")
	}
	writes = ps.writes.Load()
	for name, r := range map[string]response{"new": b.get("/segments/new"), "edit": b.get(path + "/edit"),
		"create": profitCtrPost(b, token, "/segments/new", url.Values{}), "update": update(url.Values{})} {
		status(t, "barred "+name, r, http.StatusForbidden)
		holds(t, "barred "+name, r.page(t).mainText(), "You may not change segments")
	}
	if ps.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}
