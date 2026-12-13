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

// costPlanStub is a stub API holding two plan versions (PLAN, open, and
// FC, locked), company 2000 in EUR whose year today is 2026, three plan
// lines with a next page, account 610000, cost center 1000 and profit
// center PC1 (other numbers and codes unknown). perms are the person's
// permissions, down names the one call that answers 503 ("" for none),
// answers holds the writes' answers by operation and bodies what each
// write was last sent, with its Idempotency-Key in keys.
type costPlanStub struct {
	st                      *stubbed
	perms, down             atomic.Value
	mu                      sync.Mutex
	answers                 map[string]http.HandlerFunc
	bodies, keys            map[string]string
	writes                  atomic.Int32
	open, locked, company   uuid.UUID
	account, center, profit uuid.UUID
	batch                   gen.PlanBatch
	plan, fc                gen.PlanCategory
}

// costPlanPerms are every permission the plan screens hide by.
var costPlanPerms = []string{"controlling.plan.read", permCostPlanWrite, permCostPlanLock, permReadCompanies, permReadAccounts, permReadCenters}

// newCostPlanStub is the stub behind a signed-in browser; every write
// answers as done until a test says otherwise.
func newCostPlanStub(t *testing.T) (*costPlanStub, *browser) {
	t.Helper()
	cs := &costPlanStub{open: uuid.New(), locked: uuid.New(), company: uuid.New(), account: uuid.New(), center: uuid.New(), profit: uuid.New(),
		bodies: map[string]string{}, keys: map[string]string{}}
	cs.perms.Store(costPlanPerms)
	cs.down.Store("")
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	cs.plan = gen.PlanCategory{ID: cs.open, Version: 2, CreatedAt: at, CreatedBy: cs.open, UpdatedAt: at, Code: "PLAN", Name: "Budget"}
	cs.fc = gen.PlanCategory{ID: cs.locked, Version: 4, CreatedAt: at, CreatedBy: cs.open, UpdatedAt: at, Code: "FC", Name: "Forecast", Locked: true}
	cs.batch = gen.PlanBatch{ID: uuid.New(), PlanCategoryID: cs.open, LegalEntityID: cs.company, FiscalYear: 2026, BatchKey: "web-1", LineCount: 1,
		CreatedAt: at, CreatedBy: cs.open}
	cs.answers = map[string]http.HandlerFunc{
		"createPlanCategory": answer(201, mustJSON(t, &cs.plan)),
		"lockPlanCategory":   answerOf(t, &cs.plan),
		"unlockPlanCategory": answerOf(t, &cs.fc),
		"copyPlanCategory":   answerOf(t, &cs.batch),
		"applyPlanBatch":     answerOf(t, &cs.batch),
		"uploadPlanLines":    answerOf(t, &cs.batch),
	}
	cs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	for key, h := range cs.routes(t) {
		cs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if cs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, _ := stubStack(t, cs.st)
	return cs, b
}

// routes are the stub's answers by method and path.
func (cs *costPlanStub) routes(t *testing.T) map[string]http.HandlerFunc {
	t.Helper()
	write := func(op string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			cs.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			cs.mu.Lock()
			cs.bodies[op], cs.keys[op] = string(body), r.Header.Get("Idempotency-Key")
			h := cs.answers[op]
			cs.mu.Unlock()
			h(w, r)
		}
	}
	line := func(period int32, center bool) gen.PlanLine {
		l := gen.PlanLine{ID: uuid.New(), PlanBatchID: cs.batch.ID, PlanCategoryID: cs.open, LegalEntityID: cs.company, FiscalYear: 2026,
			FiscalPeriod: period, AccountID: cs.account, AccountNumber: "610000", AccountName: "Office", Amount: eur("1200.00"), CreatedAt: cs.plan.CreatedAt,
			CreatedBy: cs.open}
		if center {
			l.CostCenterCode, l.CostCenterName = gen.NewOptString("1000"), gen.NewOptString("Admin")
			l.Quantity = gen.NewOptQuantity(gen.Quantity{Value: "3", Unit: "EA"})
		} else {
			l.ProfitCenterCode, l.ProfitCenterName, l.Amount = gen.NewOptString("PC1"), gen.NewOptString("Retail"), eur("-500.00")
		}
		return l
	}
	byCode := func(key, code, item string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get(key) {
			case "", code:
				answer(200, `{"items":[`+item+`]}`)(w, r)
			case "REFUSED":
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		}
	}
	profit := fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","code":"PC1",
		"name":"Retail","responsible":"x","status":"active","legal_entity_ids":[%q],"periods":[]}`, cs.profit, cs.profit, cs.company)
	return map[string]http.HandlerFunc{
		"GET /v1/me":              func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(cs.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(cs.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/legal-entities/": answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Europe/Berlin"}`, cs.company)),
		"GET /v1/plan-categories": answerOf(t, &gen.PlanCategoryPage{Items: []gen.PlanCategory{cs.plan, cs.fc}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/plan-categories/": func(w http.ResponseWriter, r *http.Request) {
			switch strings.TrimPrefix(r.URL.Path, "/v1/plan-categories/") {
			case cs.open.String():
				answerOf(t, &cs.plan)(w, r)
			case cs.locked.String():
				answerOf(t, &cs.fc)(w, r)
			default:
				answer(404, problemJSON(404, "request.not_found"))(w, r)
			}
		},
		"POST /v1/plan-categories": write("createPlanCategory"),
		"POST /v1/plan-categories/": func(w http.ResponseWriter, r *http.Request) {
			_, verb, _ := strings.Cut(r.URL.Path, ":")
			write(verb+"PlanCategory")(w, r)
		},
		"POST /v1/plan-batches":  write("applyPlanBatch"),
		"POST /v1/plan-uploads":  write("uploadPlanLines"),
		"GET /v1/plan-lines":     answerOf(t, &gen.PlanLinePage{Items: []gen.PlanLine{line(1, true), line(2, false)}, NextPageToken: gen.NewOptString("l2")}),
		"GET /v1/accounts":       byCode("number", "610000", masterAccountJSON(cs.account, "610000", "expense", "active", cs.company)),
		"GET /v1/cost-centers":   byCode("code", "1000", centerJSON(cs.center, cs.company, "1000")),
		"GET /v1/profit-centers": byCode("code", "PC1", profit),
	}
}

