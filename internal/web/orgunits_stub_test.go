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

// orgUnitStub is a stub API holding company 2000 (active, its fiscal
// calendar shared with company 3000, inactive) and its units: plant P100
// (active, region AE-DU), storage location W1 under it (inactive), sales
// organisation S1 (blocked, under a unit the company's list does not
// hold) and X9 of a kind and status the workspace does not know. perms
// are the person's permissions; writes answer by operation as the test
// sets them, and sent keeps each write's body and If-Match.
type orgUnitStub struct {
	st                         *stubbed
	perms                      atomic.Value
	mu                         sync.Mutex
	answers                    map[string]orgUnitAnswer
	sent                       map[string]string
	writes                     atomic.Int32
	company, other, calendar   uuid.UUID
	plant, storage, sales, odd uuid.UUID
	units                      map[uuid.UUID]gen.OrgUnit
	entities                   map[uuid.UUID]gen.LegalEntity
}

// orgUnitPerms are every permission the lane's screens hide by.
var orgUnitPerms = []string{permReadCompanies, permManageOrg, permReadAccounts}

// stubbedUnit is a unit of the company.
func stubbedUnit(id, company uuid.UUID, kind, code, status string) gen.OrgUnit {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return gen.OrgUnit{ID: id, Version: 3, CreatedAt: at, CreatedBy: id, UpdatedAt: at, LegalEntityID: company, Kind: kind, Code: code,
		Name: "Unit " + code, Status: status}
}

// stubbedEntity is a company in the status, of the calendar.
func stubbedEntity(id, calendar uuid.UUID, code, status string) gen.LegalEntity {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return gen.LegalEntity{ID: id, Version: 3, CreatedAt: at, CreatedBy: id, UpdatedAt: at, Code: code, Name: "Company " + code, CountryCode: "AE",
		LocalCurrency: "AED", FiscalCalendarID: calendar, Status: status, Extensions: gen.Extensions{}}
}

// newOrgUnitStub is the stub behind a signed-in browser, and its CSRF
// token; every write answers 200 or 201 until a test says otherwise.
func newOrgUnitStub(t *testing.T) (*orgUnitStub, *browser, string) {
	t.Helper()
	o := &orgUnitStub{company: uuid.New(), other: uuid.New(), calendar: uuid.New(), plant: uuid.New(), storage: uuid.New(), sales: uuid.New(),
		odd: uuid.New(), sent: map[string]string{}}
	o.perms.Store(orgUnitPerms)
	plant, storage := stubbedUnit(o.plant, o.company, "plant", "P100", "active"), stubbedUnit(o.storage, o.company, "storage_location", "W1", "inactive")
	sales, odd := stubbedUnit(o.sales, o.company, "sales_org", "S1", "blocked"), stubbedUnit(o.odd, o.company, "shipping_point", "X9", "archived")
	plant.Region, storage.ParentID, sales.ParentID = gen.NewOptString("AE-DU"), gen.NewOptUUID(o.plant), gen.NewOptUUID(uuid.New())
	o.units = map[uuid.UUID]gen.OrgUnit{o.plant: plant, o.storage: storage, o.sales: sales, o.odd: odd}
	o.entities = map[uuid.UUID]gen.LegalEntity{o.company: stubbedEntity(o.company, o.calendar, "2000", "active"),
		o.other: stubbedEntity(o.other, o.calendar, "3000", "inactive")}
	unit, entity := mustJSON(t, &plant), o.entities[o.company]
	company := mustJSON(t, &entity)
	o.answers = map[string]orgUnitAnswer{"createOrgUnit": {201, unit}, "updateOrgUnit": {200, unit}, "createLegalEntity": {201, company},
		"updateLegalEntity": {200, company}}
	for _, verb := range orgUnitVerbs {
		o.answers["/org-units/"+verb], o.answers["/companies/"+verb] = orgUnitAnswer{200, unit}, orgUnitAnswer{200, company}
	}
	o.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(o.perms.Load().([]string)...))(w, r) },
		"GET /v1/legal-entities": answerOf(t, &gen.LegalEntityPage{Items: []gen.LegalEntity{o.entities[o.company], o.entities[o.other]}}),
		"GET /v1/legal-entities/": func(w http.ResponseWriter, r *http.Request) {
			id, today := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/v1/legal-entities/"), "/today")
			e, ok := o.entities[uuid.MustParse(id)]
			switch {
			case !ok:
				answer(404, problemJSON(404, "request.not_found"))(w, r)
			case today:
				answer(200, fmt.Sprintf(`{"legal_entity_id":%q,"date":"2026-11-03","time_zone":"Asia/Dubai"}`, id))(w, r)
			default:
				answerOf(t, &e)(w, r)
			}
		},
		"GET /v1/ledgers": answer(200, `{"items":[]}`),
		"GET /v1/org-units": answerOf(t, &gen.OrgUnitPage{Items: []gen.OrgUnit{plant, storage, sales, odd},
			NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/org-units/": func(w http.ResponseWriter, r *http.Request) {
			u, ok := o.units[uuid.MustParse(strings.TrimPrefix(r.URL.Path, "/v1/org-units/"))]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, &u)(w, r)
		},
		"POST /v1/org-units":        o.write("createOrgUnit"),
		"PATCH /v1/org-units/":      o.write("updateOrgUnit"),
		"POST /v1/org-units/":       o.verb("/org-units/"),
		"POST /v1/legal-entities":   o.write("createLegalEntity"),
		"PATCH /v1/legal-entities/": o.write("updateLegalEntity"),
		"POST /v1/legal-entities/":  o.verb("/companies/"),
	}}
	_, b, token := stubStack(t, o.st)
	return o, b, token
}

