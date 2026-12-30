package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/text/language"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// lookupStub is the API of a company with what the pick lists read: the
// lookup operation answering each kind's entries as the API does (by
// code, those whose code or name starts with q, a page of page_size).
type lookupStub struct {
	st      *stubbed
	company uuid.UUID
	lists   map[string][]gen.LookupEntry
}

// lookupPermissions are the lookup's two permissions.
var lookupPermissions = []string{permLookupCodes, permLookupParties}

// entry is a pick list's entry.
func entry(code, name string) gen.LookupEntry { return gen.LookupEntry{Code: code, Name: name} }

// scheme is a tax number scheme's entry of a country (ADR-0088).
func scheme(code, name, country string, first bool) gen.LookupEntry {
	return gen.LookupEntry{Code: code, Name: name, CountryCode: gen.NewOptString(country), IsDefault: gen.NewOptBool(first)}
}

func newLookupStub(t *testing.T, permissions ...string) *lookupStub {
	t.Helper()
	c := &lookupStub{company: uuid.New(), lists: map[string][]gen.LookupEntry{
		"cost_center":      {entry("CC-100", "Marketing <EMEA>"), entry("CC-200", "Sales"), entry("MKT", "Events")},
		"profit_center":    {entry("PC1", "Retail")},
		"account":          {entry("100001", "Bank"), entry("100002", "Cash in hand")},
		"supplier":         {entry("BP100", "Acme Supplies"), entry("BP300", "Zed")},
		"customer":         {entry("BP100", "Acme Supplies")},
		"employee":         {entry("BP200", "Sam Sales and Partners Ltd")},
		"material":         {entry("M-100", "Bolt M8")},
		"unit_of_measure":  {entry("EA", "Each"), entry("KG", "Kilogram")},
		"plant":            {entry("P100", "Main plant")},
		"storage_location": {entry("P100/FG01", "Finished goods")},
		"currency":         {entry("AED", "UAE Dirham"), entry("CAD", "Canadian Dollar"), entry("EUR", "Euro")},
		"tax_code":         {entry("A1", "Output tax"), entry("P1", "Input tax")},
		"input_tax_code":   {entry("P1", "Input tax")},
		"expense_type":     {entry("MEALS", "Meals"), entry("TRAVEL", "Travel")},
		// The receivables' and the collections' forms (lane lf3).
		"output_tax_code":    {entry("A1", "Output tax")},
		"tax_jurisdiction":   {entry("AE-DU", "AE-DU"), entry("CA-ON", "CA-ON")},
		"payment_term":       {entry("NT30", "30 days net"), entry("NT60", "60 days net")},
		"payment_method":     {entry("C", "Cheque"), entry("T", "Bank transfer")},
		"contact_outcome":    {entry("left_message", "Left a message"), entry("reached", "Reached")},
		"credit_note_reason": {entry("DL8.61.1.A", "DL8.61.1.A"), entry("VD", "VD")},
		// The payables', bank's and cash's forms (lane lf2).
		"liquidity_item": {entry("OPS", "Operations"), entry("TAX", "Taxes")},
		// The ledger and close screens' kinds (lookups_ledger.go).
		"fiscal_year": {entry("2025", "2025-01-01/2025-12-31"), entry("2026", "2026-01-01/2026-12-31")},
		"fiscal_period": {entry("2025-12", "2025-12-01/2025-12-31"), entry("2026-01", "2026-01-01/2026-01-31"), entry("2026-02", "2026-02-01/2026-02-28"),
			entry("2026-13", "2026-12-31/2026-12-31")},
		"journal_document_type": {entry("AB", "AB"), entry("SA", "SA")},
		// The serial numbers a posting names, a field a number (lane lrep).
		"serial_number":    {entry("SN-1", "SN-1"), entry("SN-2", "SN-2")},
		"segment":          {entry("S1", "Retail")},
		"business_partner": {entry("BP100", "Acme Supplies"), entry("BP400", "Globex")},
		"tax_authority":    {entry("CRA", "CRA"), entry("FTA", "FTA")},
		// The Controlling screens' kinds (lane lc, lookups_controlling.go).
		"internal_order":       {entry("IO-1", "Trade fair"), entry("IO-2", "Roof repair")},
		"internal_order_type":  {entry("INV", "Investment"), entry("OVH", "Overhead")},
		"cost_center_category": {entry("ADMIN", "Administration"), entry("PROD", "Production")},
		// The Stock and supply screens' kinds (lookups_stock.go).
		"material_group":   {entry("BOLTS", "Bolts"), entry("NUTS", "Nuts")},
		"plant_status":     {entry("NP", "Not for purchase")},
		"valuation_class":  {entry("3000", "Raw materials"), entry("7920", "Finished goods")},
		"movement_reason":  {entry("0010", "Damaged"), entry("0020", "Wrong count")},
		"shortfall_reason": {entry("DMG", "Damaged"), entry("OOS", "Out of stock")},
		// The purchasing screens' kinds (lane lp).
		"purchasing_org": {entry("PO01", "Central purchasing")},
		"batch":          {entry("B-2026-01", "B-2026-01"), entry("B-2026-02", "B-2026-02"), entry("B-2611", "B-2611")},
		// The sales screens' kinds (lane ls).
		"price_group":    {entry("RETAIL", "Retail"), entry("WHOLESALE", "Wholesale")},
		"condition_type": {entry("PR00", "Price"), entry("ZD01", "Customer discount")},
		"delivery_block": {entry("CREDIT", "Credit check"), entry("QA", "Quality hold")},
		// The Administration screens' kinds (lane la).
		"permission": {entry("ledger.entry.read", "Read journal entries"), entry("payables.invoice.post", "Post supplier invoices"),
			entry("payments.run.release", "Release payment runs")},
		"legal_entity": {entry("1000", "Acme GmbH"), entry("2000", "Acme LLC")},
		"role":         {entry("AP_CLERK", "Payables clerk")},
		// The assets', leases' and analytics' screens' kinds (lane las); the
		// plan categories are the agent runs' planning versions too (la).
		"asset":         {entry("100001", "CNC milling machine"), entry("7", "Hydraulic press"), entry("8", "Second press")},
		"plan_category": {entry("BUDGET", "Budget"), entry("FC1", "Forecast"), entry("PLAN", "Annual plan")},
		// The kinds of the fields that waited for one (lane lks). A group's
		// years and periods are its parent's; a tax number scheme, a language
		// tag and a model alias are named by their code.
		"item_key": {entry("BRACKET-M8", "Bracket M8"), entry("CHAIR-01", "Office chairs"), entry("EXTRA", "EXTRA"), entry("GONE-Y", "GONE-Y"),
			{Code: "Gone-Y", Name: "A blocked material", Inactive: gen.NewOptBool(true)}, entry("M-100", "Bolt M8"),
			{Code: "Old-Z", Name: "A blocked material", Inactive: gen.NewOptBool(true)}, entry("SERVICE", "SERVICE"), entry("WIDGET-X", "WIDGET-X"), entry("widget-x", "widget-x")},
		"group_fiscal_year":          {entry("2025", "2025-01-01/2025-12-31"), entry("2026", "2026-01-01/2026-12-31")},
		"group_fiscal_period":        {entry("2026-01", "2026-01-01/2026-01-31"), entry("2026-11", "2026-11-01/2026-11-30"), entry("2026-12", "2026-12-01/2026-12-31")},
		"group_account":              {entry("G1250", "Trade receivables"), entry("G4000", "Revenue")},
		"analytics_metric":           {entry("revenue", "Revenue"), entry("spend", "Spend")},
		"asset_class":                {entry("MACH", "Machinery"), entry("VEH", "Vehicles")},
		"number_range_document_type": {entry("journal_sa", "journal_sa"), entry("supplier_invoice", "supplier_invoice")},
		"tax_number_scheme": {scheme("AE_TIN", "TIN (e-invoicing)", "AE", false), scheme("AE_VAT_TRN", "VAT TRN", "AE", true),
			scheme("CA_GST_HST", "GST/HST number", "CA", true), scheme("CA_QST", "QST number", "CA", false)},
		"model_alias": {entry("erp-analytics", "erp-analytics"), entry("erp-close", "erp-close"), entry("erp-default", "erp-default"),
			entry("erp-extraction", "erp-extraction")},
	}}
	c.st = &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":       answer(200, meJSON(permissions...)),
		"GET /v1/lookups/": c.serve(),
	}}
	return c
}

