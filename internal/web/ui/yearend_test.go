package ui

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// yearEndComponents are the lane yearend's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func yearEndComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"YearCloses":            YearCloses(signedIn(), yearCloseList(true)),
		"year closes plain":     yearClosesPage(yearCloseList(false)),
		"year closes invalid":   yearClosesPage(YearCloseList{Invalid: true}),
		"year closes refused":   yearClosesPage(YearCloseList{Refusal: &r}),
		"year close unknown":    yearClosesTable(YearCloseList{Rows: []YearCloseRow{{Status: Label{Raw: "frozen"}}}}),
		"YearClose":             YearClose(signedIn(), yearClosePage(true)),
		"year close plain":      yearCloseDocument(yearClosePage(false)),
		"year close read alone": yearCloseDocument(YearClosePage{Why: i18n.YearEndWhyNotYours, Status: Label{Key: i18n.YearEndStatusOpen}}),
		"year task unknown":     yearTaskState(YearEndTask{Status: Label{Raw: "skipped"}}),
		"CarryForwards":         CarryForwards(signedIn(), carryList(true)),
		"carry list plain":      carryListPage(carryList(false)),
		"carry list invalid":    carryListPage(CarryList{Invalid: true}),
		"carry list refused":    carryListPage(CarryList{Refusal: &r}),
		"CarryForward":          CarryForward(signedIn(), carryRun(true)),
		"carry run plain":       carryDocument(carryRun(false)),
		"carry rows refused":    carryBalancesCard(CarryPage{BalancesError: &r}),
	}
}

// yearEndStartFields is a year-end list's form: with what is wrong with
// it, or as it is first shown.
func yearEndStartFields(wrong bool) *YearEndStart {
	f := &YearEndStart{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Year: "2026"}
	if wrong {
		f.Year, f.CompanyError, f.YearError = "26", i18n.ProposeCompanyNeeded, i18n.PeriodYearInvalid
	}
	return f
}

// yearCloseList is the year closes' list: everything, or a page of one
// open close.
func yearCloseList(full bool) YearCloseList {
	open := YearCloseRow{Path: "/year-end/1", CompanyCode: "1000", Company: "Acme Corp", Year: 2026, YearEnd: day, Status: Label{Key: i18n.YearEndStatusOpen},
		Done: 1, Total: 3, Overdue: 2}
	if !full {
		return YearCloseList{Rows: []YearCloseRow{open}}
	}
	signed := open
	signed.Status, signed.SignedOffBy, signed.SignedOffAt = Label{Key: i18n.YearEndStatusSignedOff}, "Carla", &day
	return YearCloseList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/year-end", Current: true}},
		Filters: YearEndFilters{Status: "open", Companies: []Option{{Value: "c1", Text: "Acme"}}, Year: "26", YearError: i18n.PeriodYearInvalid},
		Start:   yearEndStartFields(true), StartRefusal: &Refusal{ID: "year-end-start-refusal", Title: i18n.YearEndStartRefusedTitle, Fallback: "No", Code: "x.y"},
		Rows: []YearCloseRow{open, signed}, More: "/year-end?page=t", CarryForwards: CarryForwardsPath}
}

// yearEndFormOf is a form of a year close, holding what was typed.
func yearEndFormOf(verb, task string) YearEndForm {
	return YearEndForm{ID: "f-" + verb, Verb: verb, Action: "/year-end/1/" + verb, Task: task, CSRF: "c", ETag: `"3"`, Key: "k"}
}

