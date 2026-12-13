package web

import (
	"fmt"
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

// centerStub is a stub API holding cost center 1000 of company 2000,
// active with a lock waiting for approval (its profit center PC1, and in a
// later period a profit center the company's list does not hold), 2000
// pending its creation, 3000 rejected, 4000 in a status the workspace
// does not know and 5000 active with no change waiting; profit center PC1, the standard hierarchy with two nodes,
// and the company's date today. perms are the person's permissions, down
// names the one call that answers 503 ("" for none), answers the writes
// by operation, and bodies keeps what each write was sent.
type centerStub struct {
	st                         *stubbed
	perms, down                atomic.Value
	mu                         sync.Mutex
	answers                    map[string]http.HandlerFunc
	bodies                     map[string]string
	writes                     atomic.Int32
	active, pending, rejected  uuid.UUID
	odd, company, profit, node uuid.UUID
	change, request, free      uuid.UUID
}

// centerPerms are every permission the cost center screens hide by.
var centerPerms = []string{permReadCenters, permChangeCenters, permReadCompanies, permReadApprovals, permReadAudit}

// stubbedCenter is a cost center of the company in the status.
func stubbedCenter(id, company uuid.UUID, code, status string) gen.CostCenter {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return gen.CostCenter{ID: id, Version: 3, CreatedAt: at, CreatedBy: id, UpdatedAt: at, LegalEntityID: company, Code: code, Name: "CC " + code,
		Responsible: "Jane Doe", Status: status, Periods: []gen.CostCenterPeriod{}}
}

// newCenterStub is the stub behind a signed-in browser, and its CSRF
// token; every write answers 200 or 201 until a test says otherwise.
func newCenterStub(t *testing.T) (*centerStub, *browser, string) {
	t.Helper()
	cs := &centerStub{active: uuid.New(), pending: uuid.New(), rejected: uuid.New(), odd: uuid.New(), company: uuid.New(), profit: uuid.New(),
		node: uuid.New(), change: uuid.New(), request: uuid.New(), free: uuid.New(), bodies: map[string]string{}}
	cs.perms.Store(centerPerms)
	cs.down.Store("")
	centers := cs.centers()
	change := gen.CenterChange{ID: uuid.New(), Version: 1, CreatedAt: time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC), CreatedBy: cs.active,
		UpdatedAt: time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC), CostCenterID: gen.NewOptUUID(cs.active), Kind: "lock", Payload: gen.CenterChangePayload{},
		Reason: "Wound down", Status: "pending", WorkflowRequestID: gen.NewOptUUID(cs.request), RequestedBy: cs.active}
	waiting := change
	waiting.ID = cs.change
	applied := change
	applied.Kind, applied.Status, applied.Reason, applied.AppliedAt = "node_move", "applied", "Created", gen.NewOptDateTime(change.CreatedAt)
	requested := answerOf(t, &waiting)
	cs.answers = map[string]http.HandlerFunc{
		"createCostCenter": answer(201, mustJSON(t, centers[cs.pending.String()])),
		"updateCostCenter": answerOf(t, centers[cs.active.String()]),
		"redate":           requested, "lock": requested, "move": requested,
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me":             func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(cs.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(cs.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/" + cs.company.String() + "/today": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"UTC"}`,
			cs.company)),
		"GET /v1/cost-centers": answerOf(t, &gen.CostCenterPage{Items: []gen.CostCenter{*centers[cs.active.String()], *centers[cs.pending.String()],
			*centers[cs.odd.String()]}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/cost-centers/": func(w http.ResponseWriter, r *http.Request) {
			id, paths := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/cost-centers/"), "/hierarchy-paths")
			c, ok := centers[id]
			switch {
			case !ok:
				answer(404, problemJSON(404, "request.not_found"))(w, r)
			case paths:
				answerOf(t, &gen.CenterPathPage{Items: []gen.CenterPath{{HierarchyID: uuid.New(), HierarchyCode: "STANDARD", IsStandard: true,
					Nodes: []gen.CenterPathNode{{ID: uuid.New(), Code: "STANDARD", Name: "S"}, {ID: cs.node, Code: "ADMIN", Name: "A"}}}},
					NextPageToken: gen.NewOptString("p2")})(w, r)
			default:
				answerOf(t, c)(w, r)
			}
		},
		"POST /v1/cost-centers":   cs.write("createCostCenter"),
		"PATCH /v1/cost-centers/": cs.write("updateCostCenter"),
		"POST /v1/cost-centers/": func(w http.ResponseWriter, r *http.Request) {
			_, verb, _ := strings.Cut(r.URL.Path, ":")
			cs.write(verb)(w, r)
		},
		"GET /v1/center-changes": answerOf(t, &gen.CenterChangePage{Items: []gen.CenterChange{applied, waiting}, NextPageToken: gen.NewOptString("c2")}),
		"GET /v1/profit-centers": answerOf(t, &gen.ProfitCenterPage{Items: []gen.ProfitCenter{{ID: cs.profit, Version: 1, CreatedAt: change.CreatedAt,
			CreatedBy: cs.profit, UpdatedAt: change.CreatedAt, Code: "PC1", Name: "PC 1", Responsible: "J", Status: "active",
			LegalEntityIds: []uuid.UUID{cs.company}, Periods: []gen.ProfitCenterPeriod{}}}}),
		"GET /v1/hierarchies": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-21T09:00:00Z","created_by":%q,
			"updated_at":"2026-10-21T09:00:00Z","kind":"cost_center","code":"STANDARD","name":"Standard","is_standard":true,"root_node_id":%q}]}`,
			cs.node, cs.node, cs.node)),
		"GET /v1/hierarchies/": answer(200, fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-21T09:00:00Z","created_by":%q,
			"updated_at":"2026-10-21T09:00:00Z","kind":"cost_center","code":"STANDARD","name":"Standard","is_standard":true,"root_node_id":%q,
			"nodes":[{"id":%q,"code":"STANDARD","name":"Standard","position":0,"level":1,"center_ids":[]},
			{"id":%q,"parent_id":%q,"code":"ADMIN","name":"Administration","position":1,"level":2,"center_ids":[]}]}`,
			cs.node, cs.node, cs.node, uuid.New(), cs.node, uuid.New())),
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	cs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		cs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if cs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, cs.st)
	return cs, b, token
}

// centers are the stub's cost centers by id.
func (cs *centerStub) centers() map[string]*gen.CostCenter {
	active := stubbedCenter(cs.active, cs.company, "1000", "active")
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	active.ValidFrom, active.Description, active.PendingChangeID = gen.NewOptDate(day), gen.NewOptString("Head office"), gen.NewOptUUID(cs.change)
	active.Periods = []gen.CostCenterPeriod{{ValidFrom: day, ValidTo: gen.NewOptDate(day.AddDate(0, 6, 0)), Category: "ADMIN",
		ProfitCenterID: gen.NewOptUUID(cs.profit), LockActualCost: true}, {ValidFrom: day.AddDate(0, 6, 0), Category: "SALES",
		ProfitCenterID: gen.NewOptUUID(cs.node)}}
	pending, rejected, odd := stubbedCenter(cs.pending, cs.company, "2000", "pending"), stubbedCenter(cs.rejected, cs.company, "3000", "rejected"),
		stubbedCenter(cs.odd, cs.company, "4000", "archived")
	free := stubbedCenter(cs.free, cs.company, "5000", "active")
	odd.ValidFrom, free.ValidFrom = gen.NewOptDate(day), gen.NewOptDate(day)
	return map[string]*gen.CostCenter{cs.active.String(): &active, cs.pending.String(): &pending, cs.rejected.String(): &rejected,
		cs.odd.String(): &odd, cs.free.String(): &free}
}

// write answers a write of op as the test set it, keeping its body.
func (cs *centerStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cs.writes.Add(1)
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		cs.mu.Lock()
		cs.bodies[op] = string(body)
		h := cs.answers[op]
		cs.mu.Unlock()
		h(w, r)
	}
}

// answerWith sets the answer of a write.
func (cs *centerStub) answerWith(op string, h http.HandlerFunc) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.answers[op] = h
}

// body is what the write was last sent.
func (cs *centerStub) body(op string) string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.bodies[op]
}

// queried is whether a call the stub answered had the query's key and
// value ("" for a call without the key).
func (cs *centerStub) queried(path, key, value string) bool {
	cs.st.mu.Lock()
	defer cs.st.mu.Unlock()
	for _, q := range cs.st.queries {
		if q.Get(key) == value && (path == "" || q.Has("page_size")) {
			return true
		}
	}
	return false
}

// centerCheck is one page of the stub: its address, the status and what
// it holds.
type centerCheck struct {
	path  string
	code  int
	wants []string
}

// checkCenterPages gets each page and checks it. The cases share the
// stub, which the tests change after them, so they run one after the
// other, each named in its messages.
func checkCenterPages(t *testing.T, b *browser, cases map[string]centerCheck) {
	t.Helper()
	for name, tc := range cases {
		r := b.get(tc.path)
		status(t, name, r, tc.code)
		p := r.page(t)
		for _, want := range tc.wants {
			if !strings.Contains(p.mainText(), want) && !strings.Contains(p.raw, want) {
				t.Errorf("%s: got no %q in %s", name, want, p.mainText())
			}
		}
	}
}

// TestCentersStubbed: the list opens on the active cost centers, by code,
// with a next page asked for by the API's token, the companies, the tabs
// and the way to a new one; every status is asked for without one; a
// code is asked for in capitals; a code or a company not of the
// contract's form is refused before the API is asked; a reader is offered
// no new one; companies that cannot be listed are not offered; the API's
// refusal is explained and the API down fails the page.
func TestCentersStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newCenterStub(t)
	checkCenterPages(t, b, map[string]centerCheck{
		"the list": {"/cost-centers?page=n1", http.StatusOK, []string{"1000", "CC 1000", "Acme GmbH", "Jane Doe", "Change waiting", "2026-01-01",
			"Open-ended", "Pending", "archived", `href="/cost-centers?page=n2"`, `href="/cost-centers/` + cs.active.String() + `"`, `href="/cost-centers/new"`,
			`href="/cost-centers?status=all"`, `href="/cost-centers?status=rejected"`}},
		"a code":        {"/cost-centers?code=ab-1&legal_entity_id=" + cs.company.String(), http.StatusOK, []string{`value="ab-1"`}},
		"all":           {"/cost-centers?status=all", http.StatusOK, nil},
		"a long code":   {"/cost-centers?code=12345678901", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
		"a company":     {"/cost-centers?legal_entity_id=x", http.StatusBadRequest, nil},
		"a long status": {"/cost-centers?status=" + strings.Repeat("x", 21), http.StatusBadRequest, nil},
	})
	if !cs.queried("", "status", "active") || !cs.queried("", "code", "AB-1") || !cs.queried("", "page_token", "n1") {
		t.Error("the list: got no call for the active ones, the code in capitals and the next page")
	}
	cs.down.Store("GET /v1/legal-entities")
	if p := b.get("/cost-centers").page(t); strings.Contains(p.raw, `name="legal_entity_id"`) {
		t.Error("companies unread: got a company filter, want none")
	}
	cs.down.Store("")
	cs.perms.Store([]string{permReadCenters})
	if p := b.get("/cost-centers").page(t); strings.Contains(p.raw, `href="/cost-centers/new`) {
		t.Error("a reader: got the way to a new cost center, want none")
	}
	cs.st.routes["GET /v1/cost-centers"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/cost-centers")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The cost centers could not be listed", "identity.permission_missing")
	cs.st.routes["GET /v1/cost-centers"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/cost-centers"), http.StatusServiceUnavailable)
}