// serve answers a kind's page as the API's lookup does.
func (c *lookupStub) serve() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		list, served := c.lists[strings.TrimPrefix(r.URL.Path, "/v1/lookups/")]
		if !served {
			answer(404, problemJSON(404, "lookup.unknown_kind"))(w, r)
			return
		}
		if strings.HasPrefix(strings.TrimPrefix(r.URL.Path, "/v1/lookups/"), "group_fiscal") && q.Get("group_code") != "ACME" {
			answer(422, problemJSON(422, "lookup.group_required"))(w, r) // a group's kind needs its group; another group is none here
			return
		}
		size, err := strconv.Atoi(q.Get("page_size"))
		if err != nil {
			answer(400, problemJSON(400, "request.invalid_page_size"))(w, r)
			return
		}
		page := &gen.LookupEntryPage{Items: []gen.LookupEntry{}}
		for _, e := range list {
			typed := strings.ToLower(q.Get("q"))
			if !strings.HasPrefix(strings.ToLower(e.Code), typed) && !strings.HasPrefix(strings.ToLower(e.Name), typed) {
				continue
			}
			if c := q.Get("country_code"); c != "" && e.CountryCode.Or("") != c {
				continue
			}
			if len(page.Items) == size {
				page.NextPageToken.SetTo("more")
				break
			}
			page.Items = append(page.Items, e)
		}
		body, _ := json.Marshal(page) // a page of entries always encodes
		answer(200, string(body))(w, r)
	}
}