// yearClosePage is a year close: one signed off before, open again, with
// every kind of task and every action, or one with a task alone.
func yearClosePage(full bool) YearClosePage {
	yp := YearClosePage{CompanyCode: "1000", Company: "Acme Corp", Year: 2026, YearEnd: day, Status: Label{Key: i18n.YearEndStatusOpen}, Total: 1,
		ReadDate: day, TimeZone: "UTC", Tasks: []YearEndTask{{Code: "TAX", Seq: 1, Name: "Tax provision", Kind: Label{Key: i18n.YearEndKindManual},
			DueOn: day, Status: Label{Key: i18n.YearEndTaskOpen}}}}
	if !full {
		return yp
	}
	reopen := yearEndFormOf(YearTaskReopen, "AUDIT")
	reopen.Text, reopen.TextError = " ", i18n.ActionReasonNeeded
	yp.Done, yp.Total, yp.Overdue, yp.SignedOffBy, yp.SignedOffAt = 2, 4, 1, "Carla", &day
	yp.Tasks = []YearEndTask{
		{Code: "AUDIT", Seq: 1, Name: "Auditors' adjustments", Kind: Label{Key: i18n.YearEndKindManual}, DueOn: day, Status: Label{Key: i18n.YearEndTaskDone},
			Assignee: "Avery", CompletedBy: "Avery", CompletedAt: &day, Note: "Entered in period 13", Actions: []YearEndForm{reopen}},
		{Code: "TAX", Seq: 2, Name: "Tax provision", Kind: Label{Key: i18n.YearEndKindManual}, DueOn: day, Status: Label{Key: i18n.YearEndTaskOpen},
			Overdue: true, Actions: []YearEndForm{yearEndFormOf(YearTaskComplete, "TAX")}},
		{Code: "PARKED", Seq: 3, Name: "Nothing parked", Kind: Label{Key: i18n.YearEndKindCheck}, DueOn: day, Status: Label{Key: i18n.YearEndTaskDone},
			Result: &YearEndCheck{Passed: true, At: day, By: "Avery", Summary: "No parked entry."}, Actions: []YearEndForm{yearEndFormOf(YearTaskCheck, "PARKED")}},
		{Code: "CARRIED", Seq: 4, Name: "Carried forward", Kind: Label{Raw: "robot"}, DueOn: day, Status: Label{Key: i18n.YearEndTaskOpen},
			BlockedBy: []string{"TAX"}, Result: &YearEndCheck{At: day, By: "Avery", Summary: "No run."}},
		{Code: "QUIET", Seq: 5, Name: "Nothing to show", Kind: Label{Key: i18n.YearEndKindManual}, DueOn: day, Status: Label{Key: i18n.YearEndTaskOpen}},
	}
	yp.Ledgers = []YearEndLedger{
		{Ledger: "0L Leading", Leading: true, Periods: []YearEndPeriod{{Path: "/close/periods/1", Period: 12, Status: Label{Key: i18n.PeriodStatusLocked}},
			{Period: 13, Special: true, Status: Label{Key: i18n.PeriodStatusClosed}}}},
		{Ledger: "2L Local"},
	}
	yp.SignOffs = []YearEndSignOffRow{{By: "Carla", At: day, Note: "Reviewed with the CFO"}, {By: "Carla", At: day}}
	yp.SignOff, yp.Why = new(yearEndFormOf(YearEndSignOff, "")), i18n.YearEndWhySignedOff
	yp.DoneNotice, yp.Refusal = i18n.YearEndDoneCompleted, new(refusal())
	yp.CarryForwards, yp.Audit = "/carry-forwards?fiscal_year=2026", "/reports/audit?object_id=1"
	return yp
}

