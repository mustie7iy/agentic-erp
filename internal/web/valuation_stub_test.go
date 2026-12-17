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

// valuationStub is a stub API holding two valuations of material M1 (a
// moving-priced one in plant P100 with a price change, and one in a price
// control the workspace does not know), plant P100 of company 2000 in EUR
// and plant P200 of a company the person may not see, and materials M1
// and REFUSED (whose lookup the API refuses). perms are the person's
// permissions, down names the one call that answers 503 ("" for none),
// answers the writes by operation, and bodies keeps what each write was
// sent.
type valuationStub struct {
	st                  *stubbed
	perms, down         atomic.Value
	mu                  sync.Mutex
	answers             map[string]http.HandlerFunc
	bodies              map[string]string
	writes              atomic.Int32
	moving, odd         uuid.UUID
	material, plant     uuid.UUID
	other, company, who uuid.UUID
}

// valuationPerms are every permission the valuation screens hide by.
var valuationPerms = []string{permValuationRead, permValuationWrite, permReadStock, permReadMaterials, permReadCompanies, permReadEntries,
	permReadInvoices}

// stubbedValuation is a valuation of material M1 in plant P100.
func stubbedValuation(id, material, plant uuid.UUID, control string) gen.MaterialValuation {
	at := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	return gen.MaterialValuation{ID: id, Version: 3, CreatedAt: at, CreatedBy: id, UpdatedAt: at, MaterialID: material, MaterialNumber: "M1",
		MaterialDescription: "Bracket", PlantID: plant, PlantCode: "P100", PlantName: "Toronto plant", LegalEntityID: id, CompanyCode: "2000",
		ValuationClass: "3000", PriceControl: control, Price: eur("12.50"), PriceUnit: 1, Quantity: gen.Quantity{Value: "40", Unit: "EA"},
		Value: eur("500.00")}
}

