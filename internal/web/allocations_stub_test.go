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

// allocStub is a stub API holding company 2000 (EUR) with cost centers
// 1000 and 2000 and account 699000, cycle SHARED (a distribution of 1000
// to 2000 with a second segment by a key figure) and one of a kind the
// workspace does not know, a run of SHARED in force and one reversed, and
// key figure EMPL with its values. perms are the person's permissions,
// down names the one call that answers 503 ("" for none), answers the
// writes by operation, and sent keeps what each write was sent: its body,
// its Idempotency-Key and its If-Match.
type allocStub struct {
	st                       *stubbed
	perms, down              atomic.Value
	mu                       sync.Mutex
	answers                  map[string]http.HandlerFunc
	sent                     map[string][]allocSent
	company, admin, sales    uuid.UUID
	account, cycle, oddCycle uuid.UUID
	run, reversed, key, who  uuid.UUID
}

// allocSent is one write as the stub received it.
type allocSent struct{ body, key, ifMatch string }

// allocPerms are every permission the allocation screens hide by.
var allocPerms = []string{permAllocRead, permAllocWrite, permAllocRun, permAllocKeyRead, permAllocKeyWrite, permReadCenters, permReadAccounts,
	permReadEntries, permReadCompanies, permReadAudit}

// allocAt is when the stub's objects were made.
var allocAt = time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

// stubbedCycle is the stub's cycle SHARED: 1000 to 2000 by percentage,
// then 2000 to 1000 by key figure EMPL.
func (as *allocStub) stubbedCycle() gen.AllocationCycle {
	return gen.AllocationCycle{ID: as.cycle, Version: 3, CreatedAt: allocAt, CreatedBy: as.who, UpdatedAt: allocAt, LegalEntityID: as.company,
		Code: "SHARED", Name: "Shared services", Kind: "distribution", ShareBasis: "fixed_percentages", SenderCostCenterID: as.admin,
		SenderCostCenterCode: "1000", Receivers: []gen.AllocationReceiver{{CostCenterID: as.sales, CostCenterCode: "2000",
			Percentage: gen.NewOptString("100.00")}},
		Segments: []gen.AllocationSegment{{Segment: 2, ShareBasis: "statistical_key_figure", StatisticalKeyFigureID: gen.NewOptUUID(as.key),
			StatisticalKeyFigureCode: gen.NewOptString("EMPL"), Senders: []gen.AllocationSender{{CostCenterID: as.sales, CostCenterCode: "2000"}},
			Receivers:     []gen.AllocationReceiver{{CostCenterID: as.admin, CostCenterCode: "1000", Amount: gen.NewOptMoney(eur("10.00"))}},
			BasisAccounts: []gen.AllocationBasisAccount{{AccountID: as.account, AccountNumber: "699000"}}}}}
}

// stubbedRun is a run of SHARED for 2026/11, reversed when asked.
func (as *allocStub) stubbedRun(id uuid.UUID, reversed bool) gen.AllocationRun {
	run := gen.AllocationRun{ID: id, AllocationCycleID: as.cycle, AllocationCycleCode: "SHARED", AllocationCycleName: "Shared services",
		Kind: "distribution", LegalEntityID: as.company, FiscalYear: 2026, FiscalPeriod: 11, PostingDate: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC),
		SenderCostCenterID: as.admin, SenderCostCenterCode: "1000", Amount: eur("1234.56"), AccountCount: 2, JournalEntryID: as.who,
		JournalEntryNumber: "100000043", CreatedAt: allocAt, CreatedBy: as.who}
	if reversed {
		run.ReversalJournalEntryID, run.ReversalJournalEntryNumber = gen.NewOptUUID(as.who), gen.NewOptString("100000050")
		run.ReversedAt, run.ReversedBy = gen.NewOptDateTime(allocAt), gen.NewOptUUID(as.who)
	}
	return run
}