// TestCentersWeigh: a full page of 25 cost centers, each with a change
// waiting, stays well under the page budget.
func TestCentersWeigh(t *testing.T) {
	t.Parallel()
	cs, b, _ := newCenterStub(t)
	items := make([]gen.CostCenter, 0, centerPageSize)
	for i := range centerPageSize {
		c := stubbedCenter(uuid.New(), cs.company, fmt.Sprintf("C%04d", i), "active")
		c.Name, c.ValidFrom, c.PendingChangeID = strings.Repeat("Administration ", 4), gen.NewOptDate(time.Now().UTC()), gen.NewOptUUID(uuid.New())
		items = append(items, c)
	}
	cs.st.routes["GET /v1/cost-centers"] = answerOf(t, &gen.CostCenterPage{Items: items, NextPageToken: gen.NewOptString("n")})
	if got := len(b.get("/cost-centers").page(t).raw); got > 100_000 {
		t.Errorf("the list of 25: got %d bytes, want under 100 KB", got)
	}
}

// TestCenterStubbed: a cost center's page with its company, texts,
// periods (a profit center by its code, one the company's list does not
// hold by its id), hierarchy paths and changes (the waiting one first, on
// top with its approval request), the next pages of both and its forms;
// a reader, a rejected center and a pending one are told why there are no
// requests; a center whose change waits offers its texts alone; either
// list refused is explained in its place, and either down fails the
// page; one not found or not an id is not found, one refused is
// explained on a page of its own.
func TestCenterStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newCenterStub(t)
	path, changes := "/cost-centers/"+cs.active.String(), cs.st.routes["GET /v1/center-changes"]
	checkCenterPages(t, b, map[string]centerCheck{
		"the center": {path + "?done=lock", http.StatusOK, []string{"Your request was sent for approval.", "A change waits for approval", "Acme GmbH",
			"Head office", "ADMIN", "PC1", cs.node.String(), "Locked", "STANDARD / ADMIN", "Locks", "node_move", "Wound down",
			`href="/center-changes/` + cs.change.String() + `"`, `href="/approvals/` + cs.request.String() + `"`, `href="` + path + `?paths_page=p2"`,
			`href="` + path + `?changes_page=c2"`, `href="` + path + `/edit"`, `/reports/audit?`, "A change of this cost center waits for approval"}},
		"pending":   {"/cost-centers/" + cs.pending.String() + "?done=created", http.StatusOK, []string{"It becomes active when a controller", "once the cost center is active"}},
		"rejected":  {"/cost-centers/" + cs.rejected.String(), http.StatusOK, []string{"This cost center was rejected"}},
		"odd":       {"/cost-centers/" + cs.odd.String(), http.StatusOK, []string{"archived", `href="/cost-centers/` + cs.odd.String() + `/edit"`}},
		"not found": {"/cost-centers/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":     {"/cost-centers/x", http.StatusNotFound, nil},
	})
	cs.st.routes["GET /v1/center-changes"] = answer(200, `{"items":[]}`)
	free := "/cost-centers/" + cs.free.String()
	holds(t, "a center free to change", b.get(free).page(t).raw, `href="`+free+`/lock"`, `href="`+free+`/redate"`, `href="`+free+`/move"`, "No change")
	cs.st.routes["GET /v1/center-changes"] = changes
	p := b.get(path).page(t)
	if strings.Index(p.raw, "Wound down") > strings.Index(p.raw, ">Created<") {
		t.Error("the changes: got the waiting change after the applied one, want it first")
	}
	if strings.Contains(p.raw, path+"/lock") {
		t.Error("a change waiting: got the way to a request, want the texts' alone")
	}
	b.get(path + "?paths_page=p2&changes_page=c2")
	if !cs.queried("", "page_token", "p2") || !cs.queried("", "page_token", "c2") {
		t.Error("next pages: got no list asked for by its token, want both")
	}
	cs.perms.Store([]string{permReadCenters})
	p = b.get(path).page(t)
	holds(t, "a reader", p.mainText(), "ledger.cost_center.change")
	if strings.Contains(p.raw, path+"/edit") || strings.Contains(p.raw, `href="/approvals/`) || strings.Contains(p.raw, `/reports/audit`) {
		t.Error("a reader: got a way they may not use")
	}
	cs.perms.Store(centerPerms)
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for _, list := range []string{"GET /v1/center-changes"} {
		was := cs.st.routes[list]
		cs.st.routes[list] = refused
		r := b.get(path)
		status(t, list+" refused", r, http.StatusOK)
		holds(t, list+" refused", r.page(t).mainText(), "The changes could not be shown", "identity.permission_missing")
		cs.st.routes[list] = was
		cs.down.Store(list)
		status(t, list+" down", b.get(path), http.StatusServiceUnavailable)
		cs.down.Store("")
	}
	cs.down.Store("GET /v1/profit-centers")
	holds(t, "profit centers unread", b.get(path).page(t).mainText(), cs.profit.String())
	cs.down.Store("GET /v1/me")
	for _, page := range []string{path, "/cost-centers", "/cost-centers/new", path + "/lock"} {
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
	cs.down.Store("GET /v1/cost-centers/")
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
	cs.down.Store("")
	cs.st.routes["GET /v1/cost-centers/"] = refused
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The cost center could not be shown", "Back to the cost centers")
}

// TestCenterPathsRefusedStubbed: the hierarchy paths refused are
// explained in their place, and down fail the page.
func TestCenterPathsRefusedStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newCenterStub(t)
	path := "/cost-centers/" + cs.active.String()
	paths := func(h http.HandlerFunc) {
		cs.st.routes["GET /v1/cost-centers/"] = func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/hierarchy-paths") {
				h(w, r)
				return
			}
			answerOf(t, cs.centers()[cs.active.String()])(w, r)
		}
	}
	paths(answer(403, problemJSON(403, "identity.permission_missing")))
	r := b.get(path)
	status(t, "refused", r, http.StatusOK)
	holds(t, "refused", r.page(t).mainText(), "The hierarchies could not be shown")
	paths(answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
}