// carryList is the carry-forward runs' list: everything, or a page of
// one current run.
func carryList(full bool) CarryList {
	run := CarryRow{Path: "/carry-forwards/1", CompanyCode: "1000", Company: "Acme Corp", Ledger: "0L Leading", From: 2026, To: 2027,
		Status: Label{Key: i18n.YearEndCarryCurrent}, Basis: Label{Key: i18n.YearEndCarryBasisAllYears}, Result: Money{Amount: "-1200.00", Currency: "USD"},
		Rows: 7, RunBy: "Avery", RunAt: day}
	if !full {
		return CarryList{Rows: []CarryRow{run}}
	}
	old := run
	old.Status, old.Stale, old.Basis = Label{Key: i18n.YearEndCarrySuperseded}, true, Label{Raw: "guessed"}
	return CarryList{Tabs: []StatusTab{{Label: i18n.InvoicesStatusAll, Path: "/carry-forwards", Current: true}},
		Filters: YearEndFilters{Companies: []Option{{Value: "c1", Text: "Acme"}}, Year: "2026"}, Run: yearEndStartFields(false),
		RunRefusal: &Refusal{ID: "carry-run-refusal", Title: i18n.YearEndCarryRunRefusedTitle, Fallback: "No", Code: "x.y"},
		Rows:       []CarryRow{run, old}, More: "/carry-forwards?page=t", DoneNotice: i18n.YearEndCarryDone}
}

// carryRun is a carry-forward run: a stale one chained and superseded,
// with totals and rows, or a current one without rows.
func carryRun(full bool) CarryPage {
	usd := func(v string) Money { return Money{Amount: v, Currency: "USD"} }
	cp := CarryPage{CompanyCode: "1000", Company: "Acme Corp", Ledger: "0L Leading", From: 2026, To: 2027, Status: Label{Key: i18n.YearEndCarryCurrent},
		Basis: Label{Key: i18n.YearEndCarryBasisAllYears}, Retained: "330000 Retained earnings", RunBy: "Avery", RunAt: day, ResultLC: usd("0.00"),
		ResultGC: usd("0.00"), DebitLC: usd("0.00"), CreditLC: usd("0.00"), DebitGC: usd("0.00"), CreditGC: usd("0.00"), Back: CarryForwardsPath}
	if !full {
		return cp
	}
	cp.Status, cp.Stale, cp.Basis = Label{Key: i18n.YearEndCarrySuperseded}, true, Label{Key: i18n.YearEndCarryBasisChained}
	cp.Opened = []CarryOpened{{Ledger: "0L", Year: 2026, Period: 12}}
	cp.ChainedFrom, cp.SupersededBy, cp.SupersededAt, cp.Rows, cp.Audit = "/carry-forwards/0", "/carry-forwards/2", &day, 2, "/reports/audit?object_id=1"
	cp.Totals = []CarryTotal{{Currency: "USD", Result: usd("-1200.00"), Debit: usd("5000.00"), Credit: usd("5000.00"), ResultLC: usd("-1200.00"),
		DebitLC: usd("5000.00"), CreditLC: usd("5000.00")}}
	cp.Balances = []CarryBalance{
		{Number: "100000", Name: "Bank", Type: Label{Key: i18n.YearEndTypeAsset}, Kind: Label{Key: i18n.YearEndCarryKindBalance}, Amount: usd("5000.00"),
			AmountLC: usd("5000.00"), AmountGC: usd("5000.00")},
		{Number: "330000", Name: "Retained earnings", Type: Label{Raw: "other"}, Kind: Label{Key: i18n.YearEndCarryKindResult}, Amount: usd("-1200.00"),
			AmountLC: usd("-1200.00"), AmountGC: usd("-1200.00")},
	}
	cp.BalancesMore = "/carry-forwards/1?page=t"
	return cp
}

// TestYearEndPaths: a year-end list's path keeps the filters chosen and
// leaves an empty one out.
func TestYearEndPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"year closes":    {YearClosesPath(url.Values{FieldStatus: {"open"}, FieldYear: {""}}), "/year-end?status=open"},
		"carry-forwards": {CarryForwardsFor(url.Values{FieldYear: {"2026"}}), "/carry-forwards?fiscal_year=2026"},
		"no filter":      {CarryForwardsFor(url.Values{}), "/carry-forwards"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
	if !YearEndRequires(YearTaskReopen) || YearEndRequires(YearTaskComplete) || YearEndRequires(YearEndSignOff) {
		t.Error("a reason: want one required for a task's reopening alone")
	}
}

