package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// spendAsked is a query of the analytics as the stub received it, with
// its idempotency key.
type spendAsked struct {
	Measures  []string `json:"measures"`
	By        []string `json:"by"`
	Companies []string `json:"companies"`
	Where     []struct {
		Dim    string   `json:"dim"`
		Op     string   `json:"op"`
		Values []string `json:"values"`
	} `json:"where"`
	OrderBy string `json:"order_by"`
	Desc    bool   `json:"desc"`
	Limit   int    `json:"limit"`
	key     string
}

// spendQueriesStub answers the analytics' queries by their breakdown and
// keeps what was asked. An answer left "" is the default.
type spendQueriesStub struct {
	mu                      sync.Mutex
	asked                   []spendAsked
	totals, vendors, months http.HandlerFunc
}

func (q *spendQueriesStub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var asked spendAsked
	if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	asked.key = r.Header.Get("Idempotency-Key")
	q.mu.Lock()
	q.asked = append(q.asked, asked)
	q.mu.Unlock()
	switch {
	case slices.Contains(asked.By, "vendor"):
		q.vendors(w, r)
	case slices.Contains(asked.By, "fiscal_month"):
		q.months(w, r)
	default:
		q.totals(w, r)
	}
}

// all are the queries asked so far.
func (q *spendQueriesStub) all() []spendAsked {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.asked)
}

// spendCell is a cell: a dimension's value, or an amount in euros; null
// for a figure that could not be computed.
func spendCell(value string) string {
	switch {
	case value == "null":
		return `{"value":null}`
	case strings.Contains(value, "."):
		return fmt.Sprintf(`{"value":%q,"currency":"EUR"}`, value)
	}
	return fmt.Sprintf(`{"value":%q}`, value)
}

// spendResultJSON is an answer of the analytics: the columns by name (a
// measure's begins with spend), the rows' cells in their order, read
// from the source.
func spendResultJSON(source string, columns []string, rows ...[]string) string {
	cols := make([]string, 0, len(columns))
	for _, c := range columns {
		kind := "dimension"
		if strings.HasPrefix(c, "spend") {
			kind = `measure","type":"money`
		}
		cols = append(cols, fmt.Sprintf(`{"name":%q,"label":"The %s","kind":"%s"}`, c, c, kind))
	}
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		cells := make([]string, 0, len(row))
		for _, v := range row {
			cells = append(cells, spendCell(v))
		}
		out = append(out, "["+strings.Join(cells, ",")+"]")
	}
	return fmt.Sprintf(`{"config_version":3,"query_id":"q1","columns":[%s],"rows":[%s],"source":%q,"as_of":"2026-12-10T08:30:00Z",
		"data_through":"2026-12-09","definitions":[{"name":"spend","description":"Net amount of posted supplier invoices."},
		{"name":"spend_off_contract","description":"Spend less spend under contract.","derived":{"op":"subtract","left":"spend","right":"spend_under_contract"}}],
		"truncated":false}`, strings.Join(cols, ","), strings.Join(out, ","), source)
}

// spendStub is the API of a person who runs the analytics and reads
// company 3000 and the suppliers: euros alone, two suppliers, the second
// without a figure under contract, and two months.
func spendStub(company uuid.UUID, permissions ...string) (*stubbed, *spendQueriesStub) {
	parts := []string{"spend", "spend_under_contract", "spend_off_contract"}
	q := &spendQueriesStub{
		totals: answer(200, spendResultJSON("database", append([]string{"currency"}, parts...), []string{"EUR", "1999999.99", "-0.75", "2000000.74"})),
		vendors: answer(200, spendResultJSON("store", append([]string{"vendor", "vendor_name", "currency"}, parts...),
			[]string{"BP100057", "Tyrell Office Supply", "EUR", "1500000.00", "0.00", "1500000.00"}, []string{"BP100058", "Wayne & Co", "EUR", "499999.99", "null", "null"})),
		months: answer(200, spendResultJSON("store", []string{"currency", "fiscal_year", "fiscal_month", "spend", "spend_under_contract"},
			[]string{"EUR", "2026", "11", "1000000.00", "0.00"}, []string{"EUR", "2026", "12", "999999.99", "-0.75"})),
	}
	return &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(append([]string{permSpendAnalytics}, permissions...)...)),
		"GET /v1/legal-entities":     answer(200, `{"items":[`+companyJSON(company, "3000", "Acme FZE", "AE", "AED")+`]}`),
		"POST /v1/analytics-queries": q.ServeHTTP,
	}}, q
}

