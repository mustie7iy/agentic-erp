package web

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the ledger and close screens (lookup roll-out,
// Finance) against a stubbed API: what each page reads of the API's
// lookup, what its fields offer, and what a send or a filter finds
// through it.

// ledgerPickStub is the API of Toronto's and Dubai's companies
// (todayStub) with the lookup's lists, every other list empty, for a
// person who holds the permissions given and the lookup's own unless
// bare. picked are the ids of the entries a send names.
type ledgerPickStub struct {
	st             *stubbed
	lists          *lookupStub
	toronto, dubai uuid.UUID
	picked         map[string]uuid.UUID
	kinds          atomic.Pointer[[]string]
}

// ledgerPermissions are what the lane's pages ask, the lookup's aside.
var ledgerPermissions = []string{permReadEntries, permParkEntries, permReadCompanies, permReadPeriods, permReadRates, permMaintainRates,
	permReadCloses, permManageCloses, permCarryRun, permPostClearings, permReadRegistrations}

func newLedgerPickStub(t *testing.T, permissions ...string) *ledgerPickStub {
	t.Helper()
	c := &ledgerPickStub{toronto: uuid.New(), dubai: uuid.New(), lists: newLookupStub(t), picked: map[string]uuid.UUID{}}
	for kind, codes := range map[string][]string{"account": {"100001", "100002"}, "cost_center": {"CC-100"}, "profit_center": {"PC1"},
		"segment": {"S1"}, "business_partner": {"BP100", "BP400"}, "supplier": {"BP100"}} {
		for i, e := range c.lists.lists[kind] {
			if slices.Contains(codes, e.Code) {
				c.picked[kind+" "+e.Code] = uuid.New()
				c.lists.lists[kind][i].ID = gen.NewOptUUID(c.picked[kind+" "+e.Code])
			}
		}
	}
	c.st = todayStub(c.toronto, c.dubai, nil)
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permissions...))
	c.st.routes["GET /v1/"] = answer(200, `{"items":[]}`)
	c.st.routes["GET /v1/close-calendar"] = answerOf(t, &gen.CloseCalendar{LegalEntityID: c.toronto, FiscalYear: 2026, LedgerCode: "0L", LedgerName: "Leading ledger",
		Weekend: []string{"saturday"}, Periods: []gen.CloseCalendarPeriod{}})
	c.st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		c.st.mu.Lock()
		kinds := []string{}
		if read := c.kinds.Load(); read != nil {
			kinds = *read
		}
		kinds = append(slices.Clone(kinds), strings.TrimPrefix(r.URL.Path, "/v1/lookups/")+"|"+c.name(r.URL.Query().Get("legal_entity_id"))+"|"+r.URL.Query().Get("q"))
		c.kinds.Store(&kinds)
		c.st.mu.Unlock()
		c.lists.serve()(w, r)
	}
	return c
}

// name is the company's name in what the stub records: toronto, dubai,
// or the text itself.
func (c *ledgerPickStub) name(company string) string {
	switch company {
	case c.toronto.String():
		return "toronto"
	case c.dubai.String():
		return "dubai"
	}
	return company
}

// read are the lists asked for since the last call, as
// "kind|company|q", sorted.
func (c *ledgerPickStub) read() []string {
	kinds := c.kinds.Swap(nil)
	if kinds == nil {
		return nil
	}
	out := slices.Clone(*kinds)
	slices.Sort(out)
	return out
}

// in is the path with Toronto's company named.
func (c *ledgerPickStub) in(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + ui.FieldCompany + "=" + c.toronto.String()
}

