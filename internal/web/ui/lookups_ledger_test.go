package ui

import (
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The pick lists of the ledger and close screens (lookup roll-out,
// Finance): each form and filter drawn with its lists, as a person who
// reads them sees it. journalComponents takes them in, so the guard of
// typed fields (TestFixedFieldsArePickLists) sees every field picked.

// The lists the samples hold.
var (
	pickYears      = Lookup{Kind: LookupFiscalYear, Listed: true, Entries: []ds.Entry{{Code: "2025", Name: "2025-01-01/2025-12-31"}, {Code: "2026", Name: "2026-01-01/2026-12-31"}}}
	pickPeriods    = Lookup{Kind: LookupFiscalPeriod, Listed: true, Entries: []ds.Entry{{Code: "1"}, {Code: "2"}, {Code: "3"}}}
	pickCurrencies = Lookup{Kind: LookupCurrency, Listed: true, Entries: []ds.Entry{{Code: "CAD", Name: "Canadian Dollar"}, {Code: "EUR", Name: "Euro"}}}
	pickUnread     = Lookup{Kind: LookupFiscalYear, Listed: true, Unread: true}
)

// entryPicks are the entry form's lists, each read.
func entryPicks() EntryPicks {
	return EntryPicks{DocTypes: listedOf(LookupDocumentType, ds.Entry{Code: "SA"}, ds.Entry{Code: "AB"}), Currency: pickCurrencies,
		Accounts: listedOf(LookupAccount), CostCenters: listedOf(LookupCostCenter), ProfitCenters: listedOf(LookupProfitCenter),
		Partners: listedOf(LookupPartner), Segments: listedOf(LookupSegment, ds.Entry{Code: "S1", Name: "Retail"}),
		TaxCodes: listedOf(LookupTaxCode, ds.Entry{Code: "A1", Name: "Output tax"}),
		TaxAreas: listedOf(LookupTaxJurisdiction, ds.Entry{Code: "CA-ON"}), Units: listedOf(LookupUnit, ds.Entry{Code: "EA", Name: "Each"})}
}

// pickedEntryForm is the entry form with its lists: a new entry's, or a
// parked one's change.
func pickedEntryForm(edit bool) EntryForm {
	f := EntryForm{Action: NewEntryPath, CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, DocType: "SA", Currency: "EUR",
		Local: "EUR", Lines: []LineInput{{No: 1, Account: "100001", TaxCode: "A1"}, {No: 2}}, Picks: entryPicks()}
	if edit {
		f.Edit, f.Action, f.CompanyID, f.Local = true, "/journal/parked/p1/edit", "c1", ""
	}
	return f
}

// ledgerPickComponents are the lane's forms and filters with their lists.
func ledgerPickComponents() map[string]templ.Component {
	companies := []Option{{Value: "c1", Text: "Acme", Selected: true}}
	start := YearEndStart{CSRF: "c", Key: "k", Companies: companies, Year: "2026", Years: pickYears}
	ledger := func(action string) LedgerFilters {
		return LedgerFilters{Action: action, Companies: companies, Year: "2026", Period: "2", Years: pickYears, Periods: pickPeriods}
	}
	return map[string]templ.Component{
		"picked rates":           ratesPage(RateList{Filters: RateFilters{From: "EUR", Currency: pickCurrencies}}),
		"picked rate form":       rateFormPage(RateForm{CSRF: "c", Key: "k", From: "EUR", Currency: pickCurrencies}),
		"picked periods":         periodFilters(PeriodFilters{Companies: companies, Year: "2026", Years: pickYears}),
		"picked calendar":        calendarFilters(CalendarFilters{Companies: companies, Year: "2026", Years: pickYears}),
		"picked closes":          closeFilters(CloseFilters{Companies: companies, Year: "2025", Years: pickYears}),
		"picked close start":     closeStartForm(CloseStartForm{CSRF: "c", Key: "k", Companies: companies, Year: "2026", Period: "3", Years: pickYears, Periods: pickPeriods}),
		"picked year closes":     yearEndFilters(YearEndPath, YearEndPath, "year-end", YearEndFilters{Companies: companies, Years: pickYears}),
		"picked carry-forwards":  yearEndFilters(CarryForwardsPath, CarryForwardsPath, "carry", YearEndFilters{Companies: companies, Year: "2026", Years: pickYears}),
		"picked year-end start":  yearEndStartForm(start, YearEndStartPath, "year-end-start", i18n.YearEndStartTitle, i18n.YearEndStartLead, i18n.YearEndStartSubmit),
		"picked carry run":       yearEndStartForm(start, CarryRunPath, "carry-run", i18n.YearEndCarryRunTitle, i18n.YearEndCarryRunLead, i18n.YearEndCarryRunSubmit),
		"picked trial balance":   ledgerFilters(ledger(TrialBalancePath)),
		"picked reconciliation":  ledgerFilters(ledger(LedgerReconPath)),
		"picked account":         ledgerFilters(ledger("/accounts/1")),
		"picked open items":      itemFilters(ItemFilters{Companies: companies, Supplier: "BP1", SupplierList: listedOf(LookupSupplier)}),
		"picked registrations":   taxFilters(TaxFilters{Companies: companies, Authority: "CRA", Authorities: listedOf(LookupTaxAuthority, ds.Entry{Code: "CRA"}, ds.Entry{Code: "FTA"})}),
		"picked clearing":        clearingFilters(ClearingForm{Companies: companies, Partner: "BP1", Partners: listedOf(LookupPartner)}),
		"picked entry form":      entryFormOf(pickedEntryForm(false)),
		"picked entry change":    entryFormOf(pickedEntryForm(true)),
		"picked entry lines":     EntryLinesSwap(pickedEntryForm(false)),
		"unread rates":           ratesPage(RateList{Filters: RateFilters{From: "EUR", Currency: pickUnread}}),
		"unread close start":     closeStartForm(CloseStartForm{CSRF: "c", Key: "k", Companies: companies, Year: "2026", Years: pickUnread, Periods: pickUnread}),
		"unread open items":      itemFilters(ItemFilters{Companies: companies, SupplierList: pickUnread}),
		"unread open items read": itemFilters(ItemFilters{Companies: companies, Suppliers: true, SupplierList: pickUnread}),
	}
}

// TestLedgerPickLists: on the ledger and close screens no code of a
// known list is typed by a person who reads the list. A currency, a
// fiscal year, a period, a document type and a tax authority are
// drop-downs; a filter's empty choice is every entry, a form's says to
// choose; a year in a form is asked for again when the company changes.
// A supplier, a partner and a line's account, cost center and profit
// center are searched; a line's segment, tax code, tax jurisdiction and
// unit come from a list drawn once for the column. A person who may not
// read a list types the field, which says so in a form; a filter bar's
// field stays as it was, without the words, so the bar keeps its line.
func TestLedgerPickLists(t *testing.T) {
	t.Parallel()
	pages := map[string]string{}
	for name, c := range ledgerPickComponents() {
		pages[name] = markup(t, c)
	}
	for _, tc := range []struct {
		page, id string
		wants    []string
	}{
		{"picked rates", "rates-from", []string{`<select`, `data-erp-pick="list"`, `name="from_currency"`}},
		{"picked rates", "rates-to", []string{`<select`, `data-erp-pick="list"`}},
		{"picked rate form", "rate-from", []string{`<select`, `data-erp-pick="list"`, `aria-required="true"`, `translate="no"`}},
		{"picked rate form", "rate-to", []string{`<select`, `data-erp-pick="list"`}},
		{"picked periods", "periods-year", []string{`<select`, `hx-get="/lookups/fiscal-year"`, `hx-trigger="change from:#periods-company"`, `&#34;choose&#34;:&#34;required&#34;`}},
		{"picked calendar", "calendar-year", []string{`<select`, `hx-include="#calendar-company"`}},
		{"picked closes", "closes-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked close start", "start-year", []string{`<select`, `hx-include="#start-company"`, `aria-required="true"`}},
		{"picked close start", "start-period", []string{`<select`, `data-erp-pick="list"`, `aria-describedby="start-period-help"`}},
		{"picked year closes", "year-end-filter-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked carry-forwards", "carry-filter-year", []string{`<select`, `data-erp-pick="list"`}},
		{"picked year-end start", "year-end-start-year", []string{`<select`, `hx-include="#year-end-start-company"`}},
		{"picked carry run", "carry-run-year", []string{`<select`, `hx-include="#carry-run-company"`}},
		{"picked trial balance", "report-year", []string{`<select`, `hx-include="#report-company"`}},
		{"picked trial balance", "report-period", []string{`<select`, `data-erp-pick="list"`}},
		{"picked open items", "items-supplier", []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`, `value="BP1"`, `autocomplete="off"`}},
		{"picked registrations", "tax-authority", []string{`<select`, `data-erp-pick="list"`}},
		{"picked clearing", "clearing-partner", []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/partner"`}},
		{"picked entry form", "entry-doctype", []string{`<select`, `data-erp-pick="list"`, `translate="no"`}},
		{"picked entry form", "entry-currency", []string{`<select`, `data-erp-pick="list"`, `aria-describedby="entry-currency-help"`}},
		{"picked entry change", "entry-currency", []string{`<select`, `data-erp-pick="list"`}},
		{"picked entry form", "line-1-line_account", []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#entry-form [name=legal_entity_id]"`,
			`list="line-1-line_account-list"`}},
		{"picked entry form", "line-2-line_cost_center", []string{`data-erp-pick="search"`, `hx-get="/lookups/cost-center"`}},
		{"picked entry form", "line-2-line_profit_center", []string{`data-erp-pick="search"`, `hx-get="/lookups/profit-center"`}},
		{"picked entry form", "line-1-line_partner", []string{`data-erp-pick="search"`, `hx-get="/lookups/partner"`}},
		{"picked entry form", "line-1-line_segment", []string{`<input`, `data-erp-pick="search"`, `list="entry-segments"`}},
		{"picked entry form", "line-1-line_tax_code", []string{`data-erp-pick="search"`, `list="entry-tax-codes"`, `value="A1"`}},
		{"picked entry form", "line-1-line_tax_jurisdiction", []string{`data-erp-pick="search"`, `list="entry-tax-areas"`}},
		{"picked entry form", "line-1-line_unit", []string{`data-erp-pick="search"`, `list="entry-units"`}},
		{"picked entry lines", "line-2-line_account", []string{`data-erp-pick="search"`, `hx-get="/lookups/account"`}},
		{"unread rates", "rates-from", []string{`<input`, `maxlength="3"`, `aria-describedby="rates-from-help"`}},
		{"unread close start", "start-year", []string{`<input`, `data-erp-pick="typed"`, `inputmode="numeric"`, `aria-required="true"`}},
		{"unread close start", "start-period", []string{`<input`, `data-erp-pick="typed"`}},
		{"unread open items read", "items-supplier", []string{`<input`, `name="supplier"`}},
	} {
		got := field(t, pages[tc.page], tc.id)
		for _, want := range tc.wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s, %s: got %s, want %s in it", tc.page, tc.id, got, want)
			}
		}
	}
	for page, wants := range map[string][]string{
		"picked rates":         {`<option value="">All</option>`, `<option selected value="EUR">EUR Euro</option>`},
		"picked rate form":     {`<option value="">Choose</option>`, `<option value="CAD">CAD Canadian Dollar</option>`},
		"picked closes":        {`<option value="">All</option>`, `<option selected value="2025">2025 2025-01-01/2025-12-31</option>`},
		"picked close start":   {`<option selected value="3">3</option>`, `A regular period, 1 to 12.`},
		"picked year closes":   {`<option selected value="">All</option>`},
		"picked trial balance": {`<option value="">All</option>`, `<option selected value="2">2</option>`, `<option selected value="2026">`},
		"picked registrations": {`<option selected value="CRA">CRA</option>`, `<option value="FTA">FTA</option>`},
		"picked entry form": {`<option selected value="SA">SA</option>`, `<datalist translate="no" id="entry-segments"><option value="S1">S1 Retail</option></datalist>`,
			`<datalist translate="no" id="entry-tax-codes"><option value="A1">A1 Output tax</option></datalist>`, `id="entry-tax-areas"><option value="CA-ON">`,
			`id="entry-units"><option value="EA">EA Each</option>`, `currency is EUR`},
		"picked entry change": {`<input name="legal_entity_id" type="hidden" value="c1">`},
		"unread close start":  {"You may not see this list: type the code."},
	} {
		for _, want := range wants {
			if !strings.Contains(pages[page], want) {
				t.Errorf("%s: got no %s in the page", page, want)
			}
		}
	}
	for page, unwanted := range map[string][]string{
		"picked entry form":  {`id="entry-accounts"`, `list="entry-accounts"`},
		"picked entry lines": {`<datalist translate="no" id="entry-segments"`},
		"picked closes":      {"Four digits"},
		"unread open items":  {`id="items-supplier"`},
		"unread rates":       {"You may not see this list", `data-erp-pick`},
	} {
		for _, no := range unwanted {
			if strings.Contains(pages[page], no) {
				t.Errorf("%s: got %s in the page, want none", page, no)
			}
		}
	}
}