// TestSpendStubbed: the dashboard shows what the three queries answer,
// each amount as the API wrote it; it asks for the totals, the suppliers
// with the most spend and the months, each by currency, narrowed to the
// company's code and the fiscal year the address names, each with a key
// of its own; a supplier's name leads to the suppliers' list by its
// number.
func TestSpendStubbed(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st, q := spendStub(company, permReadCompanies, permReadSuppliers)
	_, b, _ := stubStack(t, st)

	r := b.get("/purchasing/spend?fiscal_year=2026&legal_entity_id=" + company.String())
	status(t, "the dashboard", r, http.StatusOK)
	pg := r.page(t)
	holds(t, "the dashboard", pg.mainText(), "Period Fiscal year 2026", "Answered from Database", "Latest posting date read 2026-12-09",
		"Spend 1999999.99 EUR", "Under contract -0.75 EUR", "Off contract 2000000.74 EUR", "Spend by supplier in EUR", "Spend by fiscal month in EUR",
		"BP100057 Tyrell Office Supply 1,500,000.00 EUR 0.00 EUR 1,500,000.00 EUR", "BP100058 Wayne & Co 499,999.99 EUR – –",
		"2026 12 999,999.99 EUR (0.75) EUR", "The spend Net amount of posted supplier invoices.", "The spend_off_contract Spend less spend under contract.",
		"never added together")
	if !strings.Contains(r.body, `href="/suppliers?number=BP100057"`) {
		t.Error("the dashboard: got no link to the suppliers' list by the supplier's number, want one")
	}
	asked := q.all()
	if len(asked) != 3 {
		t.Fatalf("got %d queries, want 3", len(asked))
	}
	keys := map[string]bool{}
	for _, a := range asked {
		keys[a.key] = true
		if _, err := uuid.Parse(a.key); err != nil {
			t.Errorf("a query's idempotency key: got %q, want a uuid", a.key)
		}
		if !slices.Equal(a.Companies, []string{"3000"}) || !slices.Contains(a.By, "currency") {
			t.Errorf("a query: got companies %v by %v, want company 3000 and by currency", a.Companies, a.By)
		}
		if len(a.Where) != 1 || a.Where[0].Dim != "fiscal_year" || a.Where[0].Op != "in" || !slices.Equal(a.Where[0].Values, []string{"2026"}) {
			t.Errorf("a query's filter: got %+v, want fiscal_year in 2026", a.Where)
		}
	}
	if len(keys) != 3 {
		t.Errorf("got %d idempotency keys, want one per query", len(keys))
	}
	if v := asked[1]; v.OrderBy != "spend" || !v.Desc || v.Limit != spendVendorRows || !slices.Equal(v.Measures, []string{"spend", "spend_under_contract", "spend_off_contract"}) {
		t.Errorf("the suppliers' query: got %+v, want the %d with the most spend", v, spendVendorRows)
	}
	if mo := asked[2]; mo.Limit != spendMonthRows || !slices.Equal(mo.By, []string{"currency", "fiscal_year", "fiscal_month"}) {
		t.Errorf("the months' query: got %+v, want %d rows by currency, year and month", mo, spendMonthRows)
	}
}

// TestSpendEveryYear: without filters the queries are narrowed by
// nothing and the months are named with their year; a person who may not
// list companies is offered none and one who may not read suppliers no
// link; a source the workspace does not know is shown as it is; an
// answer that holds as many rows as were asked for says there may be
// more, and a row shorter than its columns is read as far as it goes.
func TestSpendEveryYear(t *testing.T) {
	t.Parallel()
	st, q := spendStub(uuid.New())
	rows := make([][]string, 0, spendVendorRows)
	for i := range spendVendorRows {
		rows = append(rows, []string{fmt.Sprintf("BP%d", i), "Supplier", "EUR", "1.00"})
	}
	q.vendors = answer(200, spendResultJSON("store", []string{"vendor", "vendor_name", "currency", "spend", "spend_under_contract", "spend_off_contract"}, rows...))
	q.totals = answer(200, spendResultJSON("cache", []string{"currency", "spend"}, []string{"EUR", "25.00"}))
	_, b, _ := stubStack(t, st)
	r := b.get("/purchasing/spend")
	status(t, "the dashboard", r, http.StatusOK)
	holds(t, "the dashboard", r.page(t).mainText(), "Period Every fiscal year", "Answered from cache", "Spend 25.00 EUR", "BP24 Supplier 1.00 EUR – –",
		"The first 25 rows are shown", "2026-12")
	if strings.Contains(r.body, `id="spend-company"`) || strings.Contains(r.body, `href="/suppliers`) || strings.Contains(r.body, "The first 60 rows") {
		t.Error("got a company filter, a supplier's link or the months cut, want none")
	}
	for _, a := range q.all() {
		if len(a.Companies) != 0 || len(a.Where) != 0 {
			t.Errorf("a query: got companies %v and filters %+v, want none", a.Companies, a.Where)
		}
	}
}

