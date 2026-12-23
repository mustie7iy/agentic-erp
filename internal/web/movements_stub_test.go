package web

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// movementStub is a tenant of one company with plants P100 and P200 and
// their storage locations P100S and P200S, a plant DUP in two companies,
// the material MA1 kept in EA and the cost center CC100; it records the
// last query of each list it answers and the last write's path, headers
// and body.
type movementStub struct {
	company, plant, location, other, otherLocation, material, center uuid.UUID
	mu                                                               sync.Mutex
	asked                                                            map[string]url.Values
	sent                                                             string
	keyed                                                            map[string]string // each write by its idempotency key
	routes                                                           map[string]http.HandlerFunc
}

// movementPerms are every permission the lane's pages use.
var movementPerms = []string{permReadStock, permReadCompanies, permReadMaterials, permReadCenters, permReadEntries, permReadReceipts, permMovementPost,
	permReadAudit}

// movementDocJSON is a material document of the movement type in the
// stub's company: one line of 2 EA of MA1 at P100S, issued (change: what
// a case changes of it).
func movementDocJSON(t *testing.T, id uuid.UUID, movementType string, change func(*gen.MaterialDocument)) string {
	t.Helper()
	at := time.Date(2026, 3, 5, 10, 0, 0, 0, time.UTC)
	d := gen.MaterialDocument{ID: id, Number: "4900000001", LegalEntityID: uuid.New(), CompanyCode: "2000", FiscalYear: 2026, MovementType: movementType,
		MovementTypeName: "Some movement", PostingDate: at, CreatedAt: at, CreatedBy: uuid.New(),
		Lines: []gen.MaterialDocumentLine{{LineNo: 1, ItemNo: 1, MaterialID: uuid.New(), MaterialNumber: "MA1", MaterialDescription: "Bracket",
			PlantID: uuid.New(), PlantCode: "P100", PlantName: "Toronto", StorageLocationID: uuid.New(), StorageLocationCode: "P100S",
			StorageLocationName: "Main store", Quantity: gen.Quantity{Value: "-2", Unit: "EA"}, EntryQuantity: gen.Quantity{Value: "2", Unit: "EA"},
			StockType: "unrestricted"}}}
	if change != nil {
		change(&d)
	}
	b, err := json.Marshal(&d)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// newMovementStub is the stub for a person holding the permissions.
func newMovementStub(t *testing.T, permissions ...string) *movementStub {
	t.Helper()
	o := &movementStub{company: uuid.New(), plant: uuid.New(), location: uuid.New(), other: uuid.New(), otherLocation: uuid.New(), material: uuid.New(),
		center: uuid.New(), asked: map[string]url.Values{}, keyed: map[string]string{}}
	unit := func(id uuid.UUID, company uuid.UUID, kind, code string, parent uuid.UUID) string {
		s := strings.TrimSuffix(orderEntryUnitJSON(id, company, kind, code), "}")
		if parent != uuid.Nil {
			s += fmt.Sprintf(`,"parent_id":%q`, parent)
		}
		return s + "}"
	}
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	o.routes = map[string]http.HandlerFunc{
		"GET /v1/me": answer(200, meJSON(permissions...)),
		"GET /v1/org-units": answer(200, `{"items":[`+strings.Join([]string{unit(o.plant, o.company, "plant", "P100", uuid.Nil),
			unit(o.location, o.company, "storage_location", "P100S", o.plant), unit(o.other, o.company, "plant", "P200", uuid.Nil),
			unit(o.otherLocation, o.company, "storage_location", "P200S", o.other), unit(uuid.New(), o.company, "plant", "DUP", uuid.Nil),
			unit(uuid.New(), uuid.New(), "plant", "DUP", uuid.Nil), unit(uuid.New(), o.company, "purchasing_org", "PO1", uuid.Nil)}, ",")+`]}`),
		"GET /v1/materials": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("number") == "MA9" {
				answer(200, `{"items":[]}`)(w, r)
				return
			}
			answerOf(t, &gen.MaterialPage{Items: []gen.Material{{ID: o.material, Version: 1, CreatedAt: at, CreatedBy: uuid.New(), UpdatedAt: at,
				Number: "MA1", LegalEntityID: o.company, CompanyCode: "2000", Description: "Bracket", DescriptionLanguage: "en", DefaultLanguage: "en",
				Descriptions: []gen.MaterialDescription{}, BaseUnit: "EA", BaseUnitName: "Each", MaterialType: "trading_good", MaterialGroup: "B",
				Status: "active", Plants: []gen.MaterialPlant{}, AlternativeUnits: []gen.MaterialUnit{}}}})(w, r)
		},
		"GET /v1/units-of-measure": answer(200, `{"items":[{"code":"EA","name":"Each","standard":true,"retired":false},{"code":"OLD","name":"Old","standard":false,"retired":true}]}`),
		"GET /v1/cost-centers": answer(200, fmt.Sprintf(`{"items":[{%s,"legal_entity_id":%q,"code":"CC100","name":"Store","responsible":"Avery",
			"status":"active","periods":[]}]}`, masterAuditJSON(o.center), o.company)),
		"GET /v1/principal-names": answer(200, `{"items":[]}`),
	}
	return o
}

