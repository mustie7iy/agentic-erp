package ui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// settleComponents are the lane settlements's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func settleComponents() map[string]templ.Component {
	r := refusal()
	return map[string]templ.Component{
		"SettleOrderSettlements":  SettleOrderSettlements(signedIn(), settleOrderPageOf(true)),
		"settle order plain":      settleOrderDocument(settleOrderPageOf(false)),
		"settle order refused":    settleOrderDocument(SettleOrderPage{Refusal: &r, ListRefusal: &r}),
		"SettleFormPage":          SettleFormPage(signedIn(), settleFormOf(true)),
		"settle form plain":       settleFormPage(settleFormOf(false)),
		"settle form barred":      settleFormPage(SettleForm{Barred: true}),
		"SettleRuns":              SettleRuns(signedIn(), settleRunListOf(true)),
		"settle runs plain":       SettleRuns(signedIn(), SettleRunList{}),
		"settle runs invalid":     SettleRuns(signedIn(), SettleRunList{Invalid: true}),
		"settle runs refused":     SettleRuns(signedIn(), SettleRunList{Refusal: &r}),
		"SettleRun":               SettleRun(signedIn(), settleRunDocOf(true)),
		"settle run waiting":      settleRunDocument(settleRunDocOf(false)),
		"settle run refused":      settleRunDocument(SettleRunDoc{ID: "r9", Refusal: &r, OrdersRefusal: &r}),
		"SettleRunStatus":         SettleRunStatus(settleRunDocOf(true)),
		"SettleRunFormPage":       SettleRunFormPage(signedIn(), settleRunFormOf(true)),
		"settle run form plain":   settleRunFormPage(settleRunFormOf(false)),
		"settle run form nothing": settleRunFormPage(SettleRunForm{Preview: &SettlePreview{Year: 2026, Period: 5}}),
		"settle run form barred":  settleRunFormPage(SettleRunForm{Barred: true}),
	}
}

// settleOrder is the trade fair's order.
var settleOrder = SettleOrder{ID: "o1", Code: "FAIR-26", Name: "Trade fair", Center: "1000", Path: InternalOrderPath("o1"),
	Status: Label{Key: i18n.SettleOrderReleased, Raw: "released"}}

// settleOrderPageOf is the order's settlements: one in force and one
// reversed with a next page, just settled, with the ways to settle and to
// reverse; or one of an order in a status the workspace does not know,
// with none.
func settleOrderPageOf(full bool) SettleOrderPage {
	if !full {
		o := settleOrder
		o.Status = Label{Raw: "archived"}
		return SettleOrderPage{Order: o}
	}
	return SettleOrderPage{Order: settleOrder, Settle: IntOrderSettlePath("o1"), More: IntOrderSettlementsPath("o1") + "?page=t2",
		Done: i18n.SettleDoneSettled, Reverse: &SettleAction{Action: SettlementReversePath("o1", "s2"), CSRF: "c", ETag: `"4"`, Key: "k", Entry: "100000043"},
		Rows: []SettleRow{{Year: 2026, Period: 6, Accounts: 2, Posted: day, At: day, Receiver: "2000", Amount: Money{Amount: "57.00", Currency: "EUR"},
			Entry: SettleEntry{Number: "100000043", Path: "/journal/entries/e2"}, By: Name{Text: "Avery"}},
			{Year: 2026, Period: 5, Accounts: 1, Posted: day, At: day, Receiver: "2000", Amount: Money{Amount: "100.00", Currency: "EUR"},
				Entry: SettleEntry{Number: "100000042"}, By: Name{Text: "Avery"}, Reversal: &SettleEntry{Number: "100000044", Path: "/journal/entries/e3"},
				ReversedAt: &day}}}
}