// TestSpendRefused: a filter that is none is said without a query; the
// API's refusal of a query is the page's, in the dashboard's words, and
// no later query is run; too many queries at once is said on the page
// with its status; an API that fails is the page for that.
func TestSpendRefused(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	forbidden := answer(403, problemJSON(403, "identity.permission_missing"))
	busy := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2")
		answer(503, problemJSON(503, "analytics.busy"))(w, r)
	}
	for name, tc := range map[string]struct {
		which   string // the query that answers otherwise: totals, vendors or months
		answer  http.HandlerFunc
		path    string
		status  int
		want    string
		queries int
	}{
		"a company that is no id":   {"", nil, "/purchasing/spend?legal_entity_id=x", 400, "A filter in the address is not valid.", 0},
		"a company not listed":      {"", nil, "/purchasing/spend?legal_entity_id=" + uuid.NewString(), 400, "A filter in the address is not valid.", 0},
		"a year that is none":       {"", nil, "/purchasing/spend?fiscal_year=next", 422, "Enter the fiscal year as four digits, for example 2026.", 0},
		"a read refused":            {"totals", forbidden, "/purchasing/spend", 403, "The spend could not be shown Spend is read from supplier invoices", 1},
		"the query refused":         {"vendors", answer(422, problemJSON(422, "analytics.invalid_query")), "/purchasing/spend", 422, "The analytics refused this selection.", 2},
		"too many queries":          {"months", busy, "/purchasing/spend?legal_entity_id=" + company.String(), 503, "Too many analyses are running at the moment.", 3},
		"no configuration":          {"totals", answer(409, problemJSON(409, "config.not_bootstrapped")), "/purchasing/spend", 409, "The spend could not be shown", 1},
		"the API fails":             {"totals", answer(500, problemJSON(500, "platform.internal")), "/purchasing/spend", 503, "", 1},
		"unavailable, not the busy": {"vendors", answer(503, problemJSON(503, "platform.unavailable")), "/purchasing/spend", 503, "", 2},
		"an answer that is none":    {"totals", answer(200, `{}`), "/purchasing/spend", 503, "", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, q := spendStub(company, permReadCompanies)
			switch tc.which {
			case "totals":
				q.totals = tc.answer
			case "vendors":
				q.vendors = tc.answer
			case "months":
				q.months = tc.answer
			}
			_, b, _ := stubStack(t, st)
			r := b.get(tc.path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if strings.Contains(r.body, "What the figures cover") {
				t.Error("got figures on a page that has none")
			}
			if got := len(q.all()); got != tc.queries {
				t.Errorf("got %d queries, want %d", got, tc.queries)
			}
		})
	}
}

// TestSpendScope: a company the address names is found among those
// listed only: a person who may not list companies cannot narrow by one.
func TestSpendScope(t *testing.T) {
	t.Parallel()
	st, q := spendStub(uuid.New())
	_, b, _ := stubStack(t, st)
	status(t, "a company, none listed", b.get("/purchasing/spend?legal_entity_id="+uuid.NewString()), http.StatusBadRequest)
	if got := len(q.all()); got != 0 {
		t.Errorf("got %d queries, want none", got)
	}
}