// centerPost posts the new cost center's form with the values.
func centerPost(b *browser, token string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, "/cost-centers/new", v)
}

// TestCenterFormStubbed: the form of the only company names it, starts
// on its date today and offers its profit centers and the standard
// hierarchy's nodes below their parents; among two companies it asks for
// one first; no company to choose is said so; hierarchies that cannot be
// read or that are none offer no node; a person who may not request cost
// centers gets no form, nothing read and nothing sent.
func TestCenterFormStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newCenterStub(t)
	checkCenterPages(t, b, map[string]centerCheck{
		"the form": {"/cost-centers/new", http.StatusOK, []string{"Acme GmbH", `value="2026-11-03"`, "PC1 PC 1", "STANDARD Standard", "ADMIN Administration",
			`name="legal_entity_id" type="hidden" value="` + cs.company.String() + `"`, "Request the cost center"}},
	})
	for _, down := range []string{"GET /v1/hierarchies/", "GET /v1/hierarchies"} {
		cs.down.Store(down)
		if p := b.get("/cost-centers/new").page(t); strings.Contains(p.raw, "ADMIN Administration") {
			t.Errorf("%s down: got the nodes, want none", down)
		}
	}
	cs.down.Store("GET /v1/profit-centers")
	if p := b.get("/cost-centers/new").page(t); strings.Contains(p.raw, "PC1 PC 1") {
		t.Error("profit centers unread: got them, want none")
	}
	cs.down.Store("")
	cs.st.routes["GET /v1/hierarchies"] = answer(200, `{"items":[]}`)
	holds(t, "no hierarchy", b.get("/cost-centers/new").page(t).mainText(), "Not placed")
	cs.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(cs.company, "2000", "Acme GmbH", "DE", "EUR")+`,`+
		companyJSON(uuid.New(), "3000", "Beta Ltd", "AE", "AED")+`]}`)
	checkCenterPages(t, b, map[string]centerCheck{
		"a choice":  {"/cost-centers/new", http.StatusOK, []string{"Choose the company first", "Beta Ltd", `method="get"`}},
		"a company": {"/cost-centers/new?legal_entity_id=" + cs.company.String(), http.StatusOK, []string{`value="2026-11-03"`}},
	})
	cs.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[]}`)
	holds(t, "no company", b.get("/cost-centers/new").page(t).mainText(), "No company to choose")
	cs.perms.Store([]string{permReadCenters})
	r := b.get("/cost-centers/new")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not request cost centers")
	status(t, "barred send", centerPost(b, token, url.Values{"legal_entity_id": {cs.company.String()}}), http.StatusForbidden)
	if cs.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
}

// TestCenterCreateStubbed: a cost center is requested with its code and
// category in capitals, its profit center, validity and node, and its
// page says it waits for approval; shapes that are wrong stay on the form
// with nothing sent; the API's refusal is said above the form and beside
// the field it names, the form taking a new key; a company that is not the
// person's is chosen again; a form without its key is refused; the API
// down fails the page.
func TestCenterCreateStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newCenterStub(t)
	good := func() url.Values {
		return url.Values{"legal_entity_id": {cs.company.String()}, "code": {"cc-9"}, "name": {"Admin"}, "responsible": {"Jane"}, "category": {"admin"},
			"profit_center_id": {cs.profit.String()}, "valid_from": {"2026-11-03"}, "valid_to": {"2027-01-01"}, "standard_node_id": {cs.node.String()},
			"reason": {"New office"}, "description": {""}}
	}
	bare := good()
	bare.Del("profit_center_id")
	bare.Del("standard_node_id")
	status(t, "no profit center nor node", centerPost(b, token, bare), http.StatusSeeOther)
	if got := cs.body("createCostCenter"); strings.Contains(got, "profit_center_id") || strings.Contains(got, "standard_node_id") {
		t.Errorf("no profit center nor node: sent %s, want neither", got)
	}
	done := centerPost(b, token, good())
	status(t, "requested", done, http.StatusSeeOther)
	if got, want := done.location(), "/cost-centers/"+cs.pending.String()+"?done=created"; got != want {
		t.Errorf("requested: got %q, want %q", got, want)
	}
	want := fmt.Sprintf(`{"legal_entity_id":%q,"code":"CC-9","name":"Admin","responsible":"Jane","category":"ADMIN","profit_center_id":%q,`+
		`"valid_from":"2026-11-03","valid_to":"2027-01-01","standard_node_id":%q,"reason":"New office"}`, cs.company, cs.profit, cs.node)
	if got := cs.body("createCostCenter"); got != want {
		t.Errorf("requested: sent %s, want %s", got, want)
	}
	writes := cs.writes.Load()
	for name, set := range map[string]url.Values{
		"empty":  {"code": {""}, "name": {""}, "reason": {""}, "valid_from": {""}},
		"shapes": {"code": {"c c"}, "category": {"a-b"}, "valid_to": {"soon"}, "profit_center_id": {"x"}},
	} {
		v := good()
		for k, vals := range set {
			v[k] = vals
		}
		r := centerPost(b, token, v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), "Check these fields")
	}
	if got := cs.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	cs.answerWith("createCostCenter", answer(409, `{"type":"about:blank","title":"Stubbed","status":409,"code":"ledger.cost_center_exists",`+
		`"errors":[{"field":"code","code":"taken","message":"taken"}]}`))
	v := good()
	v.Set("idempotency_key", uuid.NewString())
	r := centerPost(b, token, v)
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The cost center was not requested", "already has a cost center with this code", "Check these fields")
	if got := field(formTo(p, "/cost-centers/new"), "idempotency_key"); got == v.Get("idempotency_key") || got == "" {
		t.Errorf("refused: the key %q, want a new one (the API keeps the refusal under the one sent)", got)
	}
	v = good()
	v.Set("legal_entity_id", uuid.NewString())
	holds(t, "another company", centerPost(b, token, v).page(t).mainText(), "Acme GmbH")
	status(t, "no key", b.do(http.MethodPost, "/cost-centers/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	cs.answerWith("createCostCenter", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", centerPost(b, token, good()), http.StatusServiceUnavailable)
	cs.down.Store("GET /v1/me")
	status(t, "the person unread", centerPost(b, token, good()), http.StatusServiceUnavailable)
}

// centerSend posts the form verb of the cost center with the values, its
// key and its If-Match.
func centerSend(b *browser, token string, id uuid.UUID, verb string, v url.Values) response {
	v.Set("csrf_token", token)
	v.Set("if_match", `"3"`)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, "/cost-centers/"+id.String()+"/"+verb, v)
}

// TestCenterRequestFormsStubbed: the texts' form holds the center's
// texts; a lock's and a move's start on the company's date today, a
// move's offering its profit centers; a person who may not change cost
// centers gets no form; one of a center not found or not an id is not
// found.
func TestCenterRequestFormsStubbed(t *testing.T) {
	t.Parallel()
	cs, b, _ := newCenterStub(t)
	path := "/cost-centers/" + cs.active.String()
	checkCenterPages(t, b, map[string]centerCheck{
		"edit":   {path + "/edit", http.StatusOK, []string{`value="CC 1000"`, "Head office", `value="Jane Doe"`, "Save the texts", `name="if_match"`}},
		"redate": {path + "/redate", http.StatusOK, []string{"Request the validity", `name="open_ended"`}},
		"lock":   {path + "/lock", http.StatusOK, []string{`value="2026-11-03"`, "erp-btn--danger", "Unlock"}},
		"move":   {path + "/move", http.StatusOK, []string{`value="2026-11-03"`, "PC1 PC 1", `value="none"`}},
		"gone":   {"/cost-centers/" + uuid.New().String() + "/move", http.StatusNotFound, nil},
		"no id":  {"/cost-centers/x/move", http.StatusNotFound, nil},
	})
	cs.perms.Store([]string{permReadCenters})
	r := b.get(path + "/lock")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not change cost centers")
}

// TestCenterRequestsStubbed: each form sends what it asks for (an empty
// description as null, no end as null, a lock set and one cleared, a
// move to no profit center) with the center's If-Match and lands on the
// center's page saying so; a request asking for nothing stays on the
// form with nothing sent; the API's refusal is explained with a new key
// (a form not valid keeps its own); a form without its If-Match is refused; one of a center not
// found is not found; the API down fails the page; a person who may not
// change cost centers sends nothing.
func TestCenterRequestsStubbed(t *testing.T) {
	t.Parallel()
	cs, b, token := newCenterStub(t)
	for name, tc := range map[string]struct {
		verb, op string
		v        url.Values
		wants    []string
	}{
		"texts":         {"edit", "updateCostCenter", url.Values{"name": {"Admin"}, "responsible": {"Joe"}, "description": {""}}, []string{`"description":null`}},
		"redate":        {"redate", "redate", url.Values{"valid_from": {"2026-02-01"}, "open_ended": {"true"}, "reason": {"r"}}, []string{`"valid_to":null`, `"valid_from":"2026-02-01"`}},
		"redate an end": {"redate", "redate", url.Values{"valid_to": {"2027-01-01"}, "reason": {"r"}}, []string{`"valid_to":"2027-01-01"`}},
		"lock": {"lock", "lock", url.Values{"valid_from": {"2026-12-01"}, "lock_actual_cost": {"lock"}, "lock_plan": {"unlock"}, "reason": {"r"}},
			[]string{`"lock_actual_cost":true`, `"lock_plan":false`}},
		"move": {"move", "move", url.Values{"valid_from": {"2026-12-01"}, "profit_center_id": {"none"}, "category": {"sales"}, "reason": {"r"}},
			[]string{`"profit_center_id":null`, `"category":"SALES"`}},
		"move to one": {"move", "move", url.Values{"valid_from": {"2026-12-01"}, "profit_center_id": {cs.profit.String()}, "reason": {"r"}},
			[]string{`"profit_center_id":"` + cs.profit.String() + `"`}},
	} {
		// One after the other: two cases send the same operation, whose
		// body the stub keeps once.
		r := centerSend(b, token, cs.active, tc.verb, tc.v)
		status(t, name, r, http.StatusSeeOther)
		if got, want := r.location(), "/cost-centers/"+cs.active.String()+"?done="+tc.verb; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
		holds(t, name, cs.body(tc.op), tc.wants...)
	}
	writes := cs.writes.Load()
	for name, tc := range map[string]struct {
		verb string
		v    url.Values
		want string
	}{
		"no validity": {"redate", url.Values{"reason": {"r"}}, "Give a new start, a new end, or no end."},
		"both ends":   {"redate", url.Values{"valid_to": {"2027-01-01"}, "open_ended": {"true"}, "reason": {"r"}}, "not both"},
		"no lock":     {"lock", url.Values{"valid_from": {"2026-12-01"}, "reason": {"r"}}, "at least one"},
		"no move":     {"move", url.Values{"valid_from": {"2026-12-01"}, "reason": {"r"}}, "Choose another profit center"},
		"a bad lock":  {"lock", url.Values{"valid_from": {"2026-12-01"}, "lock_plan": {"maybe"}, "reason": {"r"}}, "does not have the form"},
		"no name":     {"edit", url.Values{"responsible": {"J"}}, "Enter this value."},
	} {
		r := centerSend(b, token, cs.active, tc.verb, tc.v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.want)
	}
	if got := cs.writes.Load(); got != writes {
		t.Errorf("requests not valid: got %d writes, want none", got-writes)
	}
	cs.answerWith("lock", answer(409, `{"type":"about:blank","title":"Stubbed","status":409,"code":"ledger.center_change_pending",`+
		`"errors":[{"field":"valid_from","code":"x","message":"x"}]}`))
	key := uuid.NewString()
	r := centerSend(b, token, cs.active, "lock", url.Values{"idempotency_key": {key}, "valid_from": {"2026-12-01"}, "lock_actual_cost": {"lock"},
		"reason": {"r"}})
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "Nothing was changed", "already waits for approval")
	f := formTo(p, "/cost-centers/"+cs.active.String()+"/lock")
	if got := field(f, "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one (the API keeps the refusal under the one sent)", got)
	}
	r = centerSend(b, token, cs.active, "lock", url.Values{"idempotency_key": {key}, "reason": {"r"}})
	status(t, "not valid", r, http.StatusUnprocessableEntity)
	if got := field(formTo(r.page(t), "/cost-centers/"+cs.active.String()+"/lock"), "idempotency_key"); got != key {
		t.Errorf("not valid: the key %q, want the one sent kept (nothing was sent)", got)
	}
	cs.answerWith("move", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", centerSend(b, token, cs.active, "move", url.Values{"valid_from": {"2026-12-01"}, "category": {"X"}, "reason": {"r"}}),
		http.StatusServiceUnavailable)
	status(t, "no If-Match", b.do(http.MethodPost, "/cost-centers/"+cs.active.String()+"/lock", url.Values{"csrf_token": {token},
		"idempotency_key": {uuid.NewString()}}), http.StatusBadRequest)
	status(t, "not found", centerSend(b, token, uuid.New(), "lock", url.Values{}), http.StatusNotFound)
	status(t, "not an id", b.do(http.MethodPost, "/cost-centers/x/lock", url.Values{"csrf_token": {token}}), http.StatusNotFound)
	cs.perms.Store([]string{permReadCenters})
	writes = cs.writes.Load()
	status(t, "barred", centerSend(b, token, cs.active, "lock", url.Values{"valid_from": {"2026-12-01"}, "lock_actual_cost": {"lock"}, "reason": {"r"}}),
		http.StatusForbidden)
	if cs.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}