// stack is the workspace in front of the stub, each list's query and
// each write recorded; a route's answer changed later (set) is the one
// it gives.
func (o *movementStub) stack(t *testing.T) (*stack, *browser, string) {
	t.Helper()
	st := &stubbed{routes: map[string]http.HandlerFunc{}}
	for k := range o.routes {
		st.routes[k] = func(w http.ResponseWriter, r *http.Request) {
			o.mu.Lock()
			o.asked[r.URL.Path] = r.URL.Query()
			if r.Method == http.MethodPost {
				body, _ := io.ReadAll(r.Body) // a test's own stub
				o.sent = r.URL.Path + " " + r.Header.Get("If-Match") + " " + r.Header.Get("Idempotency-Key") + " " + string(body)
				o.keyed[r.Header.Get("Idempotency-Key")] = o.sent
			}
			h := o.routes[k]
			o.mu.Unlock()
			h(w, r)
		}
	}
	return stubStack(t, st)
}

// set changes the answer of a route the stack was made with.
func (o *movementStub) set(route string, h http.HandlerFunc) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.routes[route] = h
}

// query is the last query the list at path was asked with.
func (o *movementStub) query(path string) url.Values {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.asked[path]
}

// writtenWith is the write sent with the idempotency key.
func (o *movementStub) writtenWith(key string) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.keyed[key]
}

// written is the last write sent.
func (o *movementStub) written() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.sent
}