// deliveryJSON is the performance of two suppliers at plant P100: one
// measured, one of a history the workspace does not know without a dated
// receipt.
func deliveryJSON(plant, material, supplier uuid.UUID) string {
	return fmt.Sprintf(`{"plant_id":%q,"plant_code":"P100","plant_name":"Toronto plant","legal_entity_id":%q,"material_id":%q,"from":"2025-12-11","to":"2026-12-10",
		"min_receipts":3,"suppliers":[{"supplier_id":%q,"supplier_number":"BP100057","supplier_name":"Tyrell Office Supply","receipts":4,"dated_receipts":4,
			"on_time_receipts":3,"on_time_percent":75,"planned_lead_days":5,"observed_lead_days":6,"last_receipt_date":"2026-11-20","history":"measured"},
			{"supplier_id":%q,"supplier_number":"BP100058","supplier_name":"Wayne & Co","receipts":1,"dated_receipts":0,"on_time_receipts":0,
			"observed_lead_days":9,"last_receipt_date":"2026-03-01","history":"probation"}],
		"totals":{"receipts":5,"dated_receipts":4,"on_time_receipts":3,"on_time_percent":75,"planned_lead_days":5,"observed_lead_days":7}}`,
		plant, uuid.New(), material, supplier, uuid.New())
}