// stubbedKey is key figure EMPL.
func (as *allocStub) stubbedKey() gen.StatisticalKeyFigure {
	return gen.StatisticalKeyFigure{ID: as.key, Version: 1, CreatedAt: allocAt, CreatedBy: as.who, UpdatedAt: allocAt, LegalEntityID: as.company,
		Code: "EMPL", Name: "Employees", Unit: "EA"}
}

// newAllocStub is the stub behind a signed-in browser, and its CSRF token;
// every write succeeds until a test says otherwise.
func newAllocStub(t *testing.T) (*allocStub, *browser, string) {
	t.Helper()
	as := &allocStub{company: uuid.New(), admin: uuid.New(), sales: uuid.New(), account: uuid.New(), cycle: uuid.New(), oddCycle: uuid.New(),
		run: uuid.New(), reversed: uuid.New(), key: uuid.New(), who: uuid.New(), sent: map[string][]allocSent{}}
	as.perms.Store(allocPerms)
	as.down.Store("")
	cycle, run := as.stubbedCycle(), as.stubbedRun(as.run, false)
	keyFigure := as.stubbedKey()
	as.answers = map[string]http.HandlerFunc{
		"createAllocationCycle": answer(201, mustJSON(t, &cycle)),
		"runAllocationCycle": answerOf(t, &gen.AllocationRunResult{AllocationCycleID: as.cycle, AllocationCycleCode: "SHARED",
			AllocationCycleName: "Shared services", LegalEntityID: as.company, FiscalYear: 2026, FiscalPeriod: 11, Posted: true,
			Run: gen.NewOptAllocationRun(run)}),
		"reverseAllocationRun":              answerOf(t, &run),
		"createStatisticalKeyFigure":        answer(201, mustJSON(t, &keyFigure)),
		"createStatisticalKeyFigurePosting": answer(201, as.postingJSON()),
	}
	as.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for key, h := range as.routes(t) {
		as.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if as.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, as.st)
	return as, b, token
}

// postingJSON is a posting of EMPL's values.
func (as *allocStub) postingJSON() string {
	return fmt.Sprintf(`{"id":%q,"statistical_key_figure_id":%q,"statistical_key_figure_code":"EMPL","unit":"EA","legal_entity_id":%q,
		"fiscal_year":2026,"fiscal_period":11,"lines":[{"cost_center_id":%q,"cost_center_code":"2000","value":"3"}],
		"created_at":"2026-11-20T09:00:00Z","created_by":%q}`, uuid.New(), as.key, as.company, as.sales, as.who)
}

// write is the handler of a write: it keeps what was sent and answers as
// the test asks.
func (as *allocStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		as.mu.Lock()
		as.sent[op] = append(as.sent[op], allocSent{body: string(body), key: r.Header.Get("Idempotency-Key"), ifMatch: r.Header.Get("If-Match")})
		h := as.answers[op]
		as.mu.Unlock()
		h(w, r)
	}
}