// TestLedgerPagesOfferTheirLists: each page of the ledger and close
// screens reads the lists its fields choose from, of the company its
// form or filter is for, under the lookup's permissions, and offers
// them: a drop-down of the fiscal years (a company's with their days; a
// filter of every company, the years the companies hold, each once),
// of the period numbers (a year's with their days), of the currencies,
// the document types and the tax authorities, and searches of the
// suppliers, partners, accounts and centers, for which nothing is read
// until the person types.
func TestLedgerPagesOfferTheirLists(t *testing.T) {
	t.Parallel()
	c := newLedgerPickStub(t, append(slices.Clone(ledgerPermissions), lookupPermissions...)...)
	_, b, _ := stubStack(t, c.st)
	for name, tc := range map[string]struct {
		path     string
		read     []string
		controls map[string][]string
		holds    []string
	}{
		"exchange rates": {ui.ExchangeRatesPath, []string{"currency||"}, map[string][]string{
			"rates-from": {`<select`, `data-erp-pick="list"`}, "rates-to": {`<select`}}, []string{`<option selected value="">All</option>`, `<option value="AED">AED UAE Dirham</option>`}},
		"a new rate": {ui.ExchangeRatesPath + "/new", []string{"currency||"}, map[string][]string{
			"rate-from": {`<select`, `aria-required="true"`}, "rate-to": {`<select`}}, []string{`<option value="CAD">CAD Canadian Dollar</option>`}},
		"the periods": {c.in("/close"), []string{"fiscal_year|toronto|"}, map[string][]string{
			"periods-year": {`<select`, `hx-get="/lookups/fiscal-year"`, `hx-include="#periods-company"`}}, []string{`2025 2025-01-01/2025-12-31</option>`}},
		"the closes of every company": {ui.ClosingPath, []string{"fiscal_period|dubai|", "fiscal_year|dubai|", "fiscal_year|dubai|", "fiscal_year|toronto|"},
			map[string][]string{"closes-year": {`<select`, `data-erp-pick="list"`}, "start-year": {`<select`, `hx-include="#start-company"`},
				"start-period": {`<select`, `data-erp-pick="list"`}},
			[]string{`<option value="2025">2025</option>`, `<option value="2026">2026 2026-01-01/2026-12-31</option>`, `<option value="12">12</option>`,
				`<option value="13">13</option>`}},
		"the calendar": {c.in(ui.ClosingPath + "/calendar"), []string{"fiscal_year|toronto|"}, map[string][]string{"calendar-year": {`<select`}}, nil},
		"the year-end closes": {c.in("/year-end"), []string{"fiscal_year|toronto|", "fiscal_year|toronto|"}, map[string][]string{
			"year-end-filter-year": {`<select`}, "year-end-start-year": {`<select`, `hx-include="#year-end-start-company"`}}, nil},
		"the carry-forwards": {"/carry-forwards", []string{"fiscal_year|dubai|", "fiscal_year|dubai|", "fiscal_year|toronto|"}, map[string][]string{
			"carry-filter-year": {`<select`}, "carry-run-year": {`<select`}}, []string{`<option selected value="">All</option>`}},
		"the trial balance": {c.in(ui.TrialBalancePath + "?fiscal_year=2026"), []string{"fiscal_period|toronto|", "fiscal_year|toronto|"}, map[string][]string{
			"report-year": {`<select`, `hx-include="#report-company"`}, "report-period": {`<select`}},
			[]string{`<option value="1">1 2026-01-01/2026-01-31</option>`, `<option value="13">13 2026-12-31/2026-12-31</option>`, `<option selected value="">All</option>`}},
		"the open items": {c.in("/reports/open-items"), nil, map[string][]string{
			"items-supplier": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`}}, nil},
		"a clearing": {c.in("/clearings/new"), nil, map[string][]string{
			"clearing-partner": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/partner"`}}, nil},
		"the tax registrations": {ui.TaxPath, []string{"tax_authority||"}, map[string][]string{"tax-authority": {`<select`, `data-erp-pick="list"`}},
			[]string{`<option selected value="">All</option>`, `<option value="CRA">CRA</option>`}},
		"a new entry": {c.in(ui.NewEntryPath), []string{"currency||", "journal_document_type|toronto|", "segment||", "tax_code|toronto|", "tax_jurisdiction|toronto|",
			"unit_of_measure||"}, map[string][]string{
			"entry-doctype": {`<select`, `data-erp-pick="list"`}, "entry-currency": {`<select`, `data-erp-pick="list"`},
			"line-1-line_account":       {`data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#entry-form [name=legal_entity_id]"`},
			"line-1-line_cost_center":   {`hx-get="/lookups/cost-center"`},
			"line-1-line_profit_center": {`hx-get="/lookups/profit-center"`}, "line-1-line_partner": {`hx-get="/lookups/partner"`},
			"line-1-line_segment": {`data-erp-pick="search"`, `list="entry-segments"`}, "line-1-line_tax_code": {`list="entry-tax-codes"`},
			"line-1-line_tax_jurisdiction": {`list="entry-tax-areas"`}, "line-2-line_unit": {`list="entry-units"`}},
			[]string{`<option selected value="CAD">CAD Canadian Dollar</option>`, `<option value="AB">AB</option>`, `id="entry-segments"><option value="S1">S1 Retail</option>`,
				`id="entry-tax-codes"><option value="A1">A1 Output tax</option>`, `id="entry-tax-areas"><option value="CA-ON">CA-ON</option>`,
				`id="entry-units"><option value="EA">EA Each</option>`}},
	} {
		c.read()
		r := b.get(tc.path)
		status(t, name, r, http.StatusOK)
		if got := c.read(); !slices.Equal(got, tc.read) {
			t.Errorf("%s: got the lists %q read, want %q", name, got, tc.read)
		}
		for id, wants := range tc.controls {
			if !strings.Contains(r.body, ` id="`+id+`"`) {
				t.Errorf("%s: got no control %s in the page", name, id)
				continue
			}
			got := controlOf(t, r.body, id)
			for _, want := range wants {
				if !strings.Contains(got, want) {
					t.Errorf("%s, %s: got %s, want %s in it", name, id, got, want)
				}
			}
		}
		for _, want := range tc.holds {
			if !strings.Contains(r.body, want) {
				t.Errorf("%s: got no %s in the page", name, want)
			}
		}
	}
	if body := b.get(c.in(ui.NewEntryPath)).body; strings.Contains(body, `id="entry-accounts"`) {
		t.Error("a new entry: got the accounts drawn as a list, want them searched")
	}
}