// settleFormOf is the settlement's form: refused with a year and a
// period that are not ones; or a new one.
func settleFormOf(refused bool) SettleForm {
	f := SettleForm{Order: settleOrder, CSRF: "c", ETag: `"4"`, Key: "k", Year: "2026"}
	if refused {
		r := refusal()
		f.Year, f.Period, f.YearError, f.PeriodError, f.Refusal = "26", "17", i18n.SettleYearInvalid, i18n.SettlePeriodInvalid, &r
	}
	return f
}

// settleRunListOf is the runs' list: a run reversed in part and one of a
// status the workspace does not know, with a next page and the way to a
// new one; or none.
func settleRunListOf(full bool) SettleRunList {
	if !full {
		return SettleRunList{}
	}
	n := int32(2)
	return SettleRunList{Tabs: []StatusTab{{Label: i18n.SettleRunsAll, Path: SettlementRunsPath, Current: true}}, New: NewSettlementRunPath,
		Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, More: SettlementRunsPath + "?page=t2",
		Rows: []SettleRunRow{{Path: SettlementRunPath("r1"), Company: "2000", Year: 2026, Period: 5, Status: Label{Key: i18n.SettleStatusCompleted, Raw: "completed"},
			Settled: &n, Refused: &n, Amount: &Money{Amount: "157.00", Currency: "EUR"}, Reversal: Label{Key: i18n.SettleOutcomePartly, Raw: "partly_reversed"},
			Started: day, By: Name{Text: "Avery"}},
			{Path: SettlementRunPath("r2"), Company: "2000", Year: 2026, Period: 6, Status: Label{Raw: "paused"}, Started: day, By: Name{Text: "Bot", Agent: true}}}}
}

// settleRunDocOf is a run: completed, reversed with a failure, its
// orders settled, refused and reversed or not, with the way to reverse
// it, just started; or one of a few named orders still running.
func settleRunDocOf(done bool) SettleRunDoc {
	n := int32(1)
	d := SettleRunDoc{ID: "r1", Company: "2000", Year: 2026, Period: 5, Named: 3, Posted: day, Started: day, By: Name{Text: "Avery"},
		Status: Label{Key: i18n.SettleStatusRunning, Raw: "running"}, Waiting: true,
		Tabs: []StatusTab{{Label: i18n.SettleRunsAll, Path: SettlementRunPath("r1"), Current: true}}}
	if !done {
		return d
	}
	r := refusal()
	d.Named, d.Waiting, d.Status = 0, false, Label{Key: i18n.SettleStatusCompleted, Raw: "completed"}
	d.Selected, d.Settled, d.Nothing, d.Refused, d.Pending, d.Amount = &n, &n, &n, &n, &n, &Money{Amount: "157.00", Currency: "EUR"}
	d.Error, d.Done, d.More = &r, i18n.SettleDoneStarted, SettlementRunPath("r1")+"?page=t2"
	d.Reverse = &SettleAction{Action: SettlementRunReversePath("r1"), CSRF: "c", ETag: `"2"`, Key: "k"}
	d.Reversal = &SettleRunReversal{Status: Label{Key: i18n.SettleStatusFailed, Raw: "failed"},
		Outcome: Label{Key: i18n.SettleOutcomePartly, Raw: "partly_reversed"}, Requested: day, By: Name{Text: "Blake"}, ToReverse: 2,
		Reversed: 1, Refused: 1, Amount: Money{Amount: "100.00", Currency: "EUR"}, Error: &r}
	d.Orders = []SettleRunOrder{{Code: "FAIR-26", Name: "Trade fair", Path: InternalOrderPath("o1"), Outcome: Label{Key: i18n.SettleOutcomeSettled, Raw: "settled"},
		Receiver: "2000", Amount: &Money{Amount: "100.00", Currency: "EUR"}, Entry: &SettleEntry{Number: "100000042", Path: "/journal/entries/e1"},
		Reversal: &SettleEntry{Number: "100000044"}, ReversalOutcome: Label{Key: i18n.SettleOutcomeReversed, Raw: "reversed"}},
		{Code: "NO-RULE", Name: "No rule", Path: InternalOrderPath("o2"), Outcome: Label{Key: i18n.SettleOutcomeRefused, Raw: "refused"},
			Refusal: &SettleReason{Message: i18n.SettleProblemRuleMissing, Code: "controlling.settlement_rule_missing"}},
		{Code: "OTHER", Name: "Other", Path: InternalOrderPath("o3"), Outcome: Label{Raw: "settled"}, ReversalOutcome: Label{Raw: "refused"},
			ReversalRefusal: &SettleReason{Detail: "Settled again since.", Code: "controlling.settlement_not_latest_x"}}}
	return d
}