// answerWith sets the answer of a write.
func (cs *costPlanStub) answerWith(op string, h http.HandlerFunc) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.answers[op] = h
}

// sent is what the write was last sent and its idempotency key.
func (cs *costPlanStub) sent(op string) (body, key string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.bodies[op], cs.keys[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (cs *costPlanStub) queried(key, value string) bool {
	cs.st.mu.Lock()
	defer cs.st.mu.Unlock()
	for _, q := range cs.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// costPlanCheck is one page of the stub: its address, the status and
// what it holds.
type costPlanCheck struct {
	path  string
	code  int
	wants []string
}

// checkCostPlanPages gets each page and checks it.
func checkCostPlanPages(t *testing.T, b *browser, cases map[string]costPlanCheck) {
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

// costPlanPost posts the form drawn at page to action with the fields
// changed; a field set to "" is left out.
func costPlanPost(b *browser, page, action string, fields url.Values) response {
	b.s.t.Helper()
	form := formTo(b.get(page).page(b.s.t), action)
	if form == nil {
		b.s.t.Fatalf("got no form to %s on %s", action, page)
	}
	v := formValues(form)
	for k, x := range fields {
		v.Del(k)
		if len(x) > 0 && x[0] != "" {
			v[k] = x
		}
	}
	return b.do(http.MethodPost, action, v)
}

// TestCostPlanVersionsStubbed: the versions' list with its next page, a
// locked version said so, the way to a new one; a code that is none
// refused before the API is asked; a reader offered no new version; the
// list refused is explained, the API down fails the page.
func TestCostPlanVersionsStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the list":   {"/plan-categories?page=n1&code=plan", http.StatusOK, []string{"PLAN", "Budget", "FC", "Locked", "Open", `href="/plan-categories?code=plan&amp;page=n2"`, `href="/plan-categories/new"`, `href="/plan-categories/` + cs.open.String() + `"`}},
		"a bad code": {"/plan-categories?code=x!", http.StatusBadRequest, []string{"Type a code of one to ten"}},
	})
	if !cs.queried("page_token", "n1") {
		t.Error("the list: got no page token, want the address's")
	}
	cs.perms.Store([]string{"controlling.plan.read"})
	if p := b.get("/plan-categories").page(t); strings.Contains(p.raw, `href="/plan-categories/new"`) {
		t.Error("a reader: got the way to a new version, want none")
	}
	cs.st.routes["GET /v1/plan-categories"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/plan-categories")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The plan versions cannot be shown", "identity.permission_missing")
	cs.st.routes["GET /v1/plan-categories"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/plan-categories"), http.StatusServiceUnavailable)
}

// TestCostPlanVersionStubbed: an open version's page with its lock, its
// first lines of the company's year with their next page and the ways to
// plan and copy; a locked one with its unlock and no way to plan; a
// person who may not lock is told why; no company, a year that is none,
// the lines refused (in their place) or down (the page fails); a version
// not found, no id, or refused on a page of its own.
func TestCostPlanVersionStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	open, locked := "/plan-categories/"+cs.open.String(), "/plan-categories/"+cs.locked.String()
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"open": {open + "?done=created", http.StatusOK, []string{"The plan version was created.", "Budget", `action="` + open + `/lock"`, "1000 Admin",
			"PC1 Retail", "610000 Office", "(500.00)", "page=l2", `href="` + open + `/copy"`, "/plan-lines/new?legal_entity_id=" + cs.company.String(),
			"/plan-lines/upload?", `value="2026"`}},
		"locked":    {locked + "?done=lock", http.StatusOK, []string{"The version was locked.", `action="` + locked + `/unlock"`, "erp-btn--danger"}},
		"bad year":  {open + "?fiscal_year=x", http.StatusOK, nil},
		"not found": {"/plan-categories/" + uuid.NewString(), http.StatusNotFound, nil},
		"no id":     {"/plan-categories/x", http.StatusNotFound, nil},
	})
	if p := b.get(locked).page(t); strings.Contains(p.raw, "/plan-lines/new") {
		t.Error("locked: got the way to plan lines, want none")
	}
	cs.perms.Store([]string{"controlling.plan.read", permReadCompanies})
	holds(t, "a reader", b.get(open).page(t).mainText(), "You may read this version but not lock or unlock it.")
	cs.perms.Store(costPlanPerms)
	cs.down.Store("GET /v1/legal-entities")
	holds(t, "no company", b.get(open).page(t).mainText(), "There is no company to plan in")
	cs.down.Store("GET /v1/plan-lines")
	status(t, "lines down", b.get(open), http.StatusServiceUnavailable)
	cs.down.Store("")
	cs.st.routes["GET /v1/plan-lines"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(open)
	status(t, "lines refused", r, http.StatusOK)
	holds(t, "lines refused", r.page(t).mainText(), "The plan lines cannot be shown", "Budget")
	cs.st.routes["GET /v1/plan-categories/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = b.get(open)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The plan version cannot be shown")
	cs.st.routes["GET /v1/plan-categories/"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "down", b.get(open), http.StatusServiceUnavailable)
}