// TestLedgerListsThatLeaveAFieldTyped: a list that holds nothing leaves
// its field as it was, typed, since a drop-down of nothing chooses
// nothing: a company without periods, a filter of every company among
// more companies than the years are read for (no list is read), and a
// company that numbers no document type. A person without the lookup's
// permission, or whom the API refuses a company's list, types the
// field, which says so in a form and stays as it was in a filter bar,
// and nothing is read for the first.
func TestLedgerListsThatLeaveAFieldTyped(t *testing.T) {
	t.Parallel()
	c := newLedgerPickStub(t, append(slices.Clone(ledgerPermissions), lookupPermissions...)...)
	_, b, _ := stubStack(t, c.st)
	typed := func(what, body, id string, hinted bool) {
		t.Helper()
		got := controlOf(t, body, id)
		if !strings.Contains(got, "<input") || strings.Contains(got, `data-erp-pick="typed"`) != hinted {
			t.Errorf("%s: got %s %s, want a typed field (said unreadable: %v)", what, id, got, hinted)
		}
	}
	c.lists.lists["fiscal_year"], c.lists.lists["fiscal_period"], c.lists.lists["journal_document_type"] = nil, nil, nil
	typed("a company without periods", b.get(c.in("/close")).body, "periods-year", false)
	closes := b.get(ui.ClosingPath).body
	for _, id := range []string{"closes-year", "start-year", "start-period"} {
		typed("companies without periods", closes, id, false)
	}
	typed("a company that numbers no document type", b.get(c.in(ui.NewEntryPath)).body, "entry-doctype", false)

	c.lists.lists["fiscal_year"] = []gen.LookupEntry{entry("2026", "2026-01-01/2026-12-31")}
	many := make([]string, maxYearCompanies+1)
	for i := range many {
		many[i] = companyJSON(uuid.New(), fmt.Sprint(5000+i), fmt.Sprint("Company ", i), "CA", "CAD")
	}
	c.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+strings.Join(many, ",")+`]}`)
	c.read()
	typed("more companies than the years are read for", b.get("/carry-forwards").body, "carry-filter-year", false)
	if got := c.read(); len(got) != 1 || !strings.HasPrefix(got[0], "fiscal_year|") {
		t.Errorf("more companies than the years are read for: got %q read, want the run form's company's years alone", got)
	}
	delete(c.st.routes, "GET /v1/legal-entities")
	c.st.routes["GET /v1/legal-entities"] = answer(200, `{"items":[`+companyJSON(c.toronto, "3000", "Maple Ltd", "CA", "CAD")+`,`+
		companyJSON(c.dubai, "4000", "Acme FZE", "AE", "AED")+`]}`)

	c.st.routes["GET /v1/lookups/fiscal_year"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("legal_entity_id") == c.dubai.String() {
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
			return
		}
		c.lists.serve()(w, r)
	}
	refused := b.get(ui.ClosingPath)
	typed("a company's years refused", refused.body, "closes-year", false)
	typed("a company's years refused", refused.body, "start-period", false)
	delete(c.st.routes, "GET /v1/lookups/fiscal_year")

	c.st.routes["GET /v1/me"] = answer(200, meJSON(ledgerPermissions...))
	c.read()
	for path, ids := range map[string]struct{ form, bar []string }{ui.ExchangeRatesPath: {nil, []string{"rates-from"}}, c.in("/close"): {nil, []string{"periods-year"}},
		ui.ClosingPath:                {[]string{"start-year", "start-period"}, []string{"closes-year"}},
		ui.ExchangeRatesPath + "/new": {[]string{"rate-from", "rate-to"}, nil},
		c.in(ui.TrialBalancePath):     {nil, []string{"report-year", "report-period"}}, ui.TaxPath: {nil, []string{"tax-authority"}},
		c.in("/clearings/new"): {nil, []string{"clearing-partner"}},
		c.in(ui.NewEntryPath):  {[]string{"entry-doctype", "entry-currency", "line-1-line_account", "line-1-line_segment", "line-1-line_unit"}, nil}} {
		body := b.get(path).body
		for _, id := range ids.form {
			typed("a form without the lookup's permission, "+path, body, id, true)
		}
		for _, id := range ids.bar {
			typed("a filter without the lookup's permission, "+path, body, id, false)
		}
	}
	if got := c.read(); len(got) != 0 {
		t.Errorf("without the lookup's permission: got %q read, want nothing", got)
	}
}