// TestMovementsStubbed: the material documents' list from a stub behind
// the real sign-in: a page filtered by material, plant, type and reason
// with its next page, an initial entry, a transfer of two materials and
// a type the workspace does not know; filters that are not valid, a
// material not known or not looked up, the list refused or unavailable.
func TestMovementsStubbed(t *testing.T) {
	t.Parallel()
	o := newMovementStub(t, movementPerms...)
	transfer := movementDocJSON(t, uuid.New(), "311", func(d *gen.MaterialDocument) {
		in := d.Lines[0]
		in.LineNo, in.MaterialID, in.Quantity = 2, uuid.New(), gen.Quantity{Value: "2", Unit: "EA"}
		d.Lines, d.ReversedByID = append(d.Lines, in), gen.NewOptUUID(uuid.New())
	})
	odd := movementDocJSON(t, uuid.New(), "999", func(d *gen.MaterialDocument) { d.Lines, d.HeaderText = nil, gen.NewOptString("Odd one") })
	first := uuid.New()
	o.routes["GET /v1/material-documents"] = answer(200, `{"items":[`+movementDocJSON(t, first, "561", nil)+`,`+transfer+`,`+odd+`],"next_page_token":"t2"}`)
	_, b, _ := o.stack(t)
	q := url.Values{"material": {"MA1"}, "plant_id": {o.plant.String()}, "type": {"561"}, "reason": {" r1 "}}
	r := b.get(ui.MovementsPath + "?" + q.Encode() + "&page=t1")
	status(t, "the list", r, http.StatusOK)
	l := r.page(t)
	holds(t, "the list", l.mainText(), "Stock movements", "Post a movement", "4900000001 Initial entry of stock (561) 2026-03-05 2000 MA1 P100 P100S 2 EA",
		"Transfer between storage locations (311)", "2 materials", "Reversed", "999 Some movement", "Odd one")
	asked := o.query("/v1/material-documents")
	for name, want := range map[string]string{"material_id": o.material.String(), "plant_id": o.plant.String(), "movement_type": "561",
		"reason_code": "R1", "page_token": "t1", "page_size": "25"} {
		if got := asked.Get(name); got != want {
			t.Errorf("listMaterialDocuments %s: got %q, want %q", name, got, want)
		}
	}
	q.Set("page", "t2")
	if want := ui.MovementsPath + "?" + q.Encode(); nextPageOf(l, 0) != want {
		t.Errorf("next page: got %q, want %q", nextPageOf(l, 0), want)
	}
	if !linked(l, movementPath(first)) || !linked(l, ui.NewMovementPath) {
		t.Error("the list: got no link to a document or to the form, want both")
	}
	status(t, "every document", b.get(ui.MovementsPath), http.StatusOK)
	if got := o.query("/v1/material-documents"); got.Has("material_id") || got.Has("page_token") || got.Has("plant_id") || got.Has("movement_type") {
		t.Errorf("listMaterialDocuments without filters: got %v, want none sent", got)
	}

	for name, tc := range map[string]struct {
		perms  []string
		path   string
		route  string
		answer http.HandlerFunc
		status int
		says   string
	}{
		"a plant that is no id":     {movementPerms, "?plant_id=x", "", nil, 400, "A filter in the address is not valid."},
		"a type too long":           {movementPerms, "?type=5611", "", nil, 400, "A filter in the address is not valid."},
		"a reason too long":         {movementPerms, "?reason=ABCDEFGHIJK", "", nil, 400, "A filter in the address is not valid."},
		"a material not known":      {movementPerms, "?material=MA9", "", nil, 422, "No material has this number."},
		"a material not looked up":  {movementPerms, "?material=MA1", "GET /v1/materials", answer(503, problemJSON(503, "platform.unavailable")), 422, "could not be looked up"},
		"materials not permitted":   {[]string{permReadStock}, "?material=MA1", "", nil, 422, "You may not look this up"},
		"the plants unread":         {movementPerms, "", "GET /v1/org-units", answer(403, problemJSON(403, "identity.permission_missing")), 200, "No stock movements"},
		"the list refused":          {movementPerms, "", "GET /v1/material-documents", answer(403, problemJSON(403, "identity.permission_missing")), 403, "The stock movements could not be shown"},
		"the list unavailable":      {movementPerms, "", "GET /v1/material-documents", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"who am I, unavailable":     {movementPerms, "", "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), 503, ""},
		"may read, may not post it": {[]string{permReadStock}, "", "", nil, 200, "No stock movements"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementStub(t, tc.perms...)
			o.routes["GET /v1/material-documents"] = answer(200, `{"items":[]}`)
			if tc.route != "" {
				o.routes[tc.route] = tc.answer
			}
			_, b, _ := o.stack(t)
			r := b.get(ui.MovementsPath + tc.path)
			status(t, name, r, tc.status)
			if tc.says == "" {
				return
			}
			got := r.page(t).mainText()
			holds(t, name, got, tc.says)
			if tc.status == 200 && len(tc.perms) == 1 && linked(r.page(t), ui.NewMovementPath) {
				t.Errorf("%s: got the way to the form, want none", name)
			}
		})
	}
}

// TestMovementStubbed: a document's page from a stub: a scrapping with
// everything, its reversal offered at its version; a goods receipt's
// document linked to its receipt; a reversal and a document reversed,
// which offer none; what a person who may only read stock is shown; a
// document without its version; not found, refused or unavailable.
func TestMovementStubbed(t *testing.T) {
	t.Parallel()
	id, entry, material := uuid.New(), uuid.New(), uuid.New()
	scrapped := movementDocJSON(t, id, "551", func(d *gen.MaterialDocument) {
		d.HeaderText, d.JournalEntryID, d.JournalEntryNumber, d.JournalEntryYear = gen.NewOptString("Broken"), gen.NewOptUUID(entry),
			gen.NewOptString("100000009"), gen.NewOptInt32(2026)
		l := &d.Lines[0]
		l.MaterialID, l.CostCenterID, l.CostCenterCode, l.BatchID, l.BatchNumber = material, gen.NewOptUUID(uuid.New()), gen.NewOptString("CC100"),
			gen.NewOptUUID(uuid.New()), gen.NewOptString("L1")
		l.ReasonCode, l.ReasonDescription, l.Amount, l.PriceDifference = gen.NewOptString("0010"), gen.NewOptString("Damaged"),
			gen.NewOptMoney(eur("-5.00")), gen.NewOptMoney(eur("0.00"))
		l.InTransit, l.StockType = true, "consignment"
	})
	o := newMovementStub(t, movementPerms...)
	o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, scrapped)
	_, b, _ := o.stack(t)
	r := b.get(movementPath(id) + "?done=posted")
	status(t, "a scrapping", r, http.StatusOK)
	p := r.page(t)
	holds(t, "a scrapping", p.mainText(), "Material document 4900000001", "Scrapping (551)", "The movement is posted.", "Company 2000",
		"Posting date 2026-03-05", "Fiscal year 2026", "Text Broken", "Journal entry 100000009", "Show the journal entry it posted",
		"MA1 Bracket (2) EA 2 EA (5.00) EUR 0.00 EUR consignment In transit P100 Toronto P100S Main store CC100 L1 0010 Damaged", "Reverse this document")
	for name, href := range map[string]string{"the entry": entryPath(entry), "the material": ui.MaterialPath(material.String()), "the audit": auditOf(id)} {
		if !linked(p, href) {
			t.Errorf("%s: got no link to %s", name, href)
		}
	}
	form := formTo(p, movementPath(id)+"/reverse")
	if form == nil || field(form, "if_match") != `"m1"` || field(form, "idempotency_key") == "" {
		t.Errorf("the reversal's form: got %v, want it with the document's version and a key", form)
	}
	status(t, "a document that is no id", b.get(ui.MovementPath("x")), http.StatusNotFound)

	original, reversal := uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		perms  []string
		doc    string
		status int
		says   []string
		not    []string
	}{
		"a goods receipt's": {movementPerms, movementDocJSON(t, id, "101", func(d *gen.MaterialDocument) { d.Reference = gen.NewOptString("5000000077") }),
			200, []string{"Goods receipt (101)", "Posted for 5000000077", "Show the goods receipt"}, []string{"Reverse this document"}},
		"a reversal": {movementPerms, movementDocJSON(t, id, "552", func(d *gen.MaterialDocument) {
			d.ReversalOfID, d.ReversalOfNumber = gen.NewOptUUID(original), gen.NewOptString("4900000000")
			d.ReasonCode, d.ReasonDescription = gen.NewOptString("0020"), gen.NewOptString("Wrong count")
		}), 200, []string{"Reversal of a scrapping (552)", "Reverses 4900000000", "Reason for the reversal 0020 Wrong count",
			"Show the document this one reverses"}, []string{"Reverse this document"}},
		"reversed": {movementPerms, movementDocJSON(t, id, "551", func(d *gen.MaterialDocument) {
			d.ReversedByID, d.ReversedByNumber = gen.NewOptUUID(reversal), gen.NewOptString("4900000002")
		}), 200, []string{"Reversed by 4900000002", "Show the document that reversed it"}, []string{"Reverse this document"}},
		"may only read stock": {[]string{permReadStock}, scrapped, 200, []string{"Scrapping (551)"},
			[]string{"Reverse this document", "Show the journal entry", "Audit"}},
		"a type the workspace does not know": {movementPerms, movementDocJSON(t, id, "999", nil), 200, []string{"999 Some movement"}, []string{"Reverse this document"}},
		"refused":                            {movementPerms, "", 403, []string{"The material document could not be shown", "You do not have the permission this needs."}, nil},
		"not found":                          {movementPerms, "404", 404, nil, nil},
		"unavailable":                        {movementPerms, "503", 503, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementStub(t, tc.perms...)
			switch tc.doc {
			case "":
				o.routes["GET /v1/material-documents/"] = answer(403, problemJSON(403, "identity.permission_missing"))
			case "404":
				o.routes["GET /v1/material-documents/"] = answer(404, problemJSON(404, "request.not_found"))
			case "503":
				o.routes["GET /v1/material-documents/"] = answer(503, problemJSON(503, "platform.unavailable"))
			default:
				o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, tc.doc)
			}
			_, b, _ := o.stack(t)
			r := b.get(movementPath(id))
			status(t, name, r, tc.status)
			if tc.says == nil {
				return
			}
			got := r.page(t).mainText()
			holds(t, name, got, tc.says...)
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("%s: got %q on the page, want it without", name, not)
				}
			}
		})
	}
	o.set("GET /v1/material-documents/", answer(200, scrapped))
	if got := b.get(movementPath(id)).page(t).mainText(); strings.Contains(got, "Reverse this document") {
		t.Error("no version: got the reversal offered, want none without the version to reverse at")
	}
	o.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", b.get(movementPath(id)), http.StatusServiceUnavailable)
}