// TestYearEndForms: each form of the year-end screens posts the CSRF
// token first, then the version it was read at (If-Match) where it
// changes a year close, its idempotency key, and its own fields, in this
// order; its button keeps its id and the sign-off's alone is primary
// beside the tasks'.
func TestYearEndForms(t *testing.T) {
	const start = "csrf_token idempotency_key legal_entity_id fiscal_year"
	const act = "csrf_token if_match idempotency_key"
	for name, tc := range map[string]struct {
		form    templ.Component
		action  string
		fields  string
		button  string
		primary bool
	}{
		"start": {yearEndStartForm(*yearEndStartFields(false), YearEndStartPath, "year-end-start", i18n.YearEndStartTitle, i18n.YearEndStartLead,
			i18n.YearEndStartSubmit), "/year-end/start", start, "year-end-start-button", true},
		"run": {yearEndStartForm(*yearEndStartFields(true), CarryRunPath, "carry-run", i18n.YearEndCarryRunTitle, i18n.YearEndCarryRunLead,
			i18n.YearEndCarryRunSubmit), "/carry-forwards/run", start, "carry-run-button", true},
		"complete": {yearEndFormView(yearEndFormOf(YearTaskComplete, "TAX")), "/year-end/1/complete", act + " task comment", "f-complete-button", false},
		"check":    {yearEndFormView(yearEndFormOf(YearTaskCheck, "TAX")), "/year-end/1/check", act + " task", "f-check-button", false},
		"reopen":   {yearEndFormView(yearEndFormOf(YearTaskReopen, "TAX")), "/year-end/1/reopen", act + " task comment", "f-reopen-button", false},
		"sign off": {yearEndFormView(yearEndFormOf(YearEndSignOff, "")), "/year-end/1/sign-off", act + " comment", "f-sign-off-button", true},
	} {
		t.Run(name, func(t *testing.T) {
			form := find(parse(t, locale(t), tc.form), "form")
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			if got, _ := attr(form, "method"); got != "post" {
				t.Errorf("method: got %q, want post", got)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
			if got, has := values[FieldIfMatch]; has && got != `"3"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
			if got, _ := attr(button, "type"); got != "submit" {
				t.Errorf("button: got type %q, want submit", got)
			}
			if got, _ := attr(button, "class"); strings.Contains(got, "erp-btn--primary") != tc.primary {
				t.Errorf("button: got class %q, want primary %v", got, tc.primary)
			}
		})
	}
}

// TestYearEndDays: the day a year close was signed off is shown in UTC
// without a time of day (no screen states a time's zone yet), and the
// dash stands where it was not.
func TestYearEndDays(t *testing.T) {
	late := time.Date(2027, 1, 5, 23, 30, 0, 0, time.FixedZone("EST", -5*60*60))
	if got, want := markup(t, yearEndDay(&late)), `datetime="2027-01-06T04:30:00Z">2027-01-06</time>`; !strings.Contains(got, want) {
		t.Errorf("signed off: got %s, want %s in it", got, want)
	}
	if got := markup(t, yearEndDay(nil)); strings.Contains(got, "<time") {
		t.Errorf("not signed off: got %s, want the dash", got)
	}
}

// TestCarryForwardFigures: a run's page writes every figure as the API
// gave it, a negative one in parentheses with its currency, and says a
// stale run is stale with the periods opened since.
func TestCarryForwardFigures(t *testing.T) {
	got := markup(t, carryDocument(carryRun(true)))
	for _, want := range []string{"Carry-forward 2026 into 2027", "Superseded", "Stale", "This run is stale", "Ledger 0L: period 12 of 2026",
		"(1,200.00)", "5,000.00", "330000 Retained earnings", "Chained from the previous year", "Debits are positive"} {
		if !strings.Contains(got, want) {
			t.Errorf("the run's page: got no %q, want it in the page", want)
		}
	}
}