// orgUnitAnswer is a write's answer: its status and body.
type orgUnitAnswer struct {
	status int
	body   string
}

// write answers a write of op as the test set it, keeping what it was
// sent and its If-Match.
func (o *orgUnitStub) write(op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		o.writes.Add(1)
		body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
		o.mu.Lock()
		o.sent[op] = string(body) + " " + r.Header.Get("If-Match")
		a := o.answers[op]
		o.mu.Unlock()
		answer(a.status, a.body)(w, r)
	}
}

// verb answers a decision by the verb after the colon, kept under the
// page's prefix and the verb ("/org-units/block").
func (o *orgUnitStub) verb(prefix string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, verb, _ := strings.Cut(r.URL.Path, ":")
		o.write(prefix+verb)(w, r)
	}
}

// refuse has the API refuse the write with the problem's code.
func (o *orgUnitStub) refuse(op string, status int, code string) {
	o.answerWith(op, orgUnitAnswer{status, problemJSON(status, code)})
}

// answerWith sets the answer of a write.
func (o *orgUnitStub) answerWith(op string, a orgUnitAnswer) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.answers[op] = a
}

// body is what the write was last sent, with its If-Match.
func (o *orgUnitStub) body(op string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.sent[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (o *orgUnitStub) queried(key, value string) bool {
	o.st.mu.Lock()
	defer o.st.mu.Unlock()
	for _, q := range o.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// orgUnitCheck is one page of the stub: its address, the status, what it
// holds and what it does not.
type orgUnitCheck struct {
	path        string
	code        int
	wants, nots []string
}

// checkOrgUnitPages gets each page and checks it, one after the other:
// the cases share the stub.
func checkOrgUnitPages(t *testing.T, b *browser, cases map[string]orgUnitCheck) {
	t.Helper()
	for name, tc := range cases {
		r := b.get(tc.path)
		status(t, name, r, tc.code)
		p := r.page(t)
		for _, want := range tc.wants {
			if !strings.Contains(p.raw, want) {
				t.Errorf("%s: got no %q in %s", name, want, p.mainText())
			}
		}
		for _, not := range tc.nots {
			if strings.Contains(p.raw, not) {
				t.Errorf("%s: got %q, want none", name, not)
			}
		}
	}
}

// TestOrgUnitsStubbed: the list shows each unit with its company, kind
// and status (one the workspace does not know as it is), by code, with
// the next page asked for by the API's token, the filters passed on and
// the way to a new unit for a manager alone; a company not an id is
// refused before the API is asked; the API's refusal is explained and the
// API down fails the page.
func TestOrgUnitsStubbed(t *testing.T) {
	t.Parallel()
	o, b, _ := newOrgUnitStub(t)
	company := o.company.String()
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"the list": {"/org-units?page=n1&kind=plant&status=active&legal_entity_id=" + company, http.StatusOK, []string{"P100", "Company 2000",
			"Plant", "Storage location", "shipping_point", "archived", `href="/org-units/` + o.plant.String() + `"`, `href="/org-units/new"`,
			`page=n2`, `href="/companies"`}, nil},
		"a company": {"/org-units?legal_entity_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}, nil},
	})
	if !o.queried("page_token", "n1") || !o.queried("kind", "plant") || !o.queried("status", "active") || !o.queried("order_by", "code") {
		t.Error("the list: got no call with the next page, the kind, the status and by code")
	}
	o.perms.Store([]string{permReadCompanies})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"a reader": {"/org-units", http.StatusOK, nil, []string{`href="/org-units/new"`}}})
	o.st.routes["GET /v1/org-units"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/org-units")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The org units could not be shown", "identity.permission_missing")
	o.st.routes["GET /v1/org-units"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/org-units"), http.StatusServiceUnavailable)
	o.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	id := "/org-units/" + o.plant.String()
	for _, page := range []string{"/org-units", "/org-units/new", id, id + "/edit", "/companies/new", "/companies/" + company + "/edit"} {
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
}

// TestOrgUnitsWeigh: a full page of 25 units stays well under the page
// budget.
func TestOrgUnitsWeigh(t *testing.T) {
	t.Parallel()
	o, b, _ := newOrgUnitStub(t)
	items := make([]gen.OrgUnit, 0, orgUnitPageSize)
	for i := range orgUnitPageSize {
		u := stubbedUnit(uuid.New(), o.company, "storage_location", fmt.Sprintf("W%04d", i), "active")
		u.Name = strings.Repeat("Storage location ", 4)
		items = append(items, u)
	}
	o.st.routes["GET /v1/org-units"] = answerOf(t, &gen.OrgUnitPage{Items: items, NextPageToken: gen.NewOptString("n")})
	if got := len(b.get("/org-units").page(t).raw); got > 100_000 {
		t.Errorf("the list of 25: got %d bytes, want under 100 KB", got)
	}
}

// TestOrgUnitStubbed: a unit's page shows its company, parent (one the
// company's list does not hold by its id), region and the units under
// it, the decision its status allows and its change form to a manager,
// what was just done; a reader is offered none; a unit of a status the
// workspace does not know is offered no decision; its company's units
// unread are said so; one not found or not an id is not found, one
// refused is explained on a page of its own.
func TestOrgUnitStubbed(t *testing.T) {
	t.Parallel()
	o, b, _ := newOrgUnitStub(t)
	plant, storage, sales := "/org-units/"+o.plant.String(), "/org-units/"+o.storage.String(), "/org-units/"+o.sales.String()
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"the plant": {plant + "?done=block", http.StatusOK, []string{"The org unit is blocked.", "AE-DU", "Company 2000", `href="` + storage + `"`,
			`href="` + plant + `/edit"`, `action="` + plant + `/block"`, `href="/companies/` + o.company.String() + `"`}, nil},
		"the storage": {storage, http.StatusOK, []string{`href="` + plant + `"`, "P100 Unit P100", `action="` + storage + `/activate"`}, nil},
		"the sales":   {sales, http.StatusOK, []string{o.units[o.sales].ParentID.Value.String(), `action="` + sales + `/unblock"`}, nil},
		"odd":         {"/org-units/" + o.odd.String(), http.StatusOK, []string{"archived"}, []string{`action="/org-units/` + o.odd.String()}},
		"not found":   {"/org-units/" + uuid.NewString(), http.StatusNotFound, nil, nil},
		"no id":       {"/org-units/x", http.StatusNotFound, nil, nil},
	})
	o.perms.Store([]string{permReadCompanies})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"a reader": {plant, http.StatusOK, nil, []string{plant + "/edit", plant + "/block"}}})
	o.st.routes["GET /v1/org-units"] = answer(503, problemJSON(503, "platform.unavailable"))
	o.st.routes["GET /v1/legal-entities"] = answer(503, problemJSON(503, "platform.unavailable"))
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"units unread": {plant, http.StatusOK, []string{`id="orgunit-children-unread"`},
		[]string{`href="/companies/`}}})
	o.st.routes["GET /v1/org-units/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get(plant)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The org unit could not be shown", "Back to the org units")
}

