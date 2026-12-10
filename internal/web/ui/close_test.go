package ui

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// closeComponents are the period close screens' components (T73i), with
// the variants their branches need.
func closeComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"Periods":                 Periods(signedIn(), periodList(true)),
		"periods plain":           periodsPage(periodList(false)),
		"periods invalid":         periodsPage(PeriodList{Invalid: true}),
		"periods refused":         periodsPage(PeriodList{Refusal: &r}),
		"periods empty":           periodsPage(PeriodList{Filters: PeriodFilters{Year: "26", YearError: i18n.PeriodYearInvalid}}),
		"periods closed":          periodsTable(PeriodList{Rows: []PeriodRow{{Status: Label{Key: i18n.PeriodStatusClosed}}, {Status: Label{Raw: "frozen"}, UpdatedBy: Name{Text: "Closer", Agent: true}}}}),
		"RefusalMessage":          RefusalMessage(Refusal{Title: i18n.RefusalTitle, Fallback: "Gone", Code: "x.y"}),
		"optionSelect":            optionSelect("s", FieldLedger, i18n.PeriodLedger, []Option{{Value: "l1", Text: "0L", Selected: true}}),
		"Period":                  Period(signedIn(), periodPage(true)),
		"period plain":            periodDocument(periodPage(false)),
		"period form unlock":      periodForm(PeriodForm{Verb: PeriodUnlock, Action: "/x", Text: "t", TextError: i18n.ActionReasonNeeded}),
		"period form lock":        periodForm(PeriodForm{Verb: PeriodLock, Action: "/x"}),
		"RefusalScreen":           RefusalScreen(signedIn(), i18n.PeriodsRefusedTitle, ClosePath, i18n.PeriodBack, r),
		"ChecksLink":              ChecksLink("/close/checks?x=1"),
		"ChecksSection":           ChecksSection(checksView(true)),
		"checks plain":            ChecksSection(checksView(false)),
		"checks invalid":          checksDocument(ChecksView{Invalid: true}),
		"ChecksPage":              ChecksPage(signedIn(), checksView(true)),
		"checks page plain":       checksDocument(checksView(false)),
		"GR/IR check refused":     grirCheck(GRIRCheck{Refusal: &r}),
		"GRIRTable":               GRIRTable([]GRIRPosition{grirPosition()}),
		"GRIRRow":                 GRIRRow(grirPosition()),
		"ledger check unknown":    ledgerCheck(LedgerCheck{Unknown: true}),
		"ledger check refused":    ledgerCheck(LedgerCheck{Refusal: &r}),
		"ledger check clean":      ledgerCheck(LedgerCheck{Ledger: "0L", Compare: "2L", Trials: []TrialView{{Ledger: "0L", Balanced: true}}}),
		"checkReport none":        Fact(i18n.CheckReport, checkReport("")),
		"difference entries":      DifferenceRow(DifferenceView{Account: "a2", Entries: "/reports/ledger-reconciliation/entries"}),
		"TrialItem":               TrialItem(TrialView{Ledger: "0L", Balanced: true}),
		"trial unbalanced":        TrialItem(TrialView{Ledger: "2L"}),
		"DifferencesTable":        DifferencesTable([]DifferenceView{difference()}),
		"DifferenceRow":           DifferenceRow(difference()),
		"statement check refused": statementCheck(StatementCheck{Refusal: &r}),
		"statement reconciled":    statementState(StatementRow{Status: Label{Key: i18n.StatementStatusReconciled}}),
		"Revaluation":             Revaluation(signedIn(), revaluationPage(true)),
		"revaluation plain":       revaluationDocument(revaluationPage(false)),
		"revaluation refused":     revaluationDocument(RevaluationPage{RunsError: &r, Form: new(revaluationFields(true))}),
		"preview plain":           ds.Group(previewCards(previewView(false))...),
		"nothing valued":          ds.Group(valued(nil, nil)...),
		"valued items":            itemsTable([]ItemView{itemView(true), itemView(false)}),
		"direction gain":          direction(Label{Key: i18n.DirectionGain}),
		"revaluation posted":      revaluationState(Label{Key: i18n.RevaluationPosted}),
		"RevaluationRun":          RevaluationRun(signedIn(), revaluationRunPage(true)),
		"revaluation run":         revaluationRunDocument(revaluationRunPage(false)),
	}
}