// TestMovementReverseStubbed: the reversal sent at the version the form
// read with its key and the reason in capitals, or without a body; done,
// the reversal's page; a form that is not the page's; a reason that is
// no code, said before any call; the API's refusals in the page's words
// with the reason kept and a fresh key.
func TestMovementReverseStubbed(t *testing.T) {
	id, made := uuid.New(), uuid.New()
	o := newMovementStub(t, movementPerms...)
	o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, movementDocJSON(t, id, "551", nil))
	o.routes["POST /v1/material-documents/"] = answer(200, movementDocJSON(t, made, "552", nil))
	_, b, token := o.stack(t)
	path, key := movementPath(id)+"/reverse", uuid.NewString()
	form := func(change url.Values) url.Values {
		v := url.Values{"csrf_token": {token}, "idempotency_key": {key}, "if_match": {`"m1"`}, "reason": {" 0010 "}}
		for k, vs := range change {
			v[k] = vs
		}
		return v
	}
	done := b.do(http.MethodPost, path, form(nil))
	if done.status != http.StatusSeeOther || done.location() != movementPath(made)+"?done=reversed" {
		t.Errorf("reversed: got %d to %q, want the reversal's page", done.status, done.location())
	}
	holds(t, "what was sent", o.written(), "/v1/material-documents/"+id.String()+":reverse", `"m1"`, key, `"reason_code":"0010"`)
	b.do(http.MethodPost, path, form(url.Values{"reason": {""}}))
	if strings.Contains(o.written(), "reason_code") {
		t.Errorf("no reason: got %q sent, want no body", o.written())
	}

	status(t, "no key", b.do(http.MethodPost, path, form(url.Values{"idempotency_key": {"x"}})), http.StatusBadRequest)
	status(t, "not the page's form", b.do(http.MethodPost, path, form(url.Values{"if_match": {""}})), http.StatusBadRequest)
	status(t, "a document that is no id", b.do(http.MethodPost, ui.MovementPath("x")+"/reverse", form(nil)), http.StatusNotFound)
	wrong := b.do(http.MethodPost, path, form(url.Values{"reason": {"no such"}}))
	status(t, "a reason that is no code", wrong, http.StatusUnprocessableEntity)
	if got := field(formTo(wrong.page(t), path), "reason"); got != "NO SUCH" {
		t.Errorf("the reason typed: got %q, want it kept", got)
	}

	for name, tc := range map[string]struct {
		status int
		code   string
		says   string
	}{
		"reversed already":       {409, "inventory.already_reversed", "The document is reversed already."},
		"a goods receipt's":      {409, "inventory.reverse_goods_receipt", "reversed from the goods receipt"},
		"the stock gone":         {409, "inventory.insufficient_stock", "Nothing was moved."},
		"another version":        {412, "request.version_mismatch", "send the form again"},
		"a reason required":      {422, "inventory.movement_reason_required", "enter its code"},
		"not permitted":          {403, "identity.permission_missing", "You do not have the permission this needs."},
		"a code the page lacks":  {422, "inventory.new_rule", "Stubbed"},
		"the period not open":    {422, "ledger.period_not_open", "Ask for the period to be opened."},
		"a count's differences:": {409, "inventory.reverse_count", "a new count corrects the stock"},
	} {
		t.Run(name, func(t *testing.T) {
			o.set("POST /v1/material-documents/", answer(tc.status, problemJSON(tc.status, tc.code)))
			r := b.do(http.MethodPost, path, form(nil))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), "The document was not reversed", tc.says, tc.code)
			f := formTo(p, path)
			if got := field(f, "reason"); got != "0010" {
				t.Errorf("the reason after the refusal: got %q, want it kept", got)
			}
			if got := field(f, "idempotency_key"); got == key || got == "" {
				t.Errorf("the form's key after the refusal: got %q, want a fresh one", got)
			}
		})
	}
	o.set("POST /v1/material-documents/", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
	o.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", b.do(http.MethodPost, path, form(nil)), http.StatusServiceUnavailable)
}