// settleRunFormOf is the new run's form: refused, with the preview of a
// run with an order to settle and one refused, a next page and the form
// that starts it; or the form alone, its company not chosen.
func settleRunFormOf(previewed bool) SettleRunForm {
	f := SettleRunForm{Companies: []Option{{Value: "c1", Text: "Acme GmbH"}}, CompanyError: i18n.SettleCompanyNeeded, PeriodError: i18n.SettlePeriodNeeded}
	if !previewed {
		return f
	}
	r := refusal()
	n := int32(2)
	return SettleRunForm{Companies: []Option{{Value: "c1", Text: "Acme GmbH", Selected: true}}, Company: "c1", Year: "2026", Period: "5", Refusal: &r,
		Preview: &SettlePreview{Company: "2000", Year: 2026, Period: 5, Posted: day, Selected: 2, ToSettle: 1, Refused: 1,
			Amount: Money{Amount: "157.00", Currency: "EUR"}, More: NewSettlementRunPath + "?page=t2",
			Start: SettleStart{CSRF: "c", Key: "k", Company: "c1", Year: "2026", Period: "5"},
			Orders: []SettlePreviewOrder{{Code: "FAIR-26", Name: "Trade fair", Path: InternalOrderPath("o1"), Receiver: "2000",
				Outcome: Label{Key: i18n.SettleOutcomeSettle, Raw: "settle"}, Amount: &Money{Amount: "157.00", Currency: "EUR"}, Accounts: &n},
				{Code: "NO-RULE", Name: "No rule", Path: InternalOrderPath("o2"), Outcome: Label{Key: i18n.SettleOutcomeRefused, Raw: "refused"},
					Refusal: &SettleReason{Message: i18n.SettleProblemRuleMissing, Code: "controlling.settlement_rule_missing"}}}}}
}