// TestFilterAndPicked: a filter's drop-down is the entries after its
// empty choice, every entry, with the value held chosen, and is not
// asked for again; a kind not listed leaves the field as it was and one
// the person may not read typed. A field that became a drop-down loses
// its hint and what says how a code is typed, and nothing else; a
// search and a typed field keep all of it.
func TestFilterAndPicked(t *testing.T) {
	t.Parallel()
	got := pickYears.Filter("2026", i18n.InvoicesStatusAll)
	if len(got.Options) != 3 || got.Options[0].Value != "" || got.Options[0].Label.Key != i18n.InvoicesStatusAll || !got.Options[2].Selected ||
		got.Search != "" || got.With != "" {
		t.Errorf("a filter: got %+v, want all, 2025 and 2026 chosen, never asked for again", got)
	}
	units := Lookup{Kind: LookupUnit, Listed: true, Entries: []ds.Entry{{Code: "EA"}, {Code: "GRO", Inactive: true}}}
	if got := len(units.Filter("", i18n.InvoicesStatusAll).Options); got != 3 {
		t.Errorf("a filter with a retired entry: got %d options, want all and both entries", got)
	}
	if got := len(units.Choose("", true, "").Options); got != 2 {
		t.Errorf("a form with a retired entry: got %d options, want None and the entry still chosen", got)
	}
	if bar, form, among := inBar(units.Search("")), units.Search(""), units.Among("#c"); !bar.Filter || form.Filter || !among.Filter || among.With != "#c" {
		t.Errorf("a search: got a bar's %+v, a form's %+v and a selection's %+v, want the bar's and the selection's a filter's", bar, form, among)
	}
	if got := filtered(ds.Field{ID: "f"}, units.Search("")).Pick; got == nil || !got.Filter {
		t.Errorf("a bar's field: got %+v, want a filter's search", got)
	}
	if got := pickUnread.Among(""); got == nil || !got.Unread || got.Filter {
		t.Errorf("a selection the person may not read: got %+v, want the typed field that says so", got)
	}
	if got := len(units.SharedList("l").Options); got != 1 {
		t.Errorf("a column's list with a retired entry: got %d options, want the entry still chosen alone", got)
	}
	if got := (Lookup{}).Filter("2026", i18n.InvoicesStatusAll); got != nil {
		t.Errorf("a kind not listed: got %+v, want no pick list", got)
	}
	if got := pickUnread.Filter("2026", i18n.InvoicesStatusAll); got == nil || !got.Unread {
		t.Errorf("a list the person may not read: got %+v, want a typed field that says so", got)
	}
	if pickUnread.searched() || (Lookup{}).searched() || !pickYears.searched() {
		t.Error("searched: want only a kind listed that the person may read")
	}
	field := ds.Field{ID: "f", Help: ds.Raw("how it is typed"), Attrs: templ.Attributes{"translate": "no", "inputmode": "numeric", "maxlength": "3",
		"autocomplete": "off", "list": "l"}}
	for name, tc := range map[string]struct {
		pick *ds.Pick
		kept int
		help bool
	}{
		"no pick list": {nil, 5, true},
		"typed":        {&ds.Pick{Unread: true}, 5, true},
		"a search":     {&ds.Pick{Search: "/lookups/x"}, 5, true},
		"a shared one": {&ds.Pick{List: "l"}, 5, true},
		"a drop-down":  {&ds.Pick{Options: []ds.Option{{Value: "a"}}}, 1, false},
		"asked again":  {&ds.Pick{Listed: true, Search: "/lookups/x", With: "#c"}, 1, false},
	} {
		out := picked(field, tc.pick)
		if out.Pick != tc.pick || len(out.Attrs) != tc.kept || out.Help.Empty() == tc.help || out.Attrs["translate"] != "no" {
			t.Errorf("%s: got %d attributes %v and the hint %v, want %d and %v", name, len(out.Attrs), out.Attrs, !out.Help.Empty(), tc.kept, tc.help)
		}
	}
}