// newValuationStub is the stub behind a signed-in browser, and its CSRF
// token; every write answers 200 or 201 until a test says otherwise.
func newValuationStub(t *testing.T) (*valuationStub, *browser, string) {
	t.Helper()
	vs := &valuationStub{moving: uuid.New(), odd: uuid.New(), material: uuid.New(), plant: uuid.New(), other: uuid.New(), company: uuid.New(),
		who: uuid.New(), bodies: map[string]string{}}
	vs.perms.Store(valuationPerms)
	vs.down.Store("")
	moving := stubbedValuation(vs.moving, vs.material, vs.plant, "moving_average")
	day := time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)
	moving.LastPriceChange = gen.NewOptMaterialValuationPriceChange(gen.MaterialValuationPriceChange{ID: uuid.New(), OldPrice: eur("13.00"),
		NewPrice: eur("12.50"), Revaluation: eur("-20.00"), PostingDate: day, JournalEntryID: gen.NewOptUUID(vs.who),
		JournalEntryYear: gen.NewOptInt32(2026), JournalEntryNumber: gen.NewOptString("1800000007"), CreatedAt: day, CreatedBy: vs.who})
	odd := stubbedValuation(vs.odd, vs.material, vs.plant, "fifo")
	valuations := map[string]*gen.MaterialValuation{vs.moving.String(): &moving, vs.odd.String(): &odd}
	vs.answers = map[string]http.HandlerFunc{
		"changeMaterialPrice":     answerOf(t, &moving),
		"updateMaterialValuation": answerOf(t, &moving),
		"createMaterialValuation": answer(201, mustJSON(t, &moving)),
	}
	write := func(op string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			vs.writes.Add(1)
			body, _ := io.ReadAll(r.Body) // a test's own stub: a short body read whole
			vs.mu.Lock()
			vs.bodies[op] = string(body)
			h := vs.answers[op]
			vs.mu.Unlock()
			h(w, r)
		}
	}
	unit := func(id, company uuid.UUID, code string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
			"kind":"plant","code":%q,"name":"Plant %s","status":"active","extensions":{}}`, id, uuid.New(), company, code, code)
	}
	routes := map[string]http.HandlerFunc{
		"GET /v1/me": func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(vs.perms.Load().([]string)...))(w, r) },
		"GET /v1/material-valuations": answerOf(t, &gen.MaterialValuationPage{Items: []gen.MaterialValuation{moving, odd},
			NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/material-valuations/": func(w http.ResponseWriter, r *http.Request) {
			v, ok := valuations[strings.TrimPrefix(r.URL.Path, "/v1/material-valuations/")]
			if !ok {
				answer(404, problemJSON(404, "request.not_found"))(w, r)
				return
			}
			answerOf(t, v)(w, r)
		},
		"POST /v1/material-valuations/":  write("changeMaterialPrice"),
		"PATCH /v1/material-valuations/": write("updateMaterialValuation"),
		"POST /v1/material-valuations":   write("createMaterialValuation"),
		"GET /v1/material-revaluations": answerOf(t, &gen.MaterialRevaluationPage{Items: []gen.MaterialRevaluation{
			{ID: uuid.New(), Kind: "price_change", ValuationID: vs.moving, MaterialID: vs.material, MaterialNumber: "M1", PlantID: vs.plant, PlantCode: "P100",
				CompanyCode: "2000", PostingDate: day, Amount: eur("-20.00"), JournalEntryID: vs.who, JournalEntryYear: 2026,
				JournalEntryNumber: "1800000007", CreatedAt: day, CreatedBy: vs.who},
			{ID: uuid.New(), Kind: "invoice_difference", ValuationID: vs.moving, MaterialID: vs.material, MaterialNumber: "M1", PlantID: vs.plant,
				PlantCode: "P100", CompanyCode: "2000", PostingDate: day, Amount: eur("3.10"), SupplierInvoiceID: gen.NewOptUUID(vs.who),
				JournalEntryID: vs.who, JournalEntryYear: 2026, JournalEntryNumber: "5100000001", CreatedAt: day, CreatedBy: vs.who},
		}, NextPageToken: gen.NewOptString("r2")}),
		"GET /v1/material-documents": answerOf(t, &gen.MaterialDocumentPage{Items: []gen.MaterialDocument{{ID: vs.who, Number: "4900000001",
			CompanyCode: "2000", FiscalYear: 2026, MovementType: "561", MovementTypeName: "Initial entry", PostingDate: day, Lines: []gen.MaterialDocumentLine{
				{LineNo: 1, ItemNo: 1, MaterialID: vs.material, MaterialNumber: "M1", PlantID: vs.plant, Quantity: gen.Quantity{Value: "40", Unit: "EA"},
					EntryQuantity: gen.Quantity{Value: "40", Unit: "EA"}, StockType: "unrestricted", Amount: gen.NewOptMoney(eur("500.00"))},
				{LineNo: 2, ItemNo: 2, MaterialID: uuid.New(), MaterialNumber: "OTHER-M2", PlantID: vs.plant, Quantity: gen.Quantity{Value: "7", Unit: "KG"},
					EntryQuantity: gen.Quantity{Value: "7", Unit: "KG"}, StockType: "unrestricted"},
			}}}, NextPageToken: gen.NewOptString("d2")}),
		"GET /v1/principal-names": answerOf(t, &gen.PrincipalNames{Items: []gen.PrincipalName{{ID: vs.who, DisplayName: "Carla", Kind: "human"}}}),
		"GET /v1/org-units":       answer(200, `{"items":[`+unit(vs.plant, vs.company, "P100")+`,`+unit(vs.other, uuid.New(), "P200")+`]}`),
		"GET /v1/legal-entities":  answer(200, `{"items":[`+companyJSON(vs.company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
		"GET /v1/materials": func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Query().Get("number") {
			case "M1":
				answer(200, `{"items":[`+materialJSON(vs.material, "M1", "Bracket")+`]}`)(w, r)
			case "REFUSED":
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			default:
				answer(200, `{"items":[]}`)(w, r)
			}
		},
	}
	unavailable := answer(503, problemJSON(503, "platform.unavailable"))
	vs.st = &stubbed{routes: map[string]http.HandlerFunc{}}
	for key, h := range routes {
		vs.st.routes[key] = func(w http.ResponseWriter, r *http.Request) {
			if vs.down.Load() == key {
				unavailable(w, r)
				return
			}
			h(w, r)
		}
	}
	_, b, token := stubStack(t, vs.st)
	return vs, b, token
}

// answerWith sets the answer of a write.
func (vs *valuationStub) answerWith(op string, h http.HandlerFunc) {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	vs.answers[op] = h
}

// body is what the write was last sent.
func (vs *valuationStub) body(op string) string {
	vs.mu.Lock()
	defer vs.mu.Unlock()
	return vs.bodies[op]
}

// queried is whether a call the stub answered had the query's key and
// value.
func (vs *valuationStub) queried(key, value string) bool {
	vs.st.mu.Lock()
	defer vs.st.mu.Unlock()
	for _, q := range vs.st.queries {
		if q.Get(key) == value {
			return true
		}
	}
	return false
}

// valuationCheck is one page of the stub: its address, the status and
// what it holds.
type valuationCheck struct {
	path  string
	code  int
	wants []string
}

// checkValuationPages gets each page and checks it.
func checkValuationPages(t *testing.T, b *browser, cases map[string]valuationCheck) {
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

// TestValuationsStubbed: the list with a next page asked for by the API's
// token, its plants and the way to a new valuation; a material typed by
// its number is found and listed by its id, one no number names is said
// so, one the API refuses to look up is said beside the field; a plant
// that is no id is refused before the API is asked; the API's refusal is
// explained; a reader is offered no new valuation; plants that cannot be
// listed are not offered.
func TestValuationsStubbed(t *testing.T) {
	vs, b, _ := newValuationStub(t)
	checkValuationPages(t, b, map[string]valuationCheck{
		"the list": {"/valuations?page=n1", http.StatusOK, []string{"M1", "Bracket", "P100 Toronto plant", "Moving average price", "fifo", "12.50", "500.00",
			"EUR", `href="/valuations?page=n2"`, `href="/valuations/` + vs.moving.String() + `"`, `href="/valuations/new"`, "Plant P200"}},
		"a material": {"/valuations?material=M1&plant_id=" + vs.plant.String(), http.StatusOK, []string{"M1",
			`href="/valuations/new?material=M1&amp;plant_id=` + vs.plant.String() + `"`}},
		"unknown":       {"/valuations?material=NONE", http.StatusOK, []string{"No material has the number NONE."}},
		"lookup":        {"/valuations?material=REFUSED", http.StatusOK, []string{"You may not look this up"}},
		"a plant no id": {"/valuations?plant_id=x", http.StatusBadRequest, []string{"A filter in the address is not valid"}},
	})
	if !vs.queried("material_id", vs.material.String()) {
		t.Error("a material: got no list by its id, want material_id of the number typed")
	}
	vs.down.Store("GET /v1/org-units")
	if p := b.get("/valuations").page(t); strings.Contains(p.raw, `name="plant_id"`) {
		t.Error("plants unread: got a plant filter, want none")
	}
	vs.down.Store("")
	vs.perms.Store([]string{permValuationRead})
	if p := b.get("/valuations").page(t); strings.Contains(p.raw, `href="/valuations/new`) {
		t.Error("a reader: got the way to a new valuation, want none")
	}
	vs.st.routes["GET /v1/material-valuations"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r := b.get("/valuations")
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The valuations cannot be shown", "identity.permission_missing")
	vs.st.routes["GET /v1/material-valuations"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", b.get("/valuations"), http.StatusServiceUnavailable)
}

// TestValuationStubbed: a valuation's page with its facts, its latest
// price change and its revaluations (an invoice difference leading to its
// invoice), the material's lines of the documents at the plant (another
// material's line left out), the next pages of both, its two actions and
// the pages it leads to; a price control the workspace does not know as
// it is; a reader is told why there is no action; one who may not read
// stock gets no documents nor their links; either list refused is
// explained in its place, and either down fails the page; one not found
// or not an id is not found, one refused is explained on a page of its
// own.
func TestValuationStubbed(t *testing.T) {
	vs, b, token := newValuationStub(t)
	path := "/valuations/" + vs.moving.String()
	checkValuationPages(t, b, map[string]valuationCheck{
		"the valuation": {path + "?done=price", http.StatusOK, []string{"The price was changed.", "Material valuation", "M1", "Bracket", "P100 Toronto plant",
			"3000", "Moving average price", "13.00", "(20.00)", "1800000007", "of fiscal year 2026", "Carla", "Invoice price difference", "Open the invoice",
			"5100000001", "4900000001", "Initial entry", "500.00", `href="` + path + `?revaluations_page=r2"`, `href="` + path + `?documents_page=d2"`,
			`action="` + path + `/price"`, `action="` + path + `/class"`, `href="/journal/entries/`, `href="/invoices/`, `href="/stock-movements/`,
			`href="/materials/` + vs.material.String() + `"`, `href="/stock?material=M1`, "Revalues the stock on hand"}},
		"odd":       {"/valuations/" + vs.odd.String(), http.StatusOK, []string{"fifo"}},
		"not found": {"/valuations/" + uuid.New().String(), http.StatusNotFound, nil},
		"no id":     {"/valuations/x", http.StatusNotFound, nil},
	})
	if p := b.get(path).page(t); strings.Contains(p.mainText(), "OTHER-M2") {
		t.Error("the documents: got another material's line, want the valuation's material's alone")
	}
	vs.perms.Store([]string{permValuationRead})
	p := b.get(path).page(t)
	holds(t, "a reader's valuation", p.mainText(), "You may read valuations but not change them.")
	for _, barred := range []string{`action="/valuations/`, "Material documents at this plant", `href="/stock`, `href="/journal/entries/`, `href="/materials/`} {
		if strings.Contains(p.raw, barred) {
			t.Errorf("a reader's valuation: got %q, want nothing they may not use", barred)
		}
	}
	// The stock's lists find the material by its number: without the
	// materials' read they would answer 422, so neither is offered.
	vs.perms.Store([]string{permValuationRead, permReadStock})
	p = b.get(path).page(t)
	for _, barred := range []string{`href="/stock?material=`, `href="/stock-movements?material=`} {
		if strings.Contains(p.raw, barred) {
			t.Errorf("a stock reader's valuation without materials: got %q, want no list by the material's number", barred)
		}
	}
	vs.perms.Store(valuationPerms)
	refused := answer(403, problemJSON(403, "identity.permission_missing"))
	for _, list := range []string{"GET /v1/material-revaluations", "GET /v1/material-documents"} {
		was := vs.st.routes[list]
		vs.st.routes[list] = refused
		r := b.get(path)
		status(t, list+" refused", r, http.StatusOK)
		holds(t, list+" refused", r.page(t).mainText(), "cannot be shown", "identity.permission_missing")
		vs.st.routes[list] = was
		vs.down.Store(list)
		status(t, list+" down", b.get(path), http.StatusServiceUnavailable)
		vs.down.Store("")
	}
	vs.down.Store("GET /v1/material-valuations/")
	status(t, "down", b.get(path), http.StatusServiceUnavailable)
	vs.down.Store("")
	b.get(path + "?revaluations_page=r2&documents_page=d2")
	if !vs.queried("page_token", "r2") || !vs.queried("page_token", "d2") {
		t.Error("next pages: got no list asked for by its token, want both")
	}
	for _, page := range []string{path, "/valuations", "/valuations/new"} {
		vs.down.Store("GET /v1/me")
		status(t, page+": the person unread", b.get(page), http.StatusServiceUnavailable)
	}
	status(t, "an action: the person unread", valuationSend(b, token, vs.moving, "price", "price", "1"), http.StatusServiceUnavailable)
	vs.down.Store("")
	vs.down.Store("")
	vs.st.routes["GET /v1/material-valuations/"] = refused
	r := b.get(path)
	status(t, "refused", r, http.StatusForbidden)
	holds(t, "refused", r.page(t).mainText(), "The valuation cannot be shown", "Back to the valuations")
}

// valuationSend posts the action's form of the valuation with the value
// typed, its key and its If-Match.
func valuationSend(b *browser, token string, id uuid.UUID, verb, field, value string) response {
	return b.do(http.MethodPost, "/valuations/"+id.String()+"/"+verb, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
		"if_match": {`"3"`}, field: {value}})
}

// TestValuationActionsStubbed: a new price is read in the person's
// locale, given the currency's digits and sent in the valuation's
// currency, then the page says so; a class is sent in capitals; an empty
// or malformed value stays on the page with nothing sent; the API's
// refusal is explained with what was typed kept; a form without its
// If-Match is refused; one of a valuation not found is not found; the API
// down fails the page.
func TestValuationActionsStubbed(t *testing.T) {
	t.Parallel()
	vs, b, token := newValuationStub(t)
	priced := valuationSend(b, token, vs.moving, "price", "price", "12.5")
	status(t, "priced", priced, http.StatusSeeOther)
	if got, want := priced.location(), "/valuations/"+vs.moving.String()+"?done=price"; got != want {
		t.Errorf("priced: got %q, want %q", got, want)
	}
	if got := vs.body("changeMaterialPrice"); got != `{"price":{"amount":"12.50","currency":"EUR"}}` {
		t.Errorf("priced: sent %s, want 12.50 EUR", got)
	}
	classed := valuationSend(b, token, vs.moving, "class", "valuation_class", "31ab")
	status(t, "classed", classed, http.StatusSeeOther)
	if got := vs.body("updateMaterialValuation"); got != `{"valuation_class":"31AB"}` {
		t.Errorf("classed: sent %s, want 31AB in capitals", got)
	}
	writes := vs.writes.Load()
	for name, tc := range map[string]struct{ verb, field, value, want string }{
		"no price":     {"price", "price", "", "Type the price."},
		"a sign":       {"price", "price", "-1", "Type a price without a sign"},
		"three digits": {"price", "price", "1.005", "Type a price without a sign"},
		"no class":     {"class", "valuation_class", "", "Type the valuation class."},
		"a long class": {"class", "valuation_class", "31000", "one to four letters or digits"},
	} {
		r := valuationSend(b, token, vs.moving, tc.verb, tc.field, tc.value)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.want)
	}
	if got := vs.writes.Load(); got != writes {
		t.Errorf("malformed values: got %d writes, want none", got-writes)
	}
	vs.answerWith("changeMaterialPrice", answer(409, problemJSON(409, "ledger.period_not_open")))
	r := valuationSend(b, token, vs.moving, "price", "price", "14")
	status(t, "a closed period", r, http.StatusConflict)
	p := r.page(t)
	holds(t, "a closed period", p.mainText(), "The valuation was not changed", "posting period of today is not open")
	if got := field(formTo(p, "/valuations/"+vs.moving.String()+"/price"), "price"); got != "14" {
		t.Errorf("a closed period: the price typed kept as %q, want 14", got)
	}
	vs.answerWith("updateMaterialValuation", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", valuationSend(b, token, vs.moving, "class", "valuation_class", "3100"), http.StatusServiceUnavailable)
	status(t, "no If-Match", b.do(http.MethodPost, "/valuations/"+vs.moving.String()+"/price", url.Values{"csrf_token": {token},
		"idempotency_key": {uuid.NewString()}, "price": {"1"}}), http.StatusBadRequest)
	status(t, "not found", valuationSend(b, token, uuid.New(), "price", "price", "1"), http.StatusNotFound)
	status(t, "not an id", b.do(http.MethodPost, "/valuations/x/price", url.Values{"csrf_token": {token}}), http.StatusNotFound)
}

// valuationPost posts the new valuation's form with the values.
func valuationPost(b *browser, token string, v url.Values) response {
	v.Set("csrf_token", token)
	if !v.Has("idempotency_key") {
		v.Set("idempotency_key", uuid.NewString())
	}
	return b.do(http.MethodPost, "/valuations/new", v)
}

// TestValuationFormStubbed: without a plant the form asks for one,
// keeping the material; with one it names the plant, its company and the
// currency; a plant of a company the person may not see has no currency
// to type in; no plant to choose is said so; a person who may not value
// gets no form, nothing read and nothing sent.
func TestValuationFormStubbed(t *testing.T) {
	vs, b, token := newValuationStub(t)
	checkValuationPages(t, b, map[string]valuationCheck{
		"a choice": {"/valuations/new?material=M1", http.StatusOK, []string{"Choose the plant first", "P100 Plant P100", `value="M1"`, `method="get"`}},
		"the form": {"/valuations/new?material=M1&plant_id=" + vs.plant.String(), http.StatusOK, []string{"Plant P100", "2000", "EUR", `value="M1"`,
			`name="plant_id" type="hidden" value="` + vs.plant.String() + `"`, "Value the material"}},
		"no currency": {"/valuations/new?plant_id=" + vs.other.String(), http.StatusOK, []string{"The currency is not known", "Choose another plant"}},
	})
	vs.down.Store("GET /v1/org-units")
	holds(t, "plants unread", b.get("/valuations/new").page(t).mainText(), "There is no plant to value in.")
	vs.down.Store("")
	vs.st.routes["GET /v1/org-units"] = answer(200, `{"items":[]}`)
	holds(t, "no plant", b.get("/valuations/new").page(t).mainText(), "There is no plant to value in.")
	vs.perms.Store([]string{permValuationRead})
	r := b.get("/valuations/new")
	status(t, "barred", r, http.StatusForbidden)
	holds(t, "barred", r.page(t).mainText(), "You may not value materials")
	status(t, "barred send", valuationPost(b, token, url.Values{"plant_id": {vs.plant.String()}}), http.StatusForbidden)
	if vs.writes.Load() != 0 {
		t.Error("barred: got a write, want none")
	}
}

// TestValuationCreateStubbed: a valuation is sent with the material's id,
// the class in capitals, the price in the plant's company's currency and
// the price unit typed, and the new valuation's page says so; shapes
// that are wrong and a material no number names stay on the form with
// nothing sent; the API's refusal is said above the form and beside the
// field it names; a plant that is not the person's is chosen again; a
// form without its key is refused; the API down fails the page.
func TestValuationCreateStubbed(t *testing.T) {
	t.Parallel()
	vs, b, token := newValuationStub(t)
	plant := vs.plant.String()
	good := func() url.Values {
		return url.Values{"plant_id": {plant}, "material": {"M1"}, "valuation_class": {"3000"}, "price_control": {"standard"}, "price": {"12.5"},
			"price_unit": {"10"}}
	}
	done := valuationPost(b, token, good())
	status(t, "valued", done, http.StatusSeeOther)
	if got, want := done.location(), "/valuations/"+vs.moving.String()+"?done=created"; got != want {
		t.Errorf("valued: got %q, want %q", got, want)
	}
	want := fmt.Sprintf(`{"material_id":%q,"plant_id":%q,"valuation_class":"3000","price_control":"standard","price":{"amount":"12.5","currency":"EUR"},`+
		`"price_unit":10}`, vs.material, plant)
	if got := vs.body("createMaterialValuation"); got != want {
		t.Errorf("valued: sent %s, want %s", got, want)
	}
	writes := vs.writes.Load()
	for name, tc := range map[string]struct {
		set   url.Values
		wants []string
	}{
		"empty":            {url.Values{"material": {""}, "valuation_class": {""}, "price": {""}}, []string{"Type the material's number.", "Type the valuation class.", "Type the price."}},
		"shapes":           {url.Values{"valuation_class": {"3x!"}, "price_control": {"fifo"}, "price": {"-1"}, "price_unit": {"0"}}, []string{"one to four letters", "Choose a price control.", "Type a price without a sign", "Type a whole number"}},
		"a large unit":     {url.Values{"price_unit": {"10001"}}, []string{"Type a whole number"}},
		"no material":      {url.Values{"material": {"NONE"}}, []string{"No material has this number."}},
		"a refused lookup": {url.Values{"material": {"REFUSED"}}, []string{"You may not look this up"}},
	} {
		v := good()
		for k, vals := range tc.set {
			v[k] = vals
		}
		r := valuationPost(b, token, v)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), append([]string{"Check these fields"}, tc.wants...)...)
	}
	if got := vs.writes.Load(); got != writes {
		t.Errorf("forms not valid: got %d writes, want none", got-writes)
	}
	vs.answerWith("createMaterialValuation", answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"inventory.unknown_valuation_class",`+
		`"errors":[{"field":"valuation_class","code":"unknown","message":"unknown"},{"field":"somewhere","code":"x","message":"x"}]}`))
	r := valuationPost(b, token, good())
	status(t, "refused", r, http.StatusUnprocessableEntity)
	holds(t, "refused", r.page(t).mainText(), "The material was not valued", "has no such valuation class", "Check these fields")
	vs.answerWith("createMaterialValuation", answer(409, problemJSON(409, "inventory.valuation_exists")))
	holds(t, "exists", valuationPost(b, token, good()).page(t).mainText(), "already valued at this plant")
	v := good()
	v.Set("plant_id", uuid.NewString())
	r = valuationPost(b, token, v)
	status(t, "another plant", r, http.StatusUnprocessableEntity)
	holds(t, "another plant", r.page(t).mainText(), "Choose the plant first")
	status(t, "no key", b.do(http.MethodPost, "/valuations/new", url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	vs.answerWith("createMaterialValuation", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "the API down", valuationPost(b, token, good()), http.StatusServiceUnavailable)
}