// TestSettlePaths: the lane's addresses and its queries' ("" values left
// out).
func TestSettlePaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"a settlement's reversal": {SettlementReversePath("o1", "s1"), "/internal-orders/o1/settlements/s1/reverse"},
		"a run's reversal":        {SettlementRunReversePath("r1"), "/settlement-runs/r1/reverse"},
		"a run's status":          {SettlementRunStatusPath("r1"), "/settlement-runs/r1?part=status"},
		"an order's next page":    {IntOrderSettlementsFor("o1", url.Values{FieldPage: {"t2"}}), "/internal-orders/o1/settlements?page=t2"},
		"a company's runs":        {SettlementRunsFor(url.Values{FieldCompany: {"c1"}, FieldStatus: {""}}), "/settlement-runs?legal_entity_id=c1"},
		"a run's refused orders":  {SettlementRunFor("r1", url.Values{FieldSettleOutcome: {"refused"}}), "/settlement-runs/r1?outcome=refused"},
		"a preview":               {NewSettlementRunFor(url.Values{FieldPeriod: {"5"}}), "/settlement-runs/new?period=5"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestSettleForms: each form that posts sends its action the fields it
// names: the token, the If-Match of the document it posts on and its own
// key; the run's start what was previewed.
func TestSettleForms(t *testing.T) {
	for name, tc := range map[string]struct {
		form   templ.Component
		id     string
		action string
		fields string
	}{
		"settle":          {settleFormPage(settleFormOf(false)), "settle-form", IntOrderSettlePath("o1"), "csrf_token if_match idempotency_key fiscal_year period"},
		"reverse":         {settleOrderDocument(settleOrderPageOf(true)), "settle-reverse", SettlementReversePath("o1", "s2"), "csrf_token if_match idempotency_key"},
		"reverse the run": {settleRunDocument(settleRunDocOf(true)), "settle-run-reverse", SettlementRunReversePath("r1"), "csrf_token if_match idempotency_key"},
		"start the run": {settleRunFormPage(settleRunFormOf(true)), "settle-run-start", NewSettlementRunPath,
			"csrf_token idempotency_key legal_entity_id fiscal_year period"},
	} {
		t.Run(name, func(t *testing.T) {
			var form *html.Node
			for _, f := range elements(parse(t, locale(t), tc.form), "form") {
				if id, _ := attr(f, "id"); id == tc.id {
					form = f
				}
			}
			if form == nil {
				t.Fatalf("got no form %s", tc.id)
			}
			if got, _ := attr(form, "action"); got != tc.action {
				t.Errorf("action: got %q, want %q", got, tc.action)
			}
			names, values := formFields(form)
			if got := strings.Join(names, " "); got != tc.fields {
				t.Errorf("fields: got %q, want %q", got, tc.fields)
			}
			if values[CSRFField] != "c" || values[FieldIdempotency] != "k" {
				t.Errorf("hidden fields: got %v, want the token and the key", values)
			}
		})
	}
}

// TestSettlePages: what each page says and links to in its states.
func TestSettlePages(t *testing.T) {
	for name, tc := range map[string]struct {
		page     templ.Component
		has, not []string
	}{
		"settlements": {settleOrderDocument(settleOrderPageOf(true)), []string{`href="/internal-orders/o1/settle"`, `href="/journal/entries/e2"`,
			`href="/internal-orders/o1"`, "Reverses entry 100000043", "100000044", "Period 6 of 2026", "erp-btn--danger"}, nil},
		"settlements of an order in a status unknown": {settleOrderDocument(settleOrderPageOf(false)), []string{"archived", "not been settled yet"},
			[]string{"/settle\"", "settle-reverse"}},
		"the form": {settleFormPage(settleFormOf(true)), []string{"Enter a fiscal year from 1900 to 2999.", "Enter a period from 1 to 16.", `href="#settle-year"`,
			"erp-btn--danger", `href="/internal-orders/o1/settlements"`}, nil},
		"barred": {settleFormPage(SettleForm{Barred: true}), []string{"You may not settle internal orders."}, []string{"<form"}},
		"a run done": {settleRunDocument(settleRunDocOf(true)), []string{`href="/internal-orders/o2"`, "The order has no settlement rule",
			"Settled again since.", `href="/journal/entries/e1"`, "Every released order holding a balance", "Partly", "Settlements to reverse"},
			[]string{"hx-get"}},
		"a run running": {settleRunDocument(settleRunDocOf(false)), []string{`hx-get="/settlement-runs/r1?part=status"`, "every 2s", "updates on its own",
			"3 orders named"}, []string{"settle-run-reverse"}},
		"a preview": {settleRunFormPage(settleRunFormOf(true)), []string{"What the run would settle", "Orders to settle", `href="/settlement-runs/new?page=t2"`,
			"erp-btn--danger", `method="get"`}, nil},
		"a preview with nothing to settle": {settleRunFormPage(SettleRunForm{Preview: &SettlePreview{Year: 2026, Period: 5}}),
			[]string{"there is no run to start"}, []string{"settle-run-start"}},
		"runs": {SettleRuns(signedIn(), settleRunListOf(true)), []string{`href="/settlement-runs/new"`, `href="/settlement-runs/r1"`, "Partly reversed", "paused"}, nil},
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
