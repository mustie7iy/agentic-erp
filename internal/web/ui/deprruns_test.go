package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// deprRunComponents are the lane deprruns's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func deprRunComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"DeprRuns":                  DeprRuns(signedIn(), deprRunListOf(true)),
		"depr runs plain":           deprRunsPage(deprRunListOf(false)),
		"depr runs invalid":         deprRunsPage(DeprRunList{Filters: DeprRunFilters{Year: "26", YearError: i18n.DeprRunYearInvalid}}),
		"depr runs refused":         deprRunsPage(DeprRunList{Refusal: &r}),
		"DeprRun":                   DeprRun(signedIn(), deprRunDocOf(true)),
		"depr run waiting":          deprRunDocument(deprRunDocOf(false)),
		"DeprRunStatus":             DeprRunStatus(deprRunDocOf(false)),
		"DeprRunFormPage":           DeprRunFormPage(signedIn(), deprRunFormOf(true)),
		"depr run form plain":       deprRunFormPage(deprRunFormOf(false)),
		"depr run form barred":      deprRunFormPage(DeprRunForm{Barred: true}),
		"DeprRunSheetPage":          DeprRunSheetPage(signedIn(), deprRunSheetOf(true)),
		"depr run sheet by class":   deprRunSheetPage(deprRunSheetOf(false)),
		"depr run sheet choose":     deprRunSheetPage(DeprRunSheet{}),
		"depr run sheet refused":    deprRunSheetPage(DeprRunSheet{Refusal: &r}),
		"DeprRunExpensesPage":       DeprRunExpensesPage(signedIn(), deprRunExpensesOf(true)),
		"depr run expenses empty":   deprRunExpensesPage(deprRunExpensesOf(false)),
		"depr run expenses choose":  deprRunExpensesPage(DeprRunExpenses{Filters: DeprRunSheetFilters{CompanyError: i18n.DeprRunCompanyNeeded}}),
		"depr run expenses refused": deprRunExpensesPage(DeprRunExpenses{Refusal: &r}),
	}
}

// deprRunMoney is an amount of company 2000's currency.
func deprRunMoney(a string) Money { return Money{Amount: a, Currency: "EUR"} }

// deprRunListOf is the runs' list: a run posted and one of a status the
// workspace does not know, with a next page, the filters and the way to
// a new one; or none, with no companies or ledgers to choose.
func deprRunListOf(full bool) DeprRunList {
	if !full {
		return DeprRunList{}
	}
	n, amount := int32(2), deprRunMoney("-20.00")
	return DeprRunList{Tabs: []StatusTab{{Label: i18n.DeprRunAll, Path: DepreciationRunsPath, Current: true}}, New: NewDepreciationRunPath,
		Filters: DeprRunFilters{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Ledgers: []Option{{Value: "l1", Text: "0L Leading"}},
			Year: "2026"}, More: DepreciationRunsPath + "?page=t2",
		Rows: []DeprRunRow{{Path: DepreciationRunPath("r1"), Company: "2000", Ledger: "0L", Year: 2026, Period: 1, Status: Label{Key: i18n.DeprRunStatusPosted,
			Raw: "posted"}, Posted: &n, Skipped: &n, Amount: &amount, Started: day, By: Name{Text: "Avery"}},
			{Path: DepreciationRunPath("r2"), Company: "2000", Ledger: "0L", Year: 2026, Period: 2, Status: Label{Raw: "paused"}, Started: day,
				By: Name{Text: "Bot", Agent: true}}}}
}

// deprRunDocOf is a run: posted in a batch with its entry and one not
// posted, failed with a problem, just started; or one queued, with no
// counts yet.
func deprRunDocOf(done bool) DeprRunDoc {
	d := DeprRunDoc{ID: "r1", Company: "2000", Ledger: "0L Leading", Year: 2026, Period: 1, Posting: day, Started: day, By: Name{Text: "Avery"},
		Status: Label{Key: i18n.DeprRunStatusQueued, Raw: "queued"}, Waiting: true}
	if !done {
		return d
	}
	r := refusal()
	n, amount := int32(1), deprRunMoney("-10.00")
	d.Waiting, d.Status, d.Notice, d.Error = false, Label{Key: i18n.DeprRunStatusFailed, Raw: "failed"}, i18n.DeprRunDoneStarted, &r
	d.Planned, d.Done, d.Skipped, d.Amount = &n, &n, &n, &amount
	d.Batches = []DeprRunBatch{{No: 1, Assets: 1, Status: Label{Key: i18n.DeprRunStatusPosted, Raw: "posted"}, Posted: &n, Skipped: &n, Amount: &amount,
		Entry: &SettleEntry{Number: "100000042", Path: "/journal/entries/e1"}}, {No: 2, Assets: 3, Status: Label{Raw: "planned"}}, {No: 3}}
	return d
}