// asked are the queries the API's lookup was sent, each as
// "company|q|page_size".
func (c *lookupStub) asked() []string {
	c.st.mu.Lock()
	defer c.st.mu.Unlock()
	var out []string
	for _, q := range c.st.queries {
		if q.Has("page_size") {
			out = append(out, q.Get("legal_entity_id")+"|"+q.Get("q")+"|"+q.Get("page_size"))
		}
	}
	return out
}

// asks is a lookup's address: the kind, what the field named exp holds,
// and more of the query.
func (c *lookupStub) asks(kind, typed string, more ...string) string {
	q := url.Values{ds.PickQuery: {"exp"}, "exp": {typed}, ui.FieldCompany: {c.company.String()}}
	for i := 0; i+1 < len(more); i += 2 {
		q.Set(more[i], more[i+1])
	}
	return ui.LookupPath(kind) + "?" + q.Encode()
}

// TestLookup: each kind answers the entries of the API's pick list of
// its kind, code and name, as options, in the API's order: those the API
// found for what was typed; a company's list asked without a company is
// empty; a drop-down's options start with its empty choice and keep the
// value held only when the list holds it; and the lists the workspace
// ships are searched here.
func TestLookup(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	_, b, _ := stubStack(t, c.st)
	opt := func(code, label string) string { return `<option value="` + code + `">` + label + `</option>` }
	for name, tc := range map[string]struct {
		path string
		want string
	}{
		"cost centers, nothing typed":         {c.asks(ui.LookupCostCenter, ""), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("CC-200", "CC-200 Sales") + opt("MKT", "MKT Events")},
		"cost centers by the start of a code": {c.asks(ui.LookupCostCenter, "cc-"), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("CC-200", "CC-200 Sales")},
		"cost centers by the start of a name": {c.asks(ui.LookupCostCenter, " mark "), opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;")},
		"cost centers, no match":              {c.asks(ui.LookupCostCenter, "zz"), ""},
		"cost centers without a company":      {c.asks(ui.LookupCostCenter, "cc", ui.FieldCompany, ""), ""},
		"profit centers":                      {c.asks(ui.LookupProfitCenter, "ret"), opt("PC1", "PC1 Retail")},
		"accounts":                            {c.asks(ui.LookupAccount, "100002"), opt("100002", "100002 Cash in hand")},
		"suppliers, nothing typed":            {c.asks(ui.LookupSupplier, ""), opt("BP100", "BP100 Acme Supplies") + opt("BP300", "BP300 Zed")},
		"suppliers by one character":          {c.asks(ui.LookupSupplier, "z"), opt("BP300", "BP300 Zed")},
		"employees by the start of a name":    {c.asks(ui.LookupEmployee, "sam"), opt("BP200", "BP200 Sam Sales and Partners Ltd")},
		"customers by a number":               {c.asks(ui.LookupCustomer, "BP1"), opt("BP100", "BP100 Acme Supplies")},
		"materials":                           {c.asks(ui.LookupMaterial, "bolt"), opt("M-100", "M-100 Bolt M8")},
		"units":                               {c.asks(ui.LookupUnit, "k"), opt("KG", "KG Kilogram")},
		"plants":                              {c.asks(ui.LookupPlant, ""), opt("P100", "P100 Main plant")},
		"storage locations":                   {c.asks(ui.LookupStorageLocation, ""), opt("P100/FG01", "P100/FG01 Finished goods")},
		"currencies, by name":                 {c.asks(ui.LookupCurrency, "can"), opt("CAD", "CAD Canadian Dollar")},
		"tax codes":                           {c.asks(ui.LookupTaxCode, ""), opt("A1", "A1 Output tax") + opt("P1", "P1 Input tax")},
		"input tax codes":                     {c.asks(ui.LookupInputTaxCode, ""), opt("P1", "P1 Input tax")},
		"expense types":                       {c.asks(ui.LookupExpenseType, "tr"), opt("TRAVEL", "TRAVEL Travel")},
		"countries, by name":                  {c.asks(ui.LookupCountry, "united a"), opt("AE", "AE United Arab Emirates")},
		"languages, by name":                  {c.asks(ui.LookupLanguage, "fra"), opt("gur", "gur Frafra")},
		"a drop-down's options, the value held": {c.asks(ui.LookupUnit, "KG", ds.PickChoose, ds.PickOptional),
			`<option value="">None</option>` + opt("EA", "EA Each") + `<option selected value="KG">KG Kilogram</option>`},
		"a drop-down's options, another company's value": {c.asks(ui.LookupCostCenter, "OLD", ds.PickChoose, ds.PickRequired),
			`<option selected value="">Choose</option>` + opt("CC-100", "CC-100 Marketing &lt;EMEA&gt;") + opt("CC-200", "CC-200 Sales") + opt("MKT", "MKT Events")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(tc.path)
			status(t, name, r, http.StatusOK)
			if r.body != tc.want {
				t.Errorf("got %s, want %s", r.body, tc.want)
			}
			if got := r.header.Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control: got %q, want no-store", got)
			}
		})
	}
}