// periodRow is a period of the list: a special one whose unlock is asked
// for, or a plain one.
func periodRow(full bool) PeriodRow {
	r := PeriodRow{Path: "/close/periods/1", Year: 2026, Period: 3, Start: day, End: day, Status: Label{Key: i18n.PeriodStatusOpen}, UpdatedAt: day,
		UpdatedBy: Name{Text: "Avery"}}
	if full {
		r.Period, r.Special, r.UnlockPending, r.Status = 13, true, true, Label{Key: i18n.PeriodStatusLocked}
	}
	return r
}

// periodList is the list: everything, or a page of one period.
func periodList(full bool) PeriodList {
	if !full {
		return PeriodList{Rows: []PeriodRow{periodRow(false)}}
	}
	return PeriodList{Filters: PeriodFilters{Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, Ledgers: []Option{{Value: "l1", Text: "0L"}},
		Year: "2026"}, Rows: []PeriodRow{periodRow(true), periodRow(false)}, More: "/close?page=t", Revalue: "/close/revaluation"}
}

// periodPage is a period: with everything, or plain and closed.
func periodPage(full bool) PeriodPage {
	h := PeriodHeader{Ledger: "0L Leading ledger", Start: day, End: day, Status: Label{Key: i18n.PeriodStatusClosed}, UpdatedAt: day}
	if !full {
		return PeriodPage{Year: 2026, Period: 3, Header: h, Back: "/close"}
	}
	r := refusal()
	h.Company, h.Special, h.UpdatedBy = "Acme GmbH", true, Name{Text: "Avery"}
	return PeriodPage{Year: 2026, Period: 13, Header: h, Back: "/close", Unlock: "/approvals/1", Actions: []PeriodForm{{Verb: PeriodOpen, Action: "/x"},
		{Verb: PeriodUnlock, Action: "/y", Text: "t"}}, Why: i18n.PeriodNotYours, Checks: "/close/checks", Revalue: "/close/revaluation", Done: i18n.PeriodDoneClosed,
		Refusal: &r, Audit: "/reports/audit?object_id=1"}
}

// grirPosition is an open GR/IR position.
func grirPosition() GRIRPosition {
	return GRIRPosition{Order: "po1", Item: 1, Received: "10", Invoiced: "4", Unit: "EA", Balance: Money{Amount: "-72.00", Currency: "EUR"}, Last: day}
}

// difference is an account that differs between two ledgers.
func difference() DifferenceView {
	m := Money{Amount: "25.00", Currency: "EUR"}
	return DifferenceView{Account: "a1", Currency: "EUR", Balance: m, Compare: m, Difference: m}
}

// checksView is the checks: each with something to look at and more, or
// each clear.
func checksView(full bool) ChecksView {
	v := ChecksView{Ledgers: LedgerCheck{Single: true}, Statements: StatementCheck{Imported: "/bank?status=imported", Gap: "/bank?status=gap"}}
	if !full {
		return v
	}
	m := Money{Amount: "5.00", Currency: "EUR"}
	v.Period = "/close/periods/1"
	v.GRIR = GRIRCheck{Positions: []GRIRPosition{grirPosition()}, More: true, Report: "/reports/gr-ir"}
	v.Ledgers = LedgerCheck{Ledger: "0L", Compare: "2L", Trials: []TrialView{{Ledger: "0L", Debit: m, Credit: m, Balanced: true}, {Ledger: "2L", Debit: m, Credit: m}},
		Differences: []DifferenceView{difference(), {Account: "a2", Entries: "/reports/ledger-reconciliation/entries"}}, More: true, Report: "/reports/ledger-reconciliation"}
	v.Statements.Rows, v.Statements.More = []StatementRow{statementRow(true)}, true
	return v
}