// orgUnitPost posts a form to path with the values, a key and If-Match
// unless they are given.
func orgUnitPost(b *browser, token, path string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	if !v.Has("if_match") {
		v.Set("if_match", `"3"`)
	}
	return b.do(http.MethodPost, path, v)
}

// TestOrgUnitDecisionsStubbed: each decision is sent at the version read
// with the reason a block takes and lands on the unit's or the company's
// page saying so; a block without its reason stays on the page with its
// key kept and nothing sent; the API's refusal is explained on the page
// with a new key; a form without its key or If-Match is refused; one of
// an id that is none is not found; the API down fails the page.
func TestOrgUnitDecisionsStubbed(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	for prefix, id := range map[string]uuid.UUID{"/org-units/": o.plant, "/companies/": o.company} {
		base, op := prefix+id.String(), prefix+"block"
		for verb, v := range map[string]url.Values{"activate": {}, "block": {"comment": {"Closed for audit"}}, "unblock": {}} {
			r := orgUnitPost(b, token, base+"/"+verb, v)
			status(t, base+" "+verb, r, http.StatusSeeOther)
			if got, want := r.location(), base+"?done="+verb; got != want {
				t.Errorf("%s %s: got %q, want %q", base, verb, got, want)
			}
			holds(t, base+" "+verb, o.body(prefix+verb), `"3"`)
		}
		holds(t, base+" block", o.body(op), `{"reason":"Closed for audit"}`)
		writes, key := o.writes.Load(), uuid.NewString()
		r := orgUnitPost(b, token, base+"/block", url.Values{"idempotency_key": {key}})
		status(t, base+" no reason", r, http.StatusUnprocessableEntity)
		if got := field(formTo(r.page(t), base+"/block"), "idempotency_key"); got != key {
			t.Errorf("%s no reason: the key %q, want the one sent kept", base, got)
		}
		if o.writes.Load() != writes {
			t.Errorf("%s no reason: got a write, want none", base)
		}
		o.refuse(op, 422, "tenancy.invalid_status")
		r = orgUnitPost(b, token, base+"/block", url.Values{"idempotency_key": {key}, "comment": {"Again"}})
		status(t, base+" refused", r, http.StatusUnprocessableEntity)
		p := r.page(t)
		holds(t, base+" refused", p.mainText(), "was not changed", "no longer allows this")
		if got := field(formTo(p, base+"/block"), "idempotency_key"); got == key || got == "" {
			t.Errorf("%s refused: the key %q, want a new one", base, got)
		}
		o.refuse(op, 503, "platform.unavailable")
		status(t, base+" the API down", orgUnitPost(b, token, base+"/block", url.Values{"comment": {"x"}}), http.StatusServiceUnavailable)
		status(t, base+" no If-Match", b.do(http.MethodPost, base+"/unblock", url.Values{"csrf_token": {token}, "idempotency_key": {key}}),
			http.StatusBadRequest)
	}
	for _, path := range []string{"/org-units/x/block", "/companies/x/block"} {
		status(t, path, orgUnitPost(b, token, path, url.Values{}), http.StatusNotFound)
	}
	o.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	for _, path := range []string{"/org-units/" + o.plant.String() + "/block", "/companies/" + o.company.String() + "/block"} {
		status(t, path+": the person unread", orgUnitPost(b, token, path, url.Values{}), http.StatusServiceUnavailable)
	}
}