// materialJSON is a material as listMaterials gives what the page reads
// of it.
func materialJSON(id uuid.UUID, number, description string) string {
	return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","number":%q,
		"legal_entity_id":%q,"company_code":"3000","description":%q,"description_language":"en","default_language":"en","descriptions":[],"base_unit":"EA",
		"base_unit_name":"Each","base_unit_measures":{},"material_type":"raw","material_group":"G1","status":"active","batch_managed":false,"serial_managed":false,"plants":[],"alternative_units":[]}`,
		id, uuid.New(), number, uuid.New(), description)
}

// deliveryStub is the API of a person who reads orders, plants, materials
// and suppliers: plants P100 and P200, P100's material M-100 on the
// first page and M-900 found by its number alone, and the performance.
// calls are the queries of the materials' and the performance's reads.
type deliveryStub struct {
	*stubbed
	mu                         sync.Mutex
	materials, performance     []url.Values
	plant, other, m100, m900   uuid.UUID
	supplier                   uuid.UUID
	materialsDown, noSuchExact bool
}

func newDeliveryStub(permissions ...string) *deliveryStub {
	d := &deliveryStub{plant: uuid.New(), other: uuid.New(), m100: uuid.New(), m900: uuid.New(), supplier: uuid.New()}
	unit := func(id uuid.UUID, code, name string) string {
		return fmt.Sprintf(`{"id":%q,"version":1,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z","legal_entity_id":%q,
			"kind":"plant","code":%q,"name":%q,"status":"active","extensions":{}}`, id, uuid.New(), uuid.New(), code, name)
	}
	d.stubbed = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":        answer(200, meJSON(permissions...)),
		"GET /v1/org-units": answer(200, `{"items":[`+unit(d.plant, "P100", "Toronto plant")+`,`+unit(d.other, "P200", "Dubai plant")+`]}`),
		"GET /v1/materials": func(w http.ResponseWriter, r *http.Request) {
			d.mu.Lock()
			d.materials = append(d.materials, r.URL.Query())
			down := d.materialsDown && r.URL.Query().Has("number")
			d.mu.Unlock()
			switch {
			case down:
				answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			case r.URL.Query().Get("number") == "M-900" && !d.noSuchExact:
				answer(200, `{"items":[`+materialJSON(d.m900, "M-900", "Toner")+`]}`)(w, r)
			case r.URL.Query().Has("number"):
				answer(200, `{"items":[]}`)(w, r)
			default:
				answer(200, `{"items":[`+materialJSON(d.m100, "M-100", "Copy paper")+`],"next_page_token":"p2"}`)(w, r)
			}
		},
		"GET /v1/supplier-delivery-performance": func(w http.ResponseWriter, r *http.Request) {
			d.mu.Lock()
			d.performance = append(d.performance, r.URL.Query())
			d.mu.Unlock()
			answer(200, deliveryJSON(d.plant, d.m100, d.supplier))(w, r)
		},
	}}
	return d
}

// read are the queries of the performance's reads, listed of the
// materials'.
func (d *deliveryStub) read() (performance, materials []url.Values) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.performance), slices.Clone(d.materials)
}

// TestDeliveryStubbed: the page offers the plants and suggests the first
// plant's materials; with a material typed it reads the performance by
// the plant's and the material's ids and the window, and shows every
// figure and the totals as the API measured them, a history it does not
// know as it is, and each supplier's name as a link to its page; a
// material beyond the first page is found by its number.
func TestDeliveryStubbed(t *testing.T) {
	t.Parallel()
	d := newDeliveryStub(permReadOrders, permReadCompanies, permReadMaterials, permReadSuppliers)
	_, b, _ := stubStack(t, d.stubbed)

	first := b.get("/purchasing/delivery-performance")
	status(t, "before a material", first, http.StatusOK)
	holds(t, "before a material", first.page(t).mainText(), "Delivery performance", "Choose a plant and enter a material's number")
	if !strings.Contains(first.body, `<option value="M-100"`) || !strings.Contains(first.body, "P200 Dubai plant") {
		t.Error("before a material: got no suggestion of M-100 or no plant P200, want both")
	}
	if perf, mats := d.read(); len(perf) != 0 || len(mats) != 1 || mats[0].Get("plant_id") != d.plant.String() || mats[0].Get("page_size") != "50" {
		t.Errorf("before a material: got %d reads of the performance and the materials asked %v, want none and the first plant's first 50", len(perf), mats)
	}

	r := b.get("/purchasing/delivery-performance?material=M-100&from=2025-12-11&to=2026-12-10&plant_id=" + d.plant.String())
	status(t, "the performance", r, http.StatusOK)
	holds(t, "the performance", r.page(t).mainText(), "Plant P100 Toronto plant", "Material M-100 Copy paper", "Receipts for a measured history 3",
		"BP100057 Tyrell Office Supply 4 4 3 75% 5 6 2026-11-20 Measured", "BP100058 Wayne & Co 1 0 0 – – 9 2026-03-01 probation", "All suppliers 5 4 3 75% 5 7")
	if !strings.Contains(r.body, `href="/suppliers/`+d.supplier.String()+`"`) {
		t.Error("the performance: got no link to the supplier's page, want one")
	}
	perf, mats := d.read()
	if len(perf) != 1 || perf[0].Get("plant_id") != d.plant.String() || perf[0].Get("material_id") != d.m100.String() || perf[0].Get("from") != "2025-12-11" ||
		perf[0].Get("to") != "2026-12-10" || perf[0].Has("supplier_id") {
		t.Errorf("the performance's read: got %v, want the plant, the material and the window", perf)
	}
	if len(mats) != 2 {
		t.Errorf("got %d reads of the materials, want one a page: the number typed is on the first page", len(mats))
	}

	beyond := b.get("/purchasing/delivery-performance?material=M-900&plant_id=" + d.plant.String())
	status(t, "a material beyond the first page", beyond, http.StatusOK)
	holds(t, "a material beyond the first page", beyond.page(t).mainText(), "Material M-900 Toner")
	perf, mats = d.read()
	if len(perf) != 2 || perf[1].Get("material_id") != d.m900.String() || perf[1].Has("from") || len(mats) != 4 || mats[3].Get("number") != "M-900" {
		t.Errorf("a material beyond the first page: got the performance asked %v and the materials %v, want M-900 found by its number", perf, mats)
	}
}

// TestDeliveryStates: what the page says when it reads no performance,
// and the API's refusals in the page's words; a person who may not read
// suppliers gets their names without links.
func TestDeliveryStates(t *testing.T) {
	t.Parallel()
	all := []string{permReadOrders, permReadCompanies, permReadMaterials}
	down := answer(500, problemJSON(500, "platform.internal"))
	for name, tc := range map[string]struct {
		permissions []string
		route       string
		answer      http.HandlerFunc
		tune        func(*deliveryStub)
		path        string // after the page's path; %s is the first plant
		status      int
		want        string
	}{
		"may not list plants":     {[]string{permReadOrders}, "", nil, nil, "", 200, "The plants could not be listed"},
		"plants unread":           {all, "GET /v1/org-units", down, nil, "", 200, "The plants could not be listed"},
		"no plant":                {all, "GET /v1/org-units", answer(200, `{"items":[]}`), nil, "", 200, "There is no plant you can see"},
		"a plant that is no id":   {all, "", nil, nil, "?plant_id=x", 400, "A filter in the address is not valid."},
		"may not read materials":  {[]string{permReadOrders, permReadCompanies}, "", nil, nil, "?material=M-100", 200, "The plant's materials could not be read"},
		"materials unread":        {all, "GET /v1/materials", down, nil, "?material=M-100", 200, "The plant's materials could not be read"},
		"the number unread":       {all, "", nil, func(d *deliveryStub) { d.materialsDown = true }, "?material=M-900", 200, "The plant's materials could not be read"},
		"no such material":        {all, "", nil, func(d *deliveryStub) { d.noSuchExact = true }, "?material=M-900", 422, "Enter the number of a material of this plant."},
		"a date that is none":     {all, "", nil, nil, "?material=M-100&from=yesterday", 422, "Enter a date as year-month-day, for example 2026-03-10."},
		"an end that is none":     {all, "", nil, nil, "?material=M-100&to=x", 422, "Enter a date as year-month-day, for example 2026-03-10."},
		"a date, no material":     {all, "", nil, nil, "?from=x", 422, "Enter a date as year-month-day, for example 2026-03-10."},
		"a window refused":        {all, "GET /v1/supplier-delivery-performance", answer(400, problemJSON(400, "request.invalid_parameter")), nil, "?material=M-100&from=2026-12-10&to=2026-01-01", 400, "The delivery performance could not be shown The window is not valid"},
		"a plant not found":       {all, "GET /v1/supplier-delivery-performance", answer(422, problemJSON(422, "request.reference_not_found")), nil, "?material=M-100&plant_id=%s", 422, "The plant does not exist"},
		"refused":                 {all, "GET /v1/supplier-delivery-performance", answer(403, problemJSON(403, "identity.permission_missing")), nil, "?material=M-100", 403, "You do not have the permission this needs."},
		"the API fails":           {all, "GET /v1/supplier-delivery-performance", down, nil, "?material=M-100", 503, ""},
		"names without links":     {all, "", nil, nil, "?material=M-100", 200, "BP100057 Tyrell Office Supply 4 4 3 75%"},
		"no supplier delivered":   {all, "GET /v1/supplier-delivery-performance", answer(200, strings.Replace(deliveryJSON(uuid.New(), uuid.New(), uuid.New()), `"suppliers":[`, `"suppliers":[],"x":[`, 1)), nil, "?material=M-100", 200, "No supplier delivered this material to the plant in the window"},
		"who am I, unavailable":   {all, "GET /v1/me", answer(503, problemJSON(503, "platform.unavailable")), nil, "", 503, ""},
		"a plant beyond the list": {all, "", nil, nil, "?material=M-100&plant_id=" + uuid.NewString(), 200, "Plant P100 Toronto plant"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := newDeliveryStub(tc.permissions...)
			if tc.route != "" {
				d.routes[tc.route] = tc.answer
			}
			if tc.tune != nil {
				tc.tune(d)
			}
			_, b, _ := stubStack(t, d.stubbed)
			path := tc.path
			if strings.Contains(path, "%s") {
				path = fmt.Sprintf(path, d.plant)
			}
			r := b.get("/purchasing/delivery-performance" + path)
			status(t, name, r, tc.status)
			if tc.want != "" {
				holds(t, name, r.page(t).mainText(), tc.want)
			}
			if strings.Contains(r.body, `href="/suppliers/`) {
				t.Error("got a link to a supplier's page for a person who may not read suppliers")
			}
		})
	}
}

// TestSpendUnavailable: a person the API asks to sign in again is sent
// there from the dashboard, and the dashboard of an API that does not
// say who the person is is the page for that.
func TestSpendUnavailable(t *testing.T) {
	t.Parallel()
	challenge := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_user_authentication", acr_values="urn:erp:mfa"`)
		answer(401, problemJSON(401, "identity.mfa_required"))(w, r)
	}
	for name, tc := range map[string]struct {
		answer   http.HandlerFunc
		status   int
		location string
	}{
		"who am I, 401": {challenge, http.StatusSeeOther, "return=%2Fpurchasing%2Fspend"},
		"who am I, 503": {answer(503, problemJSON(503, "platform.unavailable")), http.StatusServiceUnavailable, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := spendStub(uuid.New())
			st.routes["GET /v1/me"] = tc.answer
			_, b, _ := stubStack(t, st)
			r := b.get("/purchasing/spend")
			if r.status != tc.status || !strings.HasSuffix(r.location(), tc.location) {
				t.Errorf("got %d to %q, want %d to %q", r.status, r.location(), tc.status, tc.location)
			}
		})
	}
}