// TestCostPlanNewStubbed: the form creates the version, its code in
// capitals, with the form's key, and leads to it; a code or name wrong is
// said before the API is asked; a code taken is said beside the field; a
// person who may not plan is told so with 403, no form and no write, GET
// and POST alike; a form with no key is refused; the API down fails it.
func TestCostPlanNewStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	const path = "/plan-categories/new"
	r := costPlanPost(b, path, path, url.Values{"code": {" plan "}, "name": {"Budget"}})
	status(t, "created", r, http.StatusSeeOther)
	if want := "/plan-categories/" + cs.open.String() + "?done=created"; r.location() != want {
		t.Errorf("created: got %q, want %q", r.location(), want)
	}
	if body, key := cs.sent("createPlanCategory"); !strings.Contains(body, `"code":"PLAN"`) || key == "" {
		t.Errorf("created: got %s with key %q, want the code in capitals and a key", body, key)
	}
	key := uuid.NewString()
	r = costPlanPost(b, path, path, url.Values{"code": {"x!"}, "name": {""}, "idempotency_key": {key}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	holds(t, "wrong", r.page(t).mainText(), "Type a code of one to ten", "Type a name of at most 100 characters.")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got != key {
		t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	cs.answerWith("createPlanCategory", answer(409, problemJSON(409, "controlling.plan_category_exists")))
	r = costPlanPost(b, path, path, url.Values{"code": {"PLAN"}, "name": {"Budget"}, "idempotency_key": {key}})
	status(t, "exists", r, http.StatusConflict)
	holds(t, "exists", r.page(t).mainText(), "A plan version with this code exists already")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got == key || got == "" {
		t.Errorf("exists: got key %q, want a fresh one (the API keeps its refusal under %q)", got, key)
	}
	cs.answerWith("createPlanCategory", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanPost(b, path, path, url.Values{"code": {"PLAN"}, "name": {"Budget"}}), http.StatusServiceUnavailable)
	status(t, "no key", costPlanPost(b, path, path, url.Values{"idempotency_key": {""}}), http.StatusBadRequest)
	token := b.csrf()
	cs.perms.Store([]string{"controlling.plan.read"})
	writes := cs.writes.Load()
	r = b.get(path)
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not create plan versions")
	status(t, "barred post", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "code": {"X"},
		"name": {"X"}}), http.StatusForbidden)
	if cs.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}