// TestLookupAsksTheAPI: a search asks the API's lookup once, for the
// company's list, by what was typed (its first lookupLongest characters,
// cut between characters) and for lookupMatches matches; a drop-down
// asks for the whole list, a page of lookupPageSize, and the log says
// when the list is longer than that; a company's list asked without a
// company and a list the workspace ships ask nothing.
func TestLookupAsksTheAPI(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, b, _ := stubStack(t, c.st)
	long := strings.Repeat("é", lookupLongest+5)
	for _, path := range []string{c.asks(ui.LookupCostCenter, "cc"), c.asks(ui.LookupSupplier, long, ui.FieldCompany, ""),
		c.asks(ui.LookupExpenseType, "", ds.PickChoose, ds.PickRequired), c.asks(ui.LookupCostCenter, "cc", ui.FieldCompany, ""),
		c.asks(ui.LookupCountry, "ca")} {
		status(t, path, b.get(path), http.StatusOK)
	}
	want := []string{c.company.String() + "|cc|" + strconv.Itoa(lookupMatches), "|" + strings.Repeat("é", lookupLongest) + "|" + strconv.Itoa(lookupMatches),
		c.company.String() + "||" + strconv.Itoa(lookupPageSize)}
	if got := c.asked(); !slices.Equal(got, want) {
		t.Errorf("the API was asked %q, want %q", got, want)
	}
	if strings.Contains(s.logs.String(), "longer than a drop-down shows") {
		t.Errorf("a list read whole: got the log %s, want no word of a longer list", s.logs.String())
	}
	for i := range lookupMatches + 5 {
		c.lists["cost_center"] = append(c.lists["cost_center"], entry(fmt.Sprintf("X%03d", i), "Center"))
	}
	r := b.get(c.asks(ui.LookupCostCenter, "x"))
	if got := strings.Count(r.body, "<option"); r.status != http.StatusOK || got != lookupMatches {
		t.Errorf("a search with more matches: got %d and %d options, want 200 and %d", r.status, got, lookupMatches)
	}
	for i := range lookupPageSize {
		c.lists["expense_type"] = append(c.lists["expense_type"], entry(fmt.Sprintf("Z%04d", i), "Type"))
	}
	r = b.get(c.asks(ui.LookupExpenseType, "", ds.PickChoose, ds.PickRequired))
	if got := strings.Count(r.body, "<option"); r.status != http.StatusOK || got != lookupPageSize+1 {
		t.Errorf("a drop-down of a longer list: got %d and %d options, want 200 and the empty choice with %d", r.status, got, lookupPageSize)
	}
	holds(t, "the log", s.logs.String(), "a pick list is longer than a drop-down shows", "expense_type")
}