// deprRunFormOf is the new run's form: refused, with the preview of a
// run of an asset, a line, a next page and the form that starts it; or
// the form alone, its company not chosen, with no ledgers to choose.
func deprRunFormOf(previewed bool) DeprRunForm {
	f := DeprRunForm{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, CompanyError: i18n.DeprRunCompanyNeeded, PeriodError: i18n.DeprRunPeriodNeeded}
	if !previewed {
		return f
	}
	r := refusal()
	return DeprRunForm{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Ledgers: []Option{{Value: "l1", Text: "0L Leading"}},
		Company: "c1", Ledger: "l1", Year: "2026", Period: "1", LedgerError: i18n.DeprRunLedgerInvalid, Refusal: &r,
		Preview: &DeprRunPreview{Company: "2000", Ledger: "0L Leading", Year: 2026, Period: 1, Assets: 1, From: day, To: day,
			Planned: deprRunMoney("10.00"), Booked: deprRunMoney("0.00"), Difference: deprRunMoney("10.00"), More: NewDepreciationRunPath + "?page=t2",
			Lines: []DeprRunLine{{Account: "620000 Depreciation", CostCenter: "ADMIN", ProfitCenter: "PC1", Amount: deprRunMoney("10.00")},
				{Account: "160900 Accumulated", Amount: deprRunMoney("-10.00")}},
			Items: []DeprRunItem{{Number: "1", Path: FixedAssetPath("a1"), Description: "Press", Class: "MACHINES", Method: DeprRunMethod("straight_line"),
				CostCenter: "ADMIN", Planned: deprRunMoney("10.00"), Booked: deprRunMoney("0.00"), Difference: deprRunMoney("10.00")}},
			Start: DeprRunStart{CSRF: "c", Key: "k", Company: "c1", Ledger: "l1", Year: "2026", Period: "1"}}}
}

// deprRunValues are a sheet's row's amounts, each the amount.
func deprRunValues(a string) DeprRunValues {
	v := DeprRunValues{}
	for range 5 {
		v.Cost = append(v.Cost, deprRunMoney(a))
	}
	for range 9 {
		v.Accumulated = append(v.Accumulated, deprRunMoney(a))
	}
	return v
}

// deprRunSheetOf is the sheet by asset with a next page and its
// download; or by class, with a class's row and no ledgers to choose.
func deprRunSheetOf(byAsset bool) DeprRunSheet {
	v := DeprRunSheet{Filters: DeprRunSheetFilters{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Company: "c1", Year: "2026",
		GroupBy: "class"}, Head: &DeprRunSheetHead{Company: "2000 Acme GmbH", Ledger: "0L Leading", Currency: "EUR", From: day, To: day},
		Totals: deprRunValues("1200.00"), Rows: []DeprRunSheetRow{{Code: "MACHINES", Name: "Machinery", Values: deprRunValues("1200.00")}},
		CSV: AssetHistorySheetCSV + "?legal_entity_id=c1", Expenses: AssetOrderExpensesPath + "?legal_entity_id=c1"}
	if byAsset {
		v.ByAsset, v.More, v.Filters.GroupBy = true, AssetHistorySheetPath+"?page=t2", "asset"
		v.Filters.Ledgers = []Option{{Value: "l1", Text: "0L Leading", Selected: true}}
		v.Rows = []DeprRunSheetRow{{Code: "1", Name: "Press", Path: FixedAssetPath("a1"), Values: deprRunValues("1200.00")}}
	}
	return v
}

// deprRunExpensesOf is the order expenses' report: an item of an order
// the person may open, and one not, with a next page; or none.
func deprRunExpensesOf(full bool) DeprRunExpenses {
	m := deprRunMoney("12.00")
	v := DeprRunExpenses{Filters: DeprRunSheetFilters{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Company: "c1", Year: "2026"},
		Head: &DeprRunSheetHead{Company: "2000 Acme GmbH", Currency: "EUR", From: day, To: day}, Totals: []Money{m, m, m, m},
		Unattributed: DeprRunUnattributed{Expensed: m, Debits: m, Credits: deprRunMoney("-1.00"), Entries: 2}, Sheet: AssetHistorySheetPath}
	if full {
		v.More = AssetOrderExpensesPath + "?page=t2"
		v.Rows = []DeprRunExpense{{Order: "4500000001", OrderPath: PurchaseOrderPath("o1"), Item: 1, Description: "Press", Account: "169000 Asset clearing",
			Amounts: []Money{m, m, m, m}}, {Order: "4500000002", Item: 2, Description: "Lathe", Account: "169000 Asset clearing", Amounts: []Money{m, m, m, m}}}
	}
	return v
}