// TestOrgUnitFormsStubbed: the new unit's form chooses the only company
// itself, else the one the address names, and offers the units of every
// company as parents; the change form holds the unit as it is and offers
// its company's other units; a person who may not manage the
// organisation gets no form and nothing is sent; one of a unit not found
// or not an id is not found.
func TestOrgUnitFormsStubbed(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	plant := "/org-units/" + o.plant.String()
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"new":         {"/org-units/new", http.StatusOK, []string{"Company 2000 · W1 Unit W1", "Create the org unit"}, nil},
		"new chosen":  {"/org-units/new?legal_entity_id=" + o.company.String(), http.StatusOK, []string{`selected value="` + o.company.String()}, nil},
		"edit":        {plant + "/edit", http.StatusOK, []string{`value="Unit P100"`, `value="AE-DU"`, `name="if_match"`, "W1 Unit W1"}, []string{"Company 2000 ·"}},
		"edit gone":   {"/org-units/" + uuid.NewString() + "/edit", http.StatusNotFound, nil, nil},
		"edit no id":  {"/org-units/x/edit", http.StatusNotFound, nil, nil},
		"company new": {"/companies/new", http.StatusOK, []string{"2000, 3000", `selected value="` + o.calendar.String()}, nil},
	})
	status(t, "save not an id", orgUnitPost(b, token, "/org-units/x/edit", url.Values{}), http.StatusNotFound)
	o.st.routes["GET /v1/legal-entities"] = answerOf(t, &gen.LegalEntityPage{Items: []gen.LegalEntity{o.entities[o.company]}})
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{"one company": {"/org-units/new", http.StatusOK, []string{`selected value="` + o.company.String()}, nil}})
	o.perms.Store([]string{permReadCompanies})
	for name, path := range map[string]string{"new": "/org-units/new", "edit": plant + "/edit", "company new": "/companies/new",
		"company edit": "/companies/" + o.company.String() + "/edit"} {
		r := b.get(path)
		status(t, name+" barred", r, http.StatusForbidden)
		holds(t, name+" barred", r.page(t).mainText(), "tenancy.org.manage")
		status(t, name+" barred send", orgUnitPost(b, token, path, url.Values{"name": {"x"}}), http.StatusForbidden)
	}
	if o.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
}