// revaluationFields is the preview's form, with every error, or plain with
// the ledgers.
func revaluationFields(failed bool) RevaluationForm {
	f := RevaluationForm{CSRF: "c", Key: "k", Companies: []Option{{Value: "c1", Text: "Acme", Selected: true}}, KeyDate: "2026-03-31"}
	if failed {
		f.KeyDate, f.CompanyError, f.KeyDateError = "x", i18n.ProposeCompanyNeeded, i18n.ActionDateInvalid
		return f
	}
	f.Ledgers = []Option{{Value: "l1", Text: "0L", Selected: true}}
	return f
}

// totalView is a total with a loss.
func totalView() TotalView {
	m := Money{Amount: "-10.00", Currency: "EUR"}
	return TotalView{Account: "211000", Currency: "USD", Direction: Label{Key: i18n.DirectionLoss}, Items: 1, Amount: m, Booked: m, Valued: m, Difference: m,
		DifferenceGC: m}
}

// itemView is an open item at a rate, or a balance valued without one.
func itemView(item bool) ItemView {
	m := Money{Amount: "-10.00", Currency: "EUR"}
	v := ItemView{Account: "100000", Amount: m, Booked: m, Valued: m, Difference: m, DifferenceGC: m, Direction: Label{Raw: "sideways"}}
	if item {
		v.Account, v.Entry, v.EntryPath, v.Line, v.Partner, v.Rate, v.Direction = "211000", "100012", "/journal/entries/e1", 2, "BP1 Tyrell", "0.900000000000",
			Label{Key: i18n.DirectionLoss}
	}
	return v
}

// previewView is a preview: with its totals, items and post, or one that
// values items without a difference and may not be posted.
func previewView(full bool) PreviewView {
	v := PreviewView{KeyDate: day, Year: 2026, Period: 3, RateType: Label{Key: i18n.RateBankSelling}, Items: []ItemView{itemView(false)}}
	if full {
		v.Totals, v.Items, v.Post = []TotalView{totalView()}, []ItemView{itemView(true)}, &PostForm{Company: "c1", KeyDate: "2026-03-31"}
	}
	return v
}

// revaluationRow is one of the company's runs.
func revaluationRow() RevaluationRow {
	return RevaluationRow{Path: "/close/revaluation/1", KeyDate: day, Ledger: "0L Leading ledger", Status: Label{Raw: "reversed"}, Items: 2,
		CreatedBy: Name{Text: "Avery"}, CreatedAt: day}
}

// revaluationPage is the revaluation: everything, or plain without runs.
func revaluationPage(full bool) RevaluationPage {
	if !full {
		return RevaluationPage{}
	}
	r := refusal()
	return RevaluationPage{Form: new(revaluationFields(false)), Refusal: &r, Preview: new(previewView(true)), Runs: []RevaluationRow{revaluationRow()},
		RunsMore: "/close/revaluation?page=t"}
}

// revaluationRunPage is a run: posted with its entries, or one that
// posted none.
func revaluationRunPage(full bool) RevaluationRunPage {
	h := RunSummary{Ledger: "0L", KeyDate: day, RateType: Label{Raw: "spot"}, Status: Label{Key: i18n.RevaluationCancelled}, Items: 1, CreatedAt: day}
	if !full {
		return RevaluationRunPage{Header: h, Back: "/close/revaluation", Items: []ItemView{itemView(false)}}
	}
	h.Company = "Acme GmbH"
	r := refusal()
	return RevaluationRunPage{Header: h, Back: "/close/revaluation", Done: i18n.RevaluationDonePosted, Valuation: "/journal/entries/e1",
		Reset: "/journal/entries/e2", Totals: []TotalView{totalView()}, Items: []ItemView{itemView(true)}, Refusal: &r,
		Cancel: &CancelRunForm{Action: "/close/revaluation/1/cancel", CSRF: "c", ETag: `"1"`, Key: "k", Text: "t", TextError: i18n.ActionReasonNeeded}}
}