// TestDeprRunPaths: the lane's addresses and its queries' ("" values left
// out).
func TestDeprRunPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"a run's status":       {DepreciationRunStatusPath("r1"), "/depreciation-runs/r1?part=status"},
		"a company's runs":     {DepreciationRunsFor(url.Values{FieldCompany: {"c1"}, FieldStatus: {""}}), "/depreciation-runs?legal_entity_id=c1"},
		"a preview":            {NewDepreciationRunFor(url.Values{FieldPeriod: {"5"}}), "/depreciation-runs/new?period=5"},
		"the sheet by asset":   {AssetHistorySheetFor(url.Values{FieldDeprRunGroup: {"asset"}}), "/asset-history-sheet?group_by=asset"},
		"the sheet's download": {AssetHistorySheetCSVFor(url.Values{FieldDeprRunClass: {"MACHINES"}}), "/asset-history-sheet.csv?class=MACHINES"},
		"the order expenses":   {AssetOrderExpensesFor(url.Values{FieldYear: {"2026"}}), "/asset-order-expenses?fiscal_year=2026"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestDeprRunForms: the run's start sends what was previewed with the
// token and its own key; the preview's form is a GET with no token.
func TestDeprRunForms(t *testing.T) {
	var start, ask *html.Node
	for _, f := range elements(parse(t, locale(t), deprRunFormPage(deprRunFormOf(true))), "form") {
		switch id, _ := attr(f, "id"); id {
		case "deprrun-start":
			start = f
		case "deprrun-ask":
			ask = f
		}
	}
	if start == nil || ask == nil {
		t.Fatal("got no start or no preview form")
	}
	if got, _ := attr(start, "action"); got != NewDepreciationRunPath {
		t.Errorf("start's action: got %q, want %q", got, NewDepreciationRunPath)
	}
	names, values := formFields(start)
	if got := strings.Join(names, " "); got != "csrf_token idempotency_key legal_entity_id ledger_id fiscal_year period" {
		t.Errorf("start's fields: got %q", got)
	}
	if values[CSRFField] != "c" || values[FieldIdempotency] != "k" || values[FieldLedger] != "l1" {
		t.Errorf("start's hidden fields: got %v, want the token, the key and the ledger", values)
	}
	if got, _ := attr(ask, "method"); got != "get" {
		t.Errorf("preview's method: got %q, want get", got)
	}
}

// TestDeprRunPages: what each page says and links to in its states.
func TestDeprRunPages(t *testing.T) {
	for name, tc := range map[string]struct {
		page     templ.Component
		has, not []string
	}{
		"runs": {DeprRuns(signedIn(), deprRunListOf(true)), []string{`href="/depreciation-runs/new"`, `href="/depreciation-runs/r1"`, "paused",
			"Period 1 of 2026", "20.00"}, nil},
		"runs with a year that is none": {deprRunsPage(DeprRunList{Filters: DeprRunFilters{YearError: i18n.DeprRunYearInvalid}}),
			[]string{"A filter in the address is not valid"}, []string{"<table"}},
		"a run done": {deprRunDocument(deprRunDocOf(true)), []string{`href="/journal/entries/e1"`, "planned", "The depreciation run is started.",
			"Depreciation posted"}, []string{"hx-get"}},
		"a run queued": {deprRunDocument(deprRunDocOf(false)), []string{`hx-get="/depreciation-runs/r1?part=status"`, "every 2s", "updates on its own"},
			nil},
		"a preview": {deprRunFormPage(deprRunFormOf(true)), []string{"What the run would post", `href="/fixed-assets/a1"`, "Straight line",
			`href="/depreciation-runs/new?page=t2"`, "erp-btn--danger", "Choose a ledger from the list.", "PC1"}, nil},
		"the form alone": {deprRunFormPage(deprRunFormOf(false)), []string{"Choose the company.", "Enter the period."},
			[]string{"deprrun-start", "deprrun-new-ledger"}},
		"barred": {deprRunFormPage(DeprRunForm{Barred: true}), []string{"You may not start depreciation runs."}, []string{"<form"}},
		"sheet by asset": {deprRunSheetPage(deprRunSheetOf(true)), []string{`href="/fixed-assets/a1"`, "Closing net book value", "Download CSV",
			`href="/asset-history-sheet?page=t2"`, `href="/asset-order-expenses?legal_entity_id=c1"`, "Total"}, nil},
		"sheet by class":  {deprRunSheetPage(deprRunSheetOf(false)), []string{"MACHINES", "Machinery"}, []string{"deprrun-sheet-ledger"}},
		"sheet to choose": {deprRunSheetPage(DeprRunSheet{}), []string{"Choose a company to see its report."}, []string{"<table"}},
		"expenses": {deprRunExpensesPage(deprRunExpensesOf(true)), []string{`href="/purchasing/orders/o1"`, "4500000002", "Not attributable",
			`href="/asset-history-sheet"`}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, tc.page)
			for _, want := range tc.has {
				if !strings.Contains(got, want) {
					t.Errorf("got it without %q", want)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(got, not) {
					t.Errorf("got %q on it, want it absent", not)
				}
			}
		})
	}
}