// TestCostPlanLockStubbed: the lock and the unlock are sent at the
// version read with the form's key and lead back saying so; refused, the
// page is drawn again with the refusal; a form with no version is
// refused; a version that is no id is not found; the API down fails it.
func TestCostPlanLockStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	open, locked := "/plan-categories/"+cs.open.String(), "/plan-categories/"+cs.locked.String()
	r := costPlanPost(b, open, open+"/lock", nil)
	status(t, "lock", r, http.StatusSeeOther)
	if r.location() != open+"?done=lock" {
		t.Errorf("lock: got %q, want the version saying so", r.location())
	}
	if _, key := cs.sent("lockPlanCategory"); key == "" {
		t.Error("lock: got no idempotency key, want the form's")
	}
	status(t, "unlock", costPlanPost(b, locked, locked+"/unlock", nil), http.StatusSeeOther)
	cs.answerWith("lockPlanCategory", answer(409, problemJSON(409, "controlling.plan_category_locked")))
	r = costPlanPost(b, open, open+"/lock", nil)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The version's lock was not changed", "The version is locked")
	cs.answerWith("lockPlanCategory", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanPost(b, open, open+"/lock", nil), http.StatusServiceUnavailable)
	status(t, "no version", costPlanPost(b, open, open+"/lock", url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "no id", b.do(http.MethodPost, "/plan-categories/x/lock", url.Values{"csrf_token": {b.csrf()}}), http.StatusNotFound)
	token := b.csrf()
	cs.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "who down", b.do(http.MethodPost, open+"/lock", url.Values{"csrf_token": {token}, "if_match": {`"2"`},
		"idempotency_key": {uuid.NewString()}}), http.StatusServiceUnavailable)
	cs.st.routes["GET /v1/me"] = answer(200, meJSON(costPlanPerms...))
}