// movementTyped is the movement's form as a test sends it: the header's
// fields and the lines, each by the form's field names in their order.
func movementSent(token, kind string, header map[string]string, lines ...[5]string) url.Values {
	v := url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()}, "type": {kind}}
	for k, val := range header {
		v.Set(k, val)
	}
	for _, l := range lines {
		for i, name := range movementLineFields {
			v.Add(name, l[i])
		}
	}
	return v
}

// TestMovementFormStubbed: the form from a stub: the types offered while
// none is chosen, one the form does not post said so, a barred person
// refused with nothing read; an issue's form with its suggestions; a line
// added; an issue, a transfer between plants and one between storage
// locations sent with their codes looked up and the unit defaulted;
// everything wrong said before any call; the API's refusals in the form's
// words with what was typed kept.
func TestMovementFormStubbed(t *testing.T) {
	t.Parallel()
	o := newMovementStub(t, movementPerms...)
	made := uuid.New()
	o.routes["POST /v1/material-documents"] = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/v1/material-documents/"+made.String())
		answer(201, movementDocJSON(t, made, "201", nil))(w, r)
	}
	_, b, token := o.stack(t)

	choose := b.get(ui.NewMovementPath)
	status(t, "no type", choose, http.StatusOK)
	cp := choose.page(t)
	holds(t, "no type", cp.mainText(), "Receipts without a purchase order", "Initial entry of stock (561)", "Unrestricted to blocked (344)")
	if !linked(cp, ui.NewMovementFor("344")) {
		t.Error("no type: got no link to a type's form, want one for each")
	}
	scrap := b.get(ui.NewMovementFor("555"))
	status(t, "a scrapping from blocked stock's form", scrap, http.StatusOK)
	holds(t, "a scrapping from blocked stock's form", scrap.page(t).mainText(), "(555)", "Cost center")
	unknown := b.get(ui.NewMovementFor("101"))
	status(t, "a goods receipt's type", unknown, http.StatusBadRequest)
	holds(t, "a goods receipt's type", unknown.page(t).mainText(), "This movement type is not posted here")

	form := b.get(ui.NewMovementFor("201"))
	status(t, "an issue's form", form, http.StatusOK)
	fp := form.page(t)
	holds(t, "an issue's form", fp.mainText(), "Issue to a cost center (201)", "Cost center", "Post the movement", "Line 3")
	if got := o.query("/v1/cost-centers"); got.Get("status") != "active" {
		t.Errorf("the cost centers suggested: got %v, want the active ones", got)
	}
	action := ui.NewMovementFor("201")
	add := movementSent(token, "201", map[string]string{"op": "add", "cost_center": "CC100"}, [5]string{"MA9", "", "", "", ""},
		[5]string{"MA1", "P100", "P100S", "2", ""})
	add.Set("line_remove", "1")
	added := b.do(http.MethodPost, action, add)
	status(t, "a line added", added, http.StatusOK)
	if got := formValues(formTo(added.page(t), action)); len(got["item_material"]) != 2 || got.Get("item_material") != "MA1" || got.Get("cost_center") != "CC100" {
		t.Errorf("a line added: got %v, want the line kept, the one left out gone and a new one", got)
	}

	for name, tc := range map[string]struct {
		kind   string
		header map[string]string
		line   [5]string
		want   []string
	}{
		"an issue": {"201", map[string]string{"cost_center": "cc100", "reason": "r1", "header_text": "Broken"}, [5]string{"MA1", "P100", "p100s", "2.5", ""},
			[]string{`"movement_type":"201"`, `"header_text":"Broken"`, `"material_id":"` + o.material.String(), `"plant_id":"` + o.plant.String(),
				`"storage_location_id":"` + o.location.String(), `"quantity":{"value":"2.5","unit":"EA"}`, `"cost_center_id":"` + o.center.String(),
				`"reason_code":"R1"`}},
		"a transfer between plants": {"301", map[string]string{"to_plant": "P200", "to_location": "P200S"}, [5]string{"MA1", "P100", "P100S", "1", "ea"},
			[]string{`"to_plant_id":"` + o.other.String(), `"to_storage_location_id":"` + o.otherLocation.String(), `"unit":"EA"`}},
		"a scrapping from quality inspection": {"553", map[string]string{"cost_center": "CC100"}, [5]string{"MA1", "P100", "P100S", "1", ""},
			[]string{`"movement_type":"553"`, `"cost_center_id":"` + o.center.String()}},
		"a transfer between locations": {"311", map[string]string{"to_location": "P100S"}, [5]string{"MA1", o.plant.String(), "P100S", "1", ""},
			[]string{`"to_storage_location_id":"` + o.location.String()}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := movementSent(token, tc.kind, tc.header, tc.line, [5]string{})
			r := b.do(http.MethodPost, ui.NewMovementFor(tc.kind), v)
			if r.status != http.StatusSeeOther || r.location() != movementPath(made)+"?done=posted" {
				t.Errorf("posted: got %d to %q, want the document's page", r.status, r.location())
			}
			sent := o.writtenWith(v.Get("idempotency_key"))
			holds(t, "what was sent", sent, tc.want...)
			if strings.Contains(sent, "to_plant") != (tc.kind == "301") {
				t.Errorf("what was sent: got %q, want a receiving plant only on a transfer between plants", sent)
			}
		})
	}
}