// TestCloseHelpers: the unlock alone needs a reason, the paths drop empty
// values, a decimal outside a request is as the API gives it, and the
// trial balances say their result.
func TestCloseHelpers(t *testing.T) {
	if !PeriodRequires(PeriodUnlock) || PeriodRequires(PeriodLock) {
		t.Error("PeriodRequires: an unlock needs its reason, a lock none")
	}
	if got := PeriodsPath(url.Values{"fiscal_year": {""}, "ledger_id": {"l1"}}); got != "/close?ledger_id=l1" {
		t.Errorf("PeriodsPath: got %q", got)
	}
	if got := RevaluationFor(url.Values{"key_date": {""}}); got != RevaluationPath {
		t.Errorf("RevaluationFor, nothing chosen: got %q", got)
	}
	if got := decimal(context.Background(), "1234.5"); got != "1234.5" {
		t.Errorf("decimal without a locale: got %q", got)
	}
	if balanced([]TrialView{{Balanced: true}, {}}) || !balanced([]TrialView{{Balanced: true}}) {
		t.Error("balanced: every ledger's trial balance must net to zero")
	}
	if got := yearText(2026); got != "2026" {
		t.Errorf("yearText: got %q", got)
	}
}

// TestCloseForms: each form of the close posts the CSRF token first, then
// the version it was read at (If-Match) where it changes a document, its
// idempotency key, and its own fields, in this order; its button keeps
// its id.
func TestCloseForms(t *testing.T) {
	const preview = "csrf_token idempotency_key legal_entity_id ledger_id key_date"
	const decide = "csrf_token if_match idempotency_key"
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		button string
	}{
		"close":   {periodForm(PeriodForm{Verb: PeriodClose, Action: "/p/close", CSRF: "c", ETag: `"3"`, Key: "k"}), "/p/close", decide, "period-close-button"},
		"unlock":  {periodForm(PeriodForm{Verb: PeriodUnlock, Action: "/p/unlock", CSRF: "c", ETag: `"3"`, Key: "k"}), "/p/unlock", decide + " comment", "period-unlock-button"},
		"preview": {revaluationForm(revaluationFields(false), true), PreviewPath, preview, "preview-button"},
		"post":    {postForm(PostForm{CSRF: "c", Key: "k", Company: "c1", Ledger: "l1", KeyDate: "2026-03-31"}), RevaluePostPath, preview, "revaluation-post-button"},
		"cancel":  {cancelForm(CancelRunForm{Action: "/r/cancel", CSRF: "c", ETag: `"3"`, Key: "k"}), "/r/cancel", decide + " comment", "revaluation-cancel-button"},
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
		})
	}
}

// TestChecksSwap: the period's page holds the checks as a link htmx
// replaces once the page loaded, and the section that replaces it asks
// for nothing again.
func TestChecksSwap(t *testing.T) {
	link := markup(t, ChecksLink("/close/checks?x=1"))
	for _, want := range []string{`hx-get="/close/checks?x=1"`, `hx-trigger="load"`, `hx-swap="outerHTML"`, `href="/close/checks?x=1"`} {
		if !strings.Contains(link, want) {
			t.Errorf("the link: got %q, want %q in it", link, want)
		}
	}
	section := markup(t, ChecksSection(checksView(true)))
	if strings.Contains(section, "hx-get") || !strings.HasPrefix(section, `<div class="erp-live">`) {
		t.Errorf("the section: got %q, want the part without another ask", section)
	}
}

// TestPeriodsTableUpdatedDay: the list shows the day of a period's last
// change in UTC and no time of day (no screen states a time's zone yet):
// an instant late on the 22nd in Toronto is the 23rd.
func TestPeriodsTableUpdatedDay(t *testing.T) {
	r := periodRow(false)
	r.UpdatedAt = time.Date(2026, 10, 22, 23, 30, 0, 0, time.FixedZone("EST", -5*60*60))
	var out strings.Builder
	if err := periodsTable(PeriodList{Rows: []PeriodRow{r}}).Render(locale(t), &out); err != nil {
		t.Fatal(err)
	}
	if want := `datetime="2026-10-23T04:30:00Z">2026-10-23</time>`; !strings.Contains(out.String(), want) {
		t.Errorf("got %s, want the updated-at cell %s", out.String(), want)
	}
}