// TestEntrySendsWhatWasPicked: a person who holds the lookup's
// permissions and no read of the accounts, the centers, the segments or
// the partners parks an entry with what the lists offered: each line's
// account, cost center, profit center, segment and partner are found by
// their codes through the API's lookup, whose entries carry the ids the
// entry takes, and the records' own lists are not read. A code the list
// does not hold, and one the list holds without an id, say so on the
// field; a list the API refuses says that; nothing is sent then.
func TestEntrySendsWhatWasPicked(t *testing.T) {
	t.Parallel()
	c := newLedgerPickStub(t, permReadEntries, permParkEntries, permReadCompanies, permLookupCodes, permLookupParties)
	var own atomic.Int32
	for _, route := range []string{"GET /v1/accounts", "GET /v1/cost-centers", "GET /v1/profit-centers", "GET /v1/segments", "GET /v1/business-partners"} {
		c.st.routes[route] = func(w http.ResponseWriter, r *http.Request) {
			own.Add(1)
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
		}
	}
	var got sentCall
	c.st.routes["POST /v1/"] = receive(&got, 503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, c.st)
	form := func(lines ...typedLine) response {
		t.Helper()
		v := withLines(formValues(b.get(c.in(ui.NewEntryPath)).page(t).form(ui.NewEntryPath)), lines...)
		return b.do(http.MethodPost, ui.NewEntryPath, v)
	}
	r := form(typedLine{account: "100001", amount: "10.00", cost: "cc-100", profit: "PC1", segment: "S1", partner: "BP100"},
		typedLine{account: "100002", amount: "-10.00"})
	if got.body == "" {
		t.Fatalf("got nothing sent (%d: %s), want the entry sent to be parked", r.status, r.page(t).mainText())
	}
	for field, picked := range map[string]string{"account_id": "account 100001", "cost_center_id": "cost_center CC-100", "profit_center_id": "profit_center PC1",
		"segment_id": "segment S1", "partner_id": "business_partner BP100"} {
		if want := fmt.Sprintf(`%q:%q`, field, c.picked[picked]); !strings.Contains(got.body, want) {
			t.Errorf("got %s sent, want %s in it", got.body, want)
		}
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the accounts, centers, segments or partners read %d times, want none: the lookup finds what was picked", n)
	}
	got = sentCall{}
	for name, tc := range map[string]struct {
		line typedLine
		says string
	}{
		"an account the list does not hold":    {typedLine{account: "999999", amount: "10.00"}, "account"},
		"a partner the list holds without id":  {typedLine{account: "100001", amount: "10.00", partner: "BP400X"}, "partner"},
		"a cost center the list holds unnamed": {typedLine{account: "100001", amount: "10.00", cost: "MKT"}, "cost center"},
	} {
		r := form(tc.line, typedLine{account: "100002", amount: "-10.00"})
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, strings.ToLower(r.page(t).mainText()), tc.says)
	}
	c.st.routes["GET /v1/lookups/segment"] = answer(403, problemJSON(403, "identity.permission_missing"))
	r = form(typedLine{account: "100001", amount: "10.00", segment: "S1"}, typedLine{account: "100002", amount: "-10.00"})
	status(t, "the segments' list refused", r, http.StatusUnprocessableEntity)
	if got.body != "" {
		t.Errorf("a line that is wrong: got %s sent, want nothing sent", got.body)
	}
}