// TestMovementFormRefusedStubbed: what is wrong with the form is said on
// its field before any call, a code the lists do not hold too, and the
// API's refusals in the form's words with what was typed kept; a barred
// person, a type the form does not post and a form without its key are
// refused.
func TestMovementFormRefusedStubbed(t *testing.T) {
	t.Parallel()
	o := newMovementStub(t, movementPerms...)
	o.routes["POST /v1/material-documents"] = answer(422, problemJSON(422, "inventory.no_valuation"))
	_, b, token := o.stack(t)
	good := [5]string{"MA1", "P100", "P100S", "2", ""}
	for name, tc := range map[string]struct {
		kind   string
		header map[string]string
		lines  [][5]string
		status int
		says   []string
	}{
		"no line":              {"561", nil, nil, 422, []string{"Enter at least one line."}},
		"a line half typed":    {"561", nil, [][5]string{{"", "", "", "", "x"}}, 422, []string{"Enter the material's number.", "Enter the plant's code.", "Enter the storage location's code.", "Enter the quantity."}},
		"shapes":               {"561", map[string]string{"reason": "no such", "header_text": strings.Repeat("x", 201)}, [][5]string{{"MA1", "P100", "P100S", "two", "e/a"}}, 422, []string{"A reason's code is 1 to 10", "Enter the quantity as digits", "A unit has 1 to 6"}},
		"an issue's needs":     {"201", nil, [][5]string{good}, 422, []string{"Enter the cost center's code."}},
		"a transfer's needs":   {"301", nil, [][5]string{good}, 422, []string{"Enter the code of the plant that receives.", "Enter the code of the storage location that receives."}},
		"codes not known":      {"201", map[string]string{"cost_center": "CC9"}, [][5]string{{"MA9", "P900", "P100S", "1", ""}, {"MA1", "P100", "X", "1", ""}, {"MA1", "DUP", "X", "1", ""}}, 422, []string{"No material has this number.", "No active plant has this code.", "The plant has no active storage location with this code.", "Plants of two companies have this code"}},
		"a center not known":   {"551", map[string]string{"cost_center": "CC9"}, [][5]string{good}, 422, []string{"The company has no cost center with this code."}},
		"receivers not known":  {"301", map[string]string{"to_plant": "P900", "to_location": "X"}, [][5]string{good}, 422, []string{"No active plant has this code."}},
		"a receiver not known": {"311", map[string]string{"to_location": "X"}, [][5]string{good}, 422, []string{"The plant has no active storage location with this code."}},
		"refused":              {"561", map[string]string{"header_text": "Opening"}, [][5]string{good}, 422, []string{"The movement was not posted", "value it first", "inventory.no_valuation"}},
	} {
		t.Run(name, func(t *testing.T) {
			action := ui.NewMovementFor(tc.kind)
			r := b.do(http.MethodPost, action, movementSent(token, tc.kind, tc.header, tc.lines...))
			status(t, name, r, tc.status)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says...)
			if len(tc.lines) > 0 && formValues(formTo(p, action)).Get("item_material") != tc.lines[0][0] {
				t.Errorf("%s: got the line typed lost, want it kept", name)
			}
		})
	}

	for name, tc := range map[string]struct {
		perms  []string
		route  string
		answer http.HandlerFunc
		says   string
	}{
		"org units not permitted": {[]string{permReadStock, permMovementPost, permReadMaterials}, "", nil, "You may not look this up"},
		"org units unread":        {movementPerms, "GET /v1/org-units", answer(503, problemJSON(503, "platform.unavailable")), "could not be looked up"},
		"materials unread":        {movementPerms, "GET /v1/materials", answer(503, problemJSON(503, "platform.unavailable")), "could not be looked up"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := newMovementStub(t, tc.perms...)
			if tc.route != "" {
				o.routes[tc.route] = tc.answer
			}
			_, b, token := o.stack(t)
			r := b.do(http.MethodPost, ui.NewMovementFor("311"), movementSent(token, "311", map[string]string{"to_location": "P200S"}, good))
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), tc.says)
		})
	}

	o.set("POST /v1/material-documents", answer(409, problemJSON(409, "inventory.insufficient_stock")))
	status(t, "the stock short", b.do(http.MethodPost, ui.NewMovementFor("561"), movementSent(token, "561", nil, good)), http.StatusConflict)
	o.set("POST /v1/material-documents", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API unavailable", b.do(http.MethodPost, ui.NewMovementFor("561"), movementSent(token, "561", nil, good)), http.StatusServiceUnavailable)
	status(t, "a goods receipt's type", b.do(http.MethodPost, ui.NewMovementFor("101"), movementSent(token, "101", nil, good)), http.StatusBadRequest)
	nokey := movementSent(token, "561", nil, good)
	nokey.Set("idempotency_key", "x")
	status(t, "no key", b.do(http.MethodPost, ui.NewMovementFor("561"), nokey), http.StatusBadRequest)
	o.set("GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "who am I, unavailable", b.do(http.MethodPost, ui.NewMovementFor("561"), movementSent(token, "561", nil, good)), http.StatusServiceUnavailable)
	status(t, "who am I, unavailable, the form", b.get(ui.NewMovementFor("561")), http.StatusServiceUnavailable)

	barred := newMovementStub(t, permReadStock)
	_, bb, btoken := barred.stack(t)
	for name, r := range map[string]response{"the form": bb.get(ui.NewMovementFor("561")),
		"the send": bb.do(http.MethodPost, ui.NewMovementFor("561"), movementSent(btoken, "561", nil, good))} {
		status(t, "barred, "+name, r, http.StatusForbidden)
		holds(t, "barred, "+name, r.page(t).mainText(), "You may not post goods movements")
	}
	if got := barred.query("/v1/org-units"); got != nil {
		t.Errorf("barred: got the org units read (%v), want nothing more read", got)
	}
}

// TestMovementLinePagesStubbed: a document of more lines than a page
// shows them a page at a time, saying which, with the way to the pages
// before and after; a page that is none of them shows the first.
func TestMovementLinePagesStubbed(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	o := newMovementStub(t, movementPerms...)
	o.routes["GET /v1/material-documents/"] = tagged(`"m1"`, movementDocJSON(t, id, "311", func(d *gen.MaterialDocument) {
		for no := int32(2); no <= 2*movementLinesPage+1; no++ {
			l := d.Lines[0]
			l.LineNo = no
			d.Lines = append(d.Lines, l)
		}
	}))
	_, b, _ := o.stack(t)
	for name, tc := range map[string]struct {
		part       string
		says       string
		prev, next string
	}{
		"the first":      {"", "Lines 1 to 40 of 81", "", movementLinePath(id, 2)},
		"the second":     {"2", "Lines 41 to 80 of 81", movementLinePath(id, 1), movementLinePath(id, 3)},
		"the last":       {"3", "Lines 81 to 81 of 81", movementLinePath(id, 2), ""},
		"one past":       {"4", "Lines 1 to 40 of 81", "", movementLinePath(id, 2)},
		"none":           {"0", "Lines 1 to 40 of 81", "", movementLinePath(id, 2)},
		"not one at all": {"x", "Lines 1 to 40 of 81", "", movementLinePath(id, 2)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := movementPath(id)
			if tc.part != "" {
				path += "?lines=" + tc.part
			}
			r := b.get(path)
			status(t, name, r, http.StatusOK)
			p := r.page(t)
			holds(t, name, p.mainText(), tc.says)
			for _, href := range []string{tc.prev, tc.next} {
				if href != "" && !linked(p, href) {
					t.Errorf("%s: got no link to %s", name, href)
				}
			}
		})
	}
}