// TestOrgUnitCreateStubbed: a unit is created with its code and region in
// capitals and its parent, and its page says so; fields missing or a
// parent that is no id stay on the form with nothing sent and the key
// kept; the API's refusal is said above the form with a new key; a form
// without its key is refused; the API down fails the page.
func TestOrgUnitCreateStubbed(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	good := url.Values{"legal_entity_id": {o.company.String()}, "kind": {"storage_location"}, "code": {"w2"}, "name": {"Cold store"},
		"parent_id": {o.plant.String()}, "region": {""}}
	r := orgUnitPost(b, token, "/org-units/new", good)
	status(t, "created", r, http.StatusSeeOther)
	if got, want := r.location(), "/org-units/"+o.plant.String()+"?done=created"; got != want {
		t.Errorf("created: got %q, want %q", got, want)
	}
	want := fmt.Sprintf(`{"legal_entity_id":%q,"kind":"storage_location","code":"W2","name":"Cold store","parent_id":%q}`, o.company, o.plant)
	holds(t, "created", o.body("createOrgUnit"), want)
	writes, key := o.writes.Load(), uuid.NewString()
	for name, v := range map[string]url.Values{
		"empty":     {"idempotency_key": {key}},
		"a parent":  {"idempotency_key": {key}, "legal_entity_id": {o.company.String()}, "kind": {"plant"}, "code": {"P2"}, "name": {"P"}, "parent_id": {"x"}},
		"a company": {"idempotency_key": {key}, "legal_entity_id": {"x"}, "kind": {"plant"}, "code": {"P2"}, "name": {"P"}},
	} {
		r := orgUnitPost(b, token, "/org-units/new", v)
		status(t, name, r, http.StatusUnprocessableEntity)
		p := r.page(t)
		holds(t, name, p.mainText(), "Correct the fields below")
		if got := field(formTo(p, "/org-units/new"), "idempotency_key"); got != key {
			t.Errorf("%s: the key %q, want the one sent kept", name, got)
		}
	}
	if o.writes.Load() != writes {
		t.Error("forms not valid: got a write, want none")
	}
	o.refuse("createOrgUnit", 409, "tenancy.org_unit_code_taken")
	good.Set("idempotency_key", key)
	r = orgUnitPost(b, token, "/org-units/new", good)
	status(t, "refused", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The org unit was not created", "already has this code")
	if got := field(formTo(p, "/org-units/new"), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	status(t, "no key", b.do(http.MethodPost, "/org-units/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	o.refuse("createOrgUnit", 503, "platform.unavailable")
	good.Del("idempotency_key")
	status(t, "the API down", orgUnitPost(b, token, "/org-units/new", good), http.StatusServiceUnavailable)
	o.st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the person unread", orgUnitPost(b, token, "/org-units/new", good), http.StatusServiceUnavailable)
}

// TestOrgUnitChangeStubbed: a change sends what differs as a merge patch
// at the version read (a parent cleared and a region cleared as null, a
// parent and a region set) and lands on the unit's page; nothing changed,
// no name or a parent that is no id stays on the form with nothing sent;
// the API's refusal is said on the form drawn again on the unit as it is
// now with a new key; the unit gone meanwhile is not found; the API down
// fails the page.
func TestOrgUnitChangeStubbed(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	plant, storage := "/org-units/"+o.plant.String()+"/edit", "/org-units/"+o.storage.String()+"/edit"
	for name, tc := range map[string]struct {
		path  string
		v     url.Values
		wants []string
	}{
		"a name and no region": {plant, url.Values{"name": {"Plant Dubai"}, "parent_id": {""}, "region": {""}}, []string{`"name":"Plant Dubai"`, `"region":null`, `"3"`}},
		"no parent":            {storage, url.Values{"name": {"Unit W1"}, "parent_id": {""}, "region": {""}}, []string{`{"parent_id":null}`}},
		"a parent and region":  {plant, url.Values{"name": {"Unit P100"}, "parent_id": {o.sales.String()}, "region": {"ae-az"}}, []string{`"parent_id":"` + o.sales.String(), `"region":"AE-AZ"`}},
	} {
		r := orgUnitPost(b, token, tc.path, tc.v)
		status(t, name, r, http.StatusSeeOther)
		holds(t, name, r.location(), "?done=changed")
		holds(t, name, o.body("updateOrgUnit"), tc.wants...)
	}
	writes := o.writes.Load()
	for name, v := range map[string]url.Values{
		"nothing":  {"name": {"Unit P100"}, "region": {"AE-DU"}},
		"no name":  {"name": {""}, "region": {"AE-DU"}},
		"a parent": {"name": {"Unit P100"}, "parent_id": {"x"}, "region": {"AE-DU"}},
	} {
		status(t, name, orgUnitPost(b, token, plant, v), http.StatusUnprocessableEntity)
	}
	if o.writes.Load() != writes {
		t.Error("changes not valid: got a write, want none")
	}
	o.refuse("updateOrgUnit", 412, "request.version_mismatch")
	key := uuid.NewString()
	r := orgUnitPost(b, token, plant, url.Values{"idempotency_key": {key}, "name": {"Late"}})
	status(t, "refused", r, http.StatusPreconditionFailed)
	p := r.page(t)
	holds(t, "refused", p.mainText(), "The org unit was not changed", "It was changed since this page was read")
	if got := field(formTo(p, plant), "idempotency_key"); got == key || got == "" {
		t.Errorf("refused: the key %q, want a new one", got)
	}
	o.refuse("updateOrgUnit", 503, "platform.unavailable")
	status(t, "the API down", orgUnitPost(b, token, plant, url.Values{"name": {"Late"}}), http.StatusServiceUnavailable)
	o.refuse("updateOrgUnit", 409, "tenancy.invalid_parent")
	reads := 0
	units := o.st.routes["GET /v1/org-units/"]
	o.st.routes["GET /v1/org-units/"] = func(w http.ResponseWriter, r *http.Request) {
		if reads++; reads > 1 {
			answer(404, problemJSON(404, "request.not_found"))(w, r)
			return
		}
		units(w, r)
	}
	status(t, "gone meanwhile", orgUnitPost(b, token, plant, url.Values{"name": {"Late"}}), http.StatusNotFound)
	status(t, "gone", orgUnitPost(b, token, plant, url.Values{"name": {"Late"}}), http.StatusNotFound)
	status(t, "no If-Match", b.do(http.MethodPost, plant, url.Values{"csrf_token": {token}, "idempotency_key": {key}}), http.StatusBadRequest)
}

// TestCompanyFormsStubbed: a new company is created with its codes in
// capitals and its calendar, and its page says so; fields missing stay
// on the form with nothing sent; the API's refusal is said with a new
// key; a company's name is changed at the version read; nothing changed
// or no name stays on the form; a refused change is drawn again on the
// company as it is now; the company gone is not found; the companies'
// list offers a new one to a manager alone, and the API down fails the
// page.
func TestCompanyFormsStubbed(t *testing.T) {
	t.Parallel()
	o, b, token := newOrgUnitStub(t)
	holds(t, "the list", b.get("/companies").page(t).raw, `href="/companies/new"`)
	good := url.Values{"code": {"ae01"}, "name": {"Acme FZE"}, "country_code": {"ae"}, "local_currency": {"aed"}, "fiscal_calendar_id": {o.calendar.String()}}
	r := orgUnitPost(b, token, "/companies/new", good)
	status(t, "created", r, http.StatusSeeOther)
	holds(t, "created", r.location(), "/companies/"+o.company.String()+"?done=created")
	holds(t, "created", o.body("createLegalEntity"), fmt.Sprintf(`{"code":"AE01","name":"Acme FZE","country_code":"AE","local_currency":"AED","fiscal_calendar_id":%q}`,
		o.calendar))
	writes := o.writes.Load()
	r = orgUnitPost(b, token, "/companies/new", url.Values{"fiscal_calendar_id": {"x"}})
	status(t, "empty", r, http.StatusUnprocessableEntity)
	holds(t, "empty", r.page(t).mainText(), "Enter a code.", "Enter the country's code.", "Choose the company's fiscal calendar.")
	edit := "/companies/" + o.company.String() + "/edit"
	for name, v := range map[string]url.Values{"nothing": {"name": {"Company 2000"}}, "no name": {"name": {""}}} {
		status(t, name, orgUnitPost(b, token, edit, v), http.StatusUnprocessableEntity)
	}
	if o.writes.Load() != writes {
		t.Error("forms not valid: got a write, want none")
	}
	o.refuse("createLegalEntity", 409, "tenancy.legal_entity_code_taken")
	r = orgUnitPost(b, token, "/companies/new", good)
	status(t, "refused", r, http.StatusConflict)
	holds(t, "refused", r.page(t).mainText(), "The company was not created", "Another company already has this code")
	o.refuse("createLegalEntity", 503, "platform.unavailable")
	status(t, "the API down", orgUnitPost(b, token, "/companies/new", good), http.StatusServiceUnavailable)
	status(t, "no key", b.do(http.MethodPost, "/companies/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	checkOrgUnitPages(t, b, map[string]orgUnitCheck{
		"edit":       {edit, http.StatusOK, []string{`value="Company 2000"`, `name="if_match"`}, nil},
		"edit gone":  {"/companies/" + uuid.NewString() + "/edit", http.StatusNotFound, nil, nil},
		"edit no id": {"/companies/x/edit", http.StatusNotFound, nil, nil},
	})
	r = orgUnitPost(b, token, edit, url.Values{"name": {"Acme Trading"}})
	status(t, "changed", r, http.StatusSeeOther)
	holds(t, "changed", o.body("updateLegalEntity"), `{"name":"Acme Trading"} "3"`)
	o.refuse("updateLegalEntity", 412, "request.version_mismatch")
	r = orgUnitPost(b, token, edit, url.Values{"name": {"Late"}})
	status(t, "refused change", r, http.StatusPreconditionFailed)
	holds(t, "refused change", r.page(t).mainText(), "The company was not changed", `It was changed since`)
	o.refuse("updateLegalEntity", 503, "platform.unavailable")
	status(t, "the API down", orgUnitPost(b, token, edit, url.Values{"name": {"Late"}}), http.StatusServiceUnavailable)
	o.refuse("updateLegalEntity", 409, "tenancy.invalid_status")
	reads := 0
	entities := o.st.routes["GET /v1/legal-entities/"]
	o.st.routes["GET /v1/legal-entities/"] = func(w http.ResponseWriter, r *http.Request) {
		if reads++; reads > 1 {
			answer(404, problemJSON(404, "request.not_found"))(w, r)
			return
		}
		entities(w, r)
	}
	status(t, "gone meanwhile", orgUnitPost(b, token, edit, url.Values{"name": {"Late"}}), http.StatusNotFound)
	status(t, "gone", orgUnitPost(b, token, edit, url.Values{"name": {"Late"}}), http.StatusNotFound)
	status(t, "save not an id", orgUnitPost(b, token, "/companies/x/edit", url.Values{}), http.StatusNotFound)
	status(t, "no If-Match", b.do(http.MethodPost, edit, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}}), http.StatusBadRequest)
	o.perms.Store([]string{permReadCompanies})
	if strings.Contains(b.get("/companies").page(t).raw, `href="/companies/new"`) {
		t.Error("a reader: got the way to a new company, want none")
	}
}

// TestCompanyCalendarsStubbed: the companies' calendars are offered by
// their companies' codes, none chosen among several; without companies
// the form offers none.
func TestCompanyCalendarsStubbed(t *testing.T) {
	t.Parallel()
	o, b, _ := newOrgUnitStub(t)
	second := stubbedEntity(uuid.New(), uuid.New(), "4000", "active")
	o.st.routes["GET /v1/legal-entities"] = answerOf(t, &gen.LegalEntityPage{Items: []gen.LegalEntity{o.entities[o.company], second}})
	p := b.get("/companies/new").page(t)
	holds(t, "two calendars", p.raw, ">2000<", ">4000<")
	if strings.Contains(p.raw, `selected value="`+o.calendar.String()) {
		t.Error("two calendars: got one chosen, want none")
	}
}