// TestLookupRefusals: a kind the workspace does not list is no page; a
// person without the lookup's permission is answered 403 and nothing,
// and so is one without the parties' permission asking for a party
// kind, the API not asked; a company that is no id 400; a list the API
// refuses or cannot answer 502, logged; and a person who is not signed
// in is sent to sign in.
func TestLookupRefusals(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, permLookupCodes)
	s, b, _ := stubStack(t, c.st)
	status(t, "an unknown kind", b.get(c.asks("no-such-list", "")), http.StatusNotFound)
	for name, kind := range map[string]string{"suppliers": ui.LookupSupplier, "customers": ui.LookupCustomer, "employees": ui.LookupEmployee} {
		r := b.get(c.asks(kind, ""))
		if r.status != http.StatusForbidden || r.body != "" {
			t.Errorf("%s, no permission for parties: got %d %q, want 403 and nothing", name, r.status, r.body)
		}
	}
	if got := c.asked(); len(got) != 0 {
		t.Errorf("not permitted: got the API asked %q, want no list read", got)
	}
	if r := b.get(c.asks(ui.LookupCostCenter, "", ui.FieldCompany, "x")); r.status != http.StatusBadRequest || r.body != "" {
		t.Errorf("a company that is no id: got %d %q, want 400 and nothing", r.status, r.body)
	}
	c.st.routes["GET /v1/lookups/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	if r := b.get(c.asks(ui.LookupCostCenter, "")); r.status != http.StatusBadGateway || r.body != "" {
		t.Errorf("refused by the API: got %d %q, want 502 and nothing", r.status, r.body)
	}
	holds(t, "the log", s.logs.String(), "a pick list could not be read", "listLookupEntries")
	c.st.routes["GET /v1/lookups/"] = rfqUnavailable
	status(t, "the list unanswered", b.get(c.asks(ui.LookupCurrency, "")), http.StatusBadGateway)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permReadCenters, permReadSuppliers, permLookupParties))
	for name, kind := range map[string]string{"cost centers": ui.LookupCostCenter, "currencies": ui.LookupCurrency, "suppliers": ui.LookupSupplier} {
		r := b.get(c.asks(kind, ""))
		if r.status != http.StatusForbidden || r.body != "" {
			t.Errorf("%s, the records' own read and not the lookup's: got %d %q, want 403 and nothing", name, r.status, r.body)
		}
	}
	status(t, "a list the workspace ships, no permission", b.get(c.asks(ui.LookupCountry, "ca")), http.StatusOK)
	c.st.routes["GET /v1/me"] = rfqUnavailable
	status(t, "the person unread", b.get(c.asks(ui.LookupCountry, "")), http.StatusServiceUnavailable)
	if r := s.browser().get(c.asks(ui.LookupCountry, "")); r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), "/login?") {
		t.Errorf("not signed in: got %d to %q, want 303 to the sign-in", r.status, r.location())
	}
}