// TestCostPlanCopyStubbed: the copy is sent with the target, company,
// year and percentage typed in the person's locale, and leads to the
// lines it wrote; what is wrong is said before the API is asked; a
// target already planned asks whether to replace it, and the replace is
// sent so; the API's field errors are said beside their fields; with no
// other version there is nothing to copy into; a person who may not plan
// is told so with 403 and no write; a version that is no id is not found.
func TestCostPlanCopyStubbed(t *testing.T) {
	cs, b := newCostPlanStub(t)
	path := "/plan-categories/" + cs.open.String() + "/copy"
	fields := url.Values{"target_plan_category_id": {cs.locked.String()}, "percentage": {"105.5"}}
	checkCostPlanPages(t, b, map[string]costPlanCheck{
		"the form":  {path, http.StatusOK, []string{"FC Forecast", "Acme GmbH", `value="100"`, `value="2026"`, "Copied from"}},
		"no id":     {"/plan-categories/x/copy", http.StatusNotFound, nil},
		"not found": {"/plan-categories/" + uuid.NewString() + "/copy", http.StatusNotFound, nil},
	})
	r := costPlanPost(b, path, path, fields)
	status(t, "copied", r, http.StatusSeeOther)
	if !strings.Contains(r.location(), "done=copied") || !strings.Contains(r.location(), "plan_batch_id="+cs.batch.ID.String()) {
		t.Errorf("copied: got %q, want the batch's lines saying so", r.location())
	}
	if body, _ := cs.sent("copyPlanCategory"); !strings.Contains(body, `"percentage":"105.5"`) || !strings.Contains(body, `"replace":false`) {
		t.Errorf("copied: got %s, want the percentage and no replace", body)
	}
	key := uuid.NewString()
	r = costPlanPost(b, path, path, url.Values{"target_plan_category_id": {""}, "percentage": {"x"}, "fiscal_year": {"x"}, "legal_entity_id": {""},
		"idempotency_key": {key}})
	status(t, "wrong", r, http.StatusUnprocessableEntity)
	holds(t, "wrong", r.page(t).mainText(), "Choose the version to copy into.", "Type a percentage", "Choose a company.")
	if got := field(formTo(r.page(t), path), "idempotency_key"); got != key {
		t.Errorf("wrong: got key %q, want the one sent, %q (nothing was sent under it)", got, key)
	}
	cs.answerWith("copyPlanCategory", answer(409, problemJSON(409, "controlling.plan_copy_target_planned")))
	r = costPlanPost(b, path, path, fields)
	status(t, "planned", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "planned", p.mainText(), "Replace the target's plan?")
	cs.answerWith("copyPlanCategory", answerOf(t, &cs.batch))
	status(t, "replaced", b.do(http.MethodPost, path, formValues(formTo(p, path))), http.StatusSeeOther)
	if body, _ := cs.sent("copyPlanCategory"); !strings.Contains(body, `"replace":true`) {
		t.Errorf("replaced: got %s, want the replace", body)
	}
	cs.answerWith("copyPlanCategory", answer(422, `{"type":"about:blank","title":"x","status":422,"code":"controlling.plan_copy_invalid",
		"errors":[{"field":"percentage","code":"invalid","message":"x"},{"field":"other","code":"x","message":"x"}]}`))
	r = costPlanPost(b, path, path, fields)
	status(t, "invalid", r, http.StatusUnprocessableEntity)
	holds(t, "invalid", r.page(t).mainText(), "The copy cannot be made as asked")
	cs.answerWith("copyPlanCategory", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "down", costPlanPost(b, path, path, fields), http.StatusServiceUnavailable)
	status(t, "no version", costPlanPost(b, path, path, url.Values{"if_match": {""}}), http.StatusBadRequest)
	status(t, "no id post", b.do(http.MethodPost, "/plan-categories/x/copy", url.Values{"csrf_token": {b.csrf()}}), http.StatusNotFound)
	cs.st.routes["GET /v1/plan-categories"] = answerOf(t, &gen.PlanCategoryPage{Items: []gen.PlanCategory{cs.plan}})
	holds(t, "no target", b.get(path).page(t).mainText(), "There is no other version to copy into")
	token := b.csrf()
	cs.perms.Store([]string{"controlling.plan.read"})
	writes := cs.writes.Load()
	status(t, "barred", b.get(path), http.StatusForbidden)
	status(t, "barred post", b.do(http.MethodPost, path, url.Values{"csrf_token": {token}, "if_match": {`"2"`}, "idempotency_key": {uuid.NewString()}}),
		http.StatusForbidden)
	if cs.writes.Load() != writes {
		t.Error("barred: got a write, want none")
	}
}