// TestPartnerPickedFilters: the open items' supplier and a clearing's
// partner, picked from their lists, are found through the API's lookup
// by a person who reads it, whose items are then asked for by the
// partner's id, and named with number and name; no partner is read by
// the partners' own list. A number the list does not hold, one longer
// than any, a list the API refuses and one it cannot answer each say so
// and ask for no items of every partner.
func TestPartnerPickedFilters(t *testing.T) {
	t.Parallel()
	c := newLedgerPickStub(t, append(slices.Clone(ledgerPermissions), lookupPermissions...)...)
	var own atomic.Int32
	c.st.routes["GET /v1/business-partners"] = func(w http.ResponseWriter, r *http.Request) {
		own.Add(1)
		answer(200, `{"items":[]}`)(w, r)
	}
	var asked atomic.Pointer[string]
	c.st.routes["GET /v1/open-items"] = func(w http.ResponseWriter, r *http.Request) {
		partner := r.URL.Query().Get("partner_id")
		asked.Store(&partner)
		answer(200, `{"items":[]}`)(w, r)
	}
	_, b, _ := stubStack(t, c.st)
	for name, tc := range map[string]struct{ path, picked string }{
		"the open items' supplier": {c.in("/reports/open-items?" + ui.FieldSupplier + "=bp100"), "supplier BP100"},
		"a clearing's partner":     {c.in("/clearings/new?" + ui.FieldPartner + "=BP400"), "business_partner BP400"},
	} {
		asked.Store(nil)
		r := b.get(tc.path)
		status(t, name, r, http.StatusOK)
		if got := asked.Load(); got == nil || *got != c.picked[tc.picked].String() {
			t.Errorf("%s: got the items asked for of %v, want of the partner picked, %s", name, got, c.picked[tc.picked])
		}
	}
	holds(t, "the open items' supplier", b.get(c.in("/reports/open-items?"+ui.FieldSupplier+"=bp100")).page(t).mainText(), "BP100 Acme Supplies")
	if n := own.Load(); n != 0 {
		t.Errorf("got the partners read %d times, want none: the lookup finds who was picked", n)
	}
	path := func(number string) string { return c.in("/reports/open-items?" + ui.FieldSupplier + "=" + number) }
	asked.Store(nil)
	for name, tc := range map[string]struct {
		number string
		route  http.HandlerFunc
		says   string
	}{
		"a number the list does not hold": {"BP9", nil, "No supplier has this number"},
		"a number longer than any":        {strings.Repeat("9", lookupLongestCode+1), nil, "No supplier has this number"},
		"the list refused":                {"BP100", answer(403, problemJSON(403, "identity.permission_missing")), "may not"},
		"the list not answered":           {"BP100", answer(503, problemJSON(503, "platform.unavailable")), "could not"},
	} {
		if tc.route != nil {
			c.st.routes["GET /v1/lookups/supplier"] = tc.route
		}
		r := b.get(path(tc.number))
		holds(t, name, r.page(t).mainText(), tc.says)
		delete(c.st.routes, "GET /v1/lookups/supplier")
	}
	if got := asked.Load(); got != nil {
		t.Errorf("a supplier not found: got the items asked for (of %q), want none asked", *got)
	}
}

// TestPeriodNumbers: the period numbers out of the API's entries, which
// name a period with its year: a year's periods by number with their
// days, the other years' left out; with no year every number the years
// hold, once and unnamed; an entry that is no period of a year is left
// out. A form's company is the one chosen, else the first offered, else
// none.
func TestPeriodNumbers(t *testing.T) {
	t.Parallel()
	entries := []ds.Entry{{Code: "2026-10", Name: "October"}, {Code: "2026-02", Name: "February"}, {Code: "2025-02", Name: "February 2025"},
		{Code: "2025-12", Name: "December 2025"}, {Code: "2026"}, {Code: "2026-Q1"}}
	for name, tc := range map[string]struct {
		year string
		want []ds.Entry
	}{
		"a year's":       {"2026", []ds.Entry{{Code: "2", Name: "February"}, {Code: "10", Name: "October"}}},
		"another's":      {"2025", []ds.Entry{{Code: "2", Name: "February 2025"}, {Code: "12", Name: "December 2025"}}},
		"every year's":   {"", []ds.Entry{{Code: "2"}, {Code: "10"}, {Code: "12"}}},
		"a year of none": {"1999", []ds.Entry{}},
	} {
		if got := periodNumbers(entries, tc.year); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
	for name, tc := range map[string]struct {
		options []ui.Option
		want    string
	}{
		"the one chosen":    {[]ui.Option{{Value: "a"}, {Value: "b", Selected: true}}, "b"},
		"the first offered": {[]ui.Option{{Value: "a"}, {Value: "b"}}, "a"},
		"none":              {nil, ""},
	} {
		if got := formCompany(tc.options); got != tc.want {
			t.Errorf("a form's company, %s: got %q, want %q", name, got, tc.want)
		}
	}
}