// TestLookupCallsItsInventory: every kind's lookup calls only operations
// the route's inventory lists (Screens).
func TestLookupCallsItsInventory(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, b, _ := stubStack(t, c.st)
	router, err := gen.NewServer(gen.UnimplementedHandler{}, anyToken{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(c.st)
	t.Cleanup(srv.Close)
	rec := &recorded{next: http.DefaultTransport, router: router, ids: map[string]bool{}}
	if s.srv.API, err = NewAPI(srv.URL, &http.Client{Transport: rec}); err != nil {
		t.Fatal(err)
	}
	for kind := range lookupKinds() {
		status(t, kind, b.get(c.asks(kind, "a")), http.StatusOK)
		inventoried(t, "GET /lookups/{kind}", rec.take())
	}
}

// TestLookupSourcesAreServed: every kind of the API's the table names is
// one the contract's lookup names, so a row cannot ask for a list the
// API does not serve, and its party flag is the contract's.
func TestLookupSourcesAreServed(t *testing.T) {
	t.Parallel()
	named := apitest.LookupKinds(t)
	parties := []string{"business_partner", "customer", "employee", "supplier", "user"}
	for kind, src := range lookupSources {
		if src.shipped != nil {
			continue
		}
		if !slices.Contains(named, src.kind) {
			t.Errorf("%s: reads the API's kind %q, want one the contract names", kind, src.kind)
		}
		if got, want := src.party, slices.Contains(parties, src.kind); got != want {
			t.Errorf("%s: party %t, want %t: the API asks lookup.party.read of exactly the party kinds", kind, got, want)
		}
	}
}

// TestLookupLists: a form's drop-down is read with the form, for a
// company's list the company's; a kind the workspace does not list, a
// list the person may not read and one that could not be read leave the
// field typed, the last two saying so.
func TestLookupLists(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permLookupCodes: true}}
	if l := s.srv.lookupList(ctx, all, ui.LookupCostCenter, c.company); !l.Listed || l.Unread || len(l.Entries) != 3 || l.Entries[0] != (ds.Entry{Code: "CC-100", Name: "Marketing <EMEA>"}) {
		t.Errorf("a company's cost centers: got %+v, want the three, by code", l)
	}
	if l := s.srv.lookupList(ctx, all, ui.LookupCostCenter, uuid.Nil); !l.Listed || l.Unread || len(l.Entries) != 0 {
		t.Errorf("no company chosen: got %+v, want an empty list", l)
	}
	if l := s.srv.lookupList(ctx, all, ui.LookupCurrency, uuid.Nil); l.Unread || len(l.Entries) != 3 || l.Entries[1] != (ds.Entry{Code: "CAD", Name: "Canadian Dollar"}) {
		t.Errorf("the currencies: got %+v, want the API's three with their names", l)
	}
	if l := s.srv.lookupList(ctx, all, "no-such-list", c.company); l.Listed || l.Unread || l.Kind != "no-such-list" {
		t.Errorf("a kind not listed: got %+v, want it left typed", l)
	}
	if l := s.srv.lookupList(ctx, me{}, ui.LookupUnit, uuid.Nil); !l.Listed || !l.Unread || l.Entries != nil {
		t.Errorf("a person who may not read the lists: got %+v, want it unread and nothing read", l)
	}
	if l := s.srv.lookupOf(all, ui.LookupEmployee); !l.Listed || !l.Unread {
		t.Errorf("a person who may not read parties: got %+v, want the employees unread", l)
	}
	c.st.routes["GET /v1/lookups/"] = rfqUnavailable
	if l := s.srv.lookupList(ctx, all, ui.LookupUnit, uuid.Nil); !l.Listed || !l.Unread {
		t.Errorf("a list that could not be read: got %+v, want it unread", l)
	}
}