// routes are the stub's reads and writes.
func (as *allocStub) routes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	cycle, odd := as.stubbedCycle(), as.stubbedCycle()
	odd.ID, odd.Code, odd.Kind, odd.ShareBasis, odd.Segments = as.oddCycle, "ODD", "settlement", "by_weight", nil
	runs := map[string]gen.AllocationRun{as.run.String(): as.stubbedRun(as.run, false), as.reversed.String(): as.stubbedRun(as.reversed, true)}
	keyFigure := as.stubbedKey()
	center := func(id uuid.UUID, code string) string { return centerJSON(id, as.company, code) }
	return map[string]http.HandlerFunc{
		"GET /v1/me":             func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(as.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(as.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-20","time_zone":"Europe/Berlin"}`,
			as.company)),
		"GET /v1/cost-centers": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("code") {
			case "":
				answer(200, `{"items":[`+center(as.admin, "1000")+`,`+center(as.sales, "2000")+`]}`)(w, r)
			case "1000":
				answer(200, `{"items":[`+center(as.admin, "1000")+`]}`)(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
		"GET /v1/accounts": answer(200, fmt.Sprintf(`{"items":[{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,
			"updated_at":"2026-10-22T10:00:00Z","chart_id":%q,"number":"699000","name":"Assessments","account_type":"expense",
			"is_balance_sheet":false,"reconciliation_kind":"none","status":"active","company_settings":[]}]}`, as.account, as.who, as.who)),
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: as.who, DisplayName: "Carla", Kind: "human"}}}),
		"GET /v1/allocation-cycles": answerOf(t, &gen.AllocationCyclePage{Items: []gen.AllocationCycle{cycle, odd},
			NextPageToken: gen.NewOptString("c2")}),
		"GET /v1/allocation-cycles/": func(w http.ResponseWriter, r *http.Request) {
			if strings.TrimPrefix(r.URL.Path, "/v1/allocation-cycles/") != as.cycle.String() {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			w.Header().Set("ETag", `"3"`)
			answerOf(t, &cycle)(w, r)
		},
		"POST /v1/allocation-cycles":  as.write("createAllocationCycle"),
		"POST /v1/allocation-cycles/": as.write("runAllocationCycle"),
		"GET /v1/allocation-runs": answerOf(t, &gen.AllocationRunPage{Items: []gen.AllocationRun{runs[as.run.String()], runs[as.reversed.String()]},
			NextPageToken: gen.NewOptString("r2")}),
		"GET /v1/allocation-runs/": func(w http.ResponseWriter, r *http.Request) {
			run, ok := runs[strings.TrimPrefix(r.URL.Path, "/v1/allocation-runs/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, &run)(w, r)
		},
		"POST /v1/allocation-runs/": as.write("reverseAllocationRun"),
		"GET /v1/statistical-key-figures": answerOf(t, &gen.StatisticalKeyFigurePage{Items: []gen.StatisticalKeyFigure{keyFigure},
			NextPageToken: gen.NewOptString("k2")}),
		"GET /v1/statistical-key-figures/": func(w http.ResponseWriter, r *http.Request) {
			if strings.TrimPrefix(r.URL.Path, "/v1/statistical-key-figures/") != as.key.String() {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, &keyFigure)(w, r)
		},
		"GET /v1/statistical-key-figures/" + as.key.String() + "/values": answerOf(t, &gen.StatisticalKeyFigureValuePage{
			StatisticalKeyFigureID: as.key, StatisticalKeyFigureCode: "EMPL", Unit: "EA", LegalEntityID: as.company, FiscalYear: 2026, FiscalPeriod: 11,
			Items: []gen.StatisticalKeyFigureValue{{CostCenterID: as.sales, CostCenterCode: "2000", Value: "3.5"}}, Total: "3.5",
			NextPageToken: gen.NewOptString("v2")}),
		"POST /v1/statistical-key-figures":  as.write("createStatisticalKeyFigure"),
		"POST /v1/statistical-key-figures/": as.write("createStatisticalKeyFigurePosting"),
	}
}

// answerWith sets the answer of a write.
func (as *allocStub) answerWith(op string, h http.HandlerFunc) {
	as.mu.Lock()
	defer as.mu.Unlock()
	as.answers[op] = h
}

// last is what the write was last sent; ok is false when it was never sent.
func (as *allocStub) last(op string) (allocSent, bool) {
	as.mu.Lock()
	defer as.mu.Unlock()
	if len(as.sent[op]) == 0 {
		return allocSent{}, false
	}
	return as.sent[op][len(as.sent[op])-1], true
}

// writes is how often the write was sent.
func (as *allocStub) writes(op string) int {
	as.mu.Lock()
	defer as.mu.Unlock()
	return len(as.sent[op])
}

// queried is whether a call the stub answered had the query's key and
// value.
func (as *allocStub) queried(key, value string) bool {
	as.st.mu.Lock()
	defer as.st.mu.Unlock()
	for _, q := range as.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// allocCheck is one page of the stub: its address, the status and what it
// holds.
type allocCheck struct {
	path  string
	code  int
	wants []string
}

// checkAllocPages gets each page and checks it.
func checkAllocPages(t *testing.T, b *browser, cases map[string]allocCheck) {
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

// allocForm is a form's fields with its token and key.
func allocForm(token, key string, pairs ...string) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {key}}
	for i := 0; i+1 < len(pairs); i += 2 {
		v.Add(pairs[i], pairs[i+1])
	}
	return v
}

// formKeyOf is the idempotency key the page's form carries.
func formKeyOf(t *testing.T, r response, action string) string {
	t.Helper()
	form := r.page(t).form(action)
	if form == nil {
		t.Fatalf("got no form to %s", action)
	}
	return field(form, "idempotency_key")
}

// TestAllocListsStubbed: each list with its rows, the next page the API's
// token asks for, its filters and the way to a new one; a filter that is
// not valid refused before the API is asked; a reader offered nothing new;
// the API's refusal explained and the API down failing the page.
func TestAllocListsStubbed(t *testing.T) {
	as, b, _ := newAllocStub(t)
	company := as.company.String()
	checkAllocPages(t, b, map[string]allocCheck{
		"cycles": {"/allocation-cycles?page=c1", http.StatusOK, []string{"SHARED", "Shared services", "Acme GmbH", "Distribution", "Fixed percentages",
			"settlement", "by_weight", `href="/allocation-cycles?page=c2"`, `href="/allocation-cycles/new"`, `href="/allocation-cycles/` + as.cycle.String()}},
		"a company's cycles": {"/allocation-cycles?kind=assessment&code=shared&legal_entity_id=" + company, http.StatusOK,
			[]string{"1000 Center", `value="SHARED"`}},
		"cycles: a company no id": {"/allocation-cycles?legal_entity_id=x", http.StatusBadRequest, []string{"not valid"}},
		"cycles: a sender no id":  {"/allocation-cycles?sender_cost_center_id=x", http.StatusBadRequest, nil},
		"cycles: a code no code":  {"/allocation-cycles?code=a%20b", http.StatusBadRequest, nil},
		"runs": {"/allocation-runs?page=r1", http.StatusOK, []string{"SHARED", "2026", "1,234.56", "100000043", `href="/allocation-runs?page=r2"`,
			`href="/allocation-runs/` + as.run.String(), `href="/journal/entries/`, "In force", "Reversed"}},
		"runs filtered": {"/allocation-runs?reversed=true&fiscal_year=2026&period=11&allocation_cycle_id=" + as.cycle.String() + "&legal_entity_id=" +
			company, http.StatusOK, []string{"SHARED"}},
		"runs: a year no year":        {"/allocation-runs?fiscal_year=20x6", http.StatusBadRequest, []string{"not valid"}},
		"runs: a view no view":        {"/allocation-runs?reversed=maybe", http.StatusBadRequest, nil},
		"runs: a period too late":     {"/allocation-runs?period=17", http.StatusBadRequest, nil},
		"runs: a cycle no id":         {"/allocation-runs?allocation_cycle_id=x", http.StatusBadRequest, nil},
		"key figures":                 {"/key-figures?page=k1", http.StatusOK, []string{"EMPL", "Employees", "EA", "Acme GmbH", `href="/key-figures?page=k2"`, `href="/key-figures/new"`}},
		"key figures of a code":       {"/key-figures?code=empl&legal_entity_id=" + company, http.StatusOK, []string{"EMPL"}},
		"key figures: no company":     {"/key-figures?legal_entity_id=x", http.StatusBadRequest, []string{"not valid"}},
		"key figures: a code no code": {"/key-figures?code=%3F", http.StatusBadRequest, nil},
	})
	for _, q := range [][2]string{{"kind", "assessment"}, {"code", "SHARED"}, {"page_token", "c1"}, {"order_by", "code"}, {"reversed", "true"},
		{"fiscal_period", "11"}, {"page_token", "k1"}} {
		if !as.queried(q[0], q[1]) {
			t.Errorf("filters: got no list asked for with %s=%s", q[0], q[1])
		}
	}
	as.down.Store("GET /v1/cost-centers")
	status(t, "senders unread", b.get("/allocation-cycles?legal_entity_id="+company), http.StatusOK)
	as.down.Store("")
	as.perms.Store([]string{permAllocRead, permAllocKeyRead})
	for _, list := range []string{"/allocation-cycles", "/key-figures"} {
		if p := b.get(list).page(t); strings.Contains(p.raw, `href="`+list+`/new"`) {
			t.Errorf("a reader's %s: got the way to a new one, want none", list)
		}
	}
	if p := b.get("/allocation-runs").page(t); strings.Contains(p.raw, `href="/journal/entries/`) {
		t.Error("a reader's runs: got the entries linked, want none without ledger.entry.read")
	}
	as.perms.Store(allocPerms)
	for list, api := range map[string]string{"/allocation-cycles": "GET /v1/allocation-cycles", "/allocation-runs": "GET /v1/allocation-runs",
		"/key-figures": "GET /v1/statistical-key-figures"} {
		was := as.st.routes[api]
		as.st.routes[api] = answer(403, problemJSON(403, "identity.permission_missing"))
		r := b.get(list)
		status(t, list+" refused", r, http.StatusForbidden)
		holds(t, list+" refused", r.page(t).mainText(), "could not be shown", "identity.permission_missing")
		as.st.routes[api] = was
		as.down.Store(api)
		status(t, list+" down", b.get(list), http.StatusServiceUnavailable)
		as.down.Store("")
	}
}

// TestAllocCycleStubbed: a cycle's page with its segments (the second's
// key figure linked), the way to run it, its runs with their next page and
// what was just done; the period a run had nothing to post in said, and
// none when the address's period is not valid; the runs refused in their
// place; a reader of cycles not offered to run one; a cycle not found or
// no id not found, one refused explained on a page of its own.
func TestAllocCycleStubbed(t *testing.T) {
	as, b, _ := newAllocStub(t)
	path := "/allocation-cycles/" + as.cycle.String()
	checkAllocPages(t, b, map[string]allocCheck{
		"the cycle": {path + "?done=created&page=r1", http.StatusOK, []string{"The cycle was created.", "SHARED", "Shared services", "Acme GmbH",
			"Segment 1", "Segment 2", "100.00", "10.00", "699000", `href="/key-figures/` + as.key.String(), `href="` + path + `/run"`,
			`href="` + path + `?page=r2"`, `href="/allocation-runs?allocation_cycle_id=` + as.cycle.String(), "100000043", `href="/cost-centers/`}},
		"nothing posted": {path + "?done=nothing&fiscal_year=2026&period=11", http.StatusOK, []string{"Nothing was posted", "2026/11"}},
		"not found":      {"/allocation-cycles/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":          {"/allocation-cycles/x", http.StatusNotFound, nil},
	})
	if p := b.get(path + "?done=nothing&fiscal_year=2026&period=x").page(t); strings.Contains(p.mainText(), "Nothing was posted") {
		t.Error("nothing posted in a period not valid: got the notice, want none")
	}
	as.perms.Store([]string{permAllocRead})
	if p := b.get(path).page(t); strings.Contains(p.raw, `href="`+path+`/run"`) || strings.Contains(p.raw, `href="/key-figures/`) {
		t.Error("a reader: got the way to run it or to the key figure, want neither")
	}
	if p := b.get(path).page(t); strings.Contains(p.raw, `href="/cost-centers/`) {
		t.Error("a reader of cycles alone: got a receiver linked to its cost center, want its code alone")
	}
	as.perms.Store(allocPerms)
	as.down.Store("GET /v1/allocation-runs")
	status(t, "runs down", b.get(path), http.StatusServiceUnavailable)
	as.down.Store("")
	as.st.routes["GET /v1/allocation-runs"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(path)
	status(t, "runs refused", r, http.StatusOK)
	holds(t, "runs refused", r.page(t).mainText(), "The runs could not be shown")
	as.down.Store("GET /v1/allocation-cycles/")
	status(t, "the cycle down", b.get(path), http.StatusServiceUnavailable)
	as.down.Store("")
	as.st.routes["GET /v1/allocation-cycles/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "This page could not be shown", "Back to the allocation cycles")
}

// TestAllocPersonUnreadStubbed: every page of the lane fails with the API
// when the signed-in person cannot be read.
func TestAllocPersonUnreadStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	as.down.Store("GET /v1/me")
	cycle, run, key := as.cycle.String(), as.run.String(), as.key.String()
	for _, page := range []string{"/allocation-cycles", "/allocation-cycles/new", "/allocation-cycles/" + cycle, "/allocation-cycles/" + cycle + "/run",
		"/allocation-runs", "/allocation-runs/" + run, "/key-figures", "/key-figures/new", "/key-figures/" + key, "/key-figures/" + key + "/post"} {
		status(t, page, b.get(page), http.StatusServiceUnavailable)
	}
	for _, action := range []string{"/allocation-cycles/new", "/allocation-cycles/" + cycle + "/run", "/allocation-runs/" + run + "/reverse",
		"/key-figures/new", "/key-figures/" + key + "/post"} {
		status(t, action, b.do(http.MethodPost, action, allocForm(token, uuid.NewString(), "if_match", `"3"`)), http.StatusServiceUnavailable)
	}
}

// TestAllocBarredStubbed: a person who may not create, run or post is told
// so with 403 on the form and its send, and nothing is written.
func TestAllocBarredStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	as.perms.Store([]string{permAllocRead, permAllocKeyRead})
	cycle, key := as.cycle.String(), as.key.String()
	for page, want := range map[string]string{"/allocation-cycles/new": "You may not create allocation cycles",
		"/allocation-cycles/" + cycle + "/run": "You may not run allocation cycles", "/key-figures/new": "You may not create key figures",
		"/key-figures/" + key + "/post": "You may not post key figure values"} {
		r := b.get(page)
		status(t, page, r, http.StatusForbidden)
		holds(t, page, r.page(t).mainText(), want)
		r = b.do(http.MethodPost, page, allocForm(token, uuid.NewString(), "if_match", `"3"`))
		status(t, page+" sent", r, http.StatusForbidden)
	}
	for _, op := range []string{"createAllocationCycle", "runAllocationCycle", "createStatisticalKeyFigure", "createStatisticalKeyFigurePosting"} {
		if n := as.writes(op); n != 0 {
			t.Errorf("%s: got %d writes, want none", op, n)
		}
	}
}

// TestAllocNotFormsStubbed: a send without its key or If-Match is not the
// page's form and is refused with 400; an address without an id is not
// found.
func TestAllocNotFormsStubbed(t *testing.T) {
	as, b, token := newAllocStub(t)
	cycle, run, key := as.cycle.String(), as.run.String(), as.key.String()
	for _, action := range []string{"/allocation-cycles/new", "/allocation-cycles/" + cycle + "/run", "/allocation-runs/" + run + "/reverse",
		"/key-figures/new", "/key-figures/" + key + "/post"} {
		status(t, action+" no key", b.do(http.MethodPost, action, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	}
	for _, action := range []string{"/allocation-cycles/" + cycle + "/run", "/allocation-runs/" + run + "/reverse"} {
		status(t, action+" no If-Match", b.do(http.MethodPost, action, allocForm(token, uuid.NewString())), http.StatusBadRequest)
	}
	for _, page := range []string{"/allocation-cycles/x/run", "/allocation-runs/x", "/key-figures/x", "/key-figures/x/post"} {
		status(t, page, b.get(page), http.StatusNotFound)
	}
	for _, action := range []string{"/allocation-cycles/x/run", "/allocation-runs/x/reverse", "/key-figures/x/post"} {
		status(t, action, b.do(http.MethodPost, action, allocForm(token, uuid.NewString(), "if_match", `"3"`)), http.StatusNotFound)
	}
}