// TestLookupListsCarryInactive: an entry no longer chosen anew is read
// with its flag, by which a form's drop-down leaves it out, keeps it
// when the field holds it and a filter keeps it; a fiscal year without
// an open period, which a year-end is started for, is no such entry;
// the options a drop-down is answered when its company changes are a
// form's; and a form's search is answered the entries still chosen,
// a filter's every entry.
func TestLookupListsCarryInactive(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	retired := func(code, name string) gen.LookupEntry {
		return gen.LookupEntry{Code: code, Name: name, Inactive: gen.NewOptBool(true)}
	}
	c.lists["unit_of_measure"] = []gen.LookupEntry{entry("EA", "Each"), retired("GRO", "Gross"), entry("KG", "Kilogram")}
	c.lists["fiscal_year"] = []gen.LookupEntry{retired("2025", "2025-01-01/2025-12-31"), entry("2026", "2026-01-01/2026-12-31")}
	s, b, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permLookupCodes: true}}
	units := s.srv.lookupList(ctx, all, ui.LookupUnit, uuid.Nil)
	if len(units.Entries) != 3 || units.Entries[1] != (ds.Entry{Code: "GRO", Name: "Gross", Inactive: true}) || units.Entries[0].Inactive {
		t.Fatalf("the units: got %+v, want the three, the retired one flagged", units.Entries)
	}
	if got := len(units.Choose("", true, "").Options); got != 3 {
		t.Errorf("a form's drop-down: got %d options, want None and the two units still chosen", got)
	}
	if got := units.Choose("GRO", true, "").Options; len(got) != 4 || got[2].Value != "GRO" || !got[2].Selected {
		t.Errorf("a form's drop-down holding the retired unit: got %+v, want it kept in its place, chosen", got)
	}
	if got := len(units.Filter("", i18n.InvoicesStatusAll).Options); got != 4 {
		t.Errorf("a filter's drop-down: got %d options, want all and the three units", got)
	}
	if years := s.srv.lookupList(ctx, all, ui.LookupFiscalYear, c.company); len(years.Entries) != 2 || years.Entries[0].Inactive {
		t.Errorf("the fiscal years: got %+v, want the year without an open period offered as any other", years.Entries)
	}
	opt := func(code, label string) string { return `<option value="` + code + `">` + label + `</option>` }
	for name, tc := range map[string]struct {
		held string
		more []string
		want string
	}{
		"nothing held": {"", []string{ds.PickChoose, ds.PickOptional}, `<option selected value="">None</option>` + opt("EA", "EA Each") + opt("KG", "KG Kilogram")},
		"the retired held": {"GRO", []string{ds.PickChoose, ds.PickOptional},
			`<option value="">None</option>` + opt("EA", "EA Each") + `<option selected value="GRO">GRO Gross</option>` + opt("KG", "KG Kilogram")},
		"a form's search":   {"", []string{ds.PickForm, "1"}, opt("EA", "EA Each") + opt("KG", "KG Kilogram")},
		"a filter's search": {"", nil, opt("EA", "EA Each") + opt("GRO", "GRO Gross") + opt("KG", "KG Kilogram")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := b.get(c.asks(ui.LookupUnit, tc.held, tc.more...))
			status(t, name, r, http.StatusOK)
			if r.body != tc.want {
				t.Errorf("got %s, want %s", r.body, tc.want)
			}
		})
	}
}

// TestShippedLists: the countries and languages are named in the
// request's language, in English where CLDR has no names in it.
func TestShippedLists(t *testing.T) {
	t.Parallel()
	named := func(list []ds.Entry, code string) string {
		for _, e := range list {
			if e.Code == code {
				return e.Name
			}
		}
		return ""
	}
	cat, err := i18n.Load(false)
	if err != nil {
		t.Fatal(err)
	}
	french := i18n.With(context.Background(), cat.Match("fr-CA"))
	unnamed := i18n.With(context.Background(), i18n.Locale{Tag: language.MustParse("tlh")})
	for name, tc := range map[string]struct{ got, want string }{
		"a country, no locale":        {named(countries(context.Background()), "DE"), "Germany"},
		"a country, in French":        {named(countries(french), "DE"), "Allemagne"},
		"a country, no names in CLDR": {named(countries(unnamed), "AE"), "United Arab Emirates"},
		"a region that is no country": {named(countries(context.Background()), "001"), ""},
		"a language, no locale":       {named(languages(context.Background()), "ar"), "Arabic"},
		"a language, in French":       {named(languages(french), "ar"), "arabe"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", name, tc.got, tc.want)
		}
	} // A shipped list asked whole, as a drop-down asks: every entry, not
	// a search's first matches.
	var s *Server
	src := lookupSources[ui.LookupLanguage]
	whole, read := s.lookupEntries(context.Background(), src, lookupQuery{all: true})
	if want := len(languages(context.Background())); !read || len(whole) != want || want <= lookupMatches {
		t.Errorf("the languages asked whole: got %d read %t, want all %d, more than a search's %d", len(whole), read, want, lookupMatches)
	}
	if first, _ := s.lookupEntries(context.Background(), src, lookupQuery{}); len(first) != lookupMatches {
		t.Errorf("the languages searched: got %d, want the first %d", len(first), lookupMatches)
	}
}
