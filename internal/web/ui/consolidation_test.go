package ui

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// consolidationComponents are the lane consolidation's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path.
func consolidationComponents() map[string]templ.Component {
	r := refusal()
	h := consolHeaderView(true)
	out := lksPickComponents() // the fields that waited for a kind, with their pick lists (lookups_lks_test.go)
	maps.Copy(out, map[string]templ.Component{
		"ConsolidationRuns":           ConsolidationRuns(signedIn(), consolList(true)),
		"consolidation runs plain":    consolListPage(consolList(false)),
		"consolidation runs invalid":  consolListPage(ConsolList{Invalid: true, Filters: ConsolFilters{Year: "x", YearError: i18n.ConsolYearInvalid}}),
		"consolidation runs refused":  consolListPage(ConsolList{Refusal: &r}),
		"ConsolidationRun":            ConsolidationRun(signedIn(), consolRunPage(true)),
		"consolidation run plain":     consolRunDocument(consolRunPage(false)),
		"consolidation run balances":  consolRunDocument(ConsolRunPage{Header: h, Balances: new(consolBalancesView())}),
		"consolidation balances none": consolBalancesCard(h, ConsolBalanceList{}),
		"consolidation balances bad":  consolBalancesCard(h, ConsolBalanceList{Invalid: true}),
		"consolidation balances no":   consolBalancesCard(h, ConsolBalanceList{Error: &r}),
		"consolidation run entries":   consolRunDocument(ConsolRunPage{Header: h, Entries: new(consolEntriesView())}),
		"consolidation entries no":    consolRunDocument(ConsolRunPage{Header: h, Entries: &ConsolEntryList{Error: &r}}),
		"ConsolidationDifferences":    ConsolidationDifferences(signedIn(), consolDifferencesView(true)),
		"consolidation differences":   consolDifferencesDocument(consolDifferencesView(false)),
		"consolidation differences x": consolDifferencesDocument(ConsolDifferencesPage{Header: h, ListError: &r}),
		"ConsolidationStatement":      ConsolidationStatement(signedIn(), consolStatementView(BalanceSheet)),
		"consolidation profit, loss":  consolStatementDocument(consolStatementView(ProfitAndLoss)),
		"consolidation statement no":  consolStatementDocument(ConsolStatementPage{Header: h, Refusal: &r}),
		"consolidation loss alone": consolStatementDocument(ConsolStatementPage{Header: consolHeaderView(false), Statement: ProfitAndLoss, Currency: "EUR",
			Totals: ConsolTotals{Profit: consolFigures("1.00")}}),
	})
	return out
}

// consolHeaderView is a run's header: final, out of date and superseding
// another with every fact, or a draft with the facts every run has.
func consolHeaderView(full bool) ConsolRunHeader {
	h := ConsolRunHeader{ID: "r1", Group: "ACME", GroupName: "Acme group", Year: 2026, Period: 11, Start: day, End: day,
		Status: Label{Key: i18n.ConsolStatusComputed}, Currency: "EUR", RateType: "average", ConfigVersion: 12, Statements: true}
	if full {
		h.Status, h.Stale, h.ComputedAt, h.FinalizedBy, h.FinalizedAt = Label{Key: i18n.ConsolStatusFinal}, true, &day, "Avery", &day
		h.SupersededBy, h.Supersedes = "/consolidation/r2", "/consolidation/r0"
	}
	return h
}

// consolList is the list: everything, or a page of one run.
func consolList(full bool) ConsolList {
	open := int32(2)
	rows := []ConsolRunRow{{Path: "/consolidation/r1", Group: "ACME", GroupName: "Acme group", Year: 2026, Period: 11, End: day,
		Status: Label{Key: i18n.ConsolStatusComputed}, Started: day}}
	if !full {
		return ConsolList{Rows: rows}
	}
	r := refusal()
	groups := []Option{{Value: "ACME", Text: "ACME Acme group", Selected: true}}
	rows = append(rows, ConsolRunRow{Status: Label{Key: i18n.ConsolStatusFinal}, Stale: true, Open: &open}, ConsolRunRow{Status: Label{Key: i18n.ConsolStatusFailed}},
		ConsolRunRow{Status: Label{Raw: "frozen"}})
	return ConsolList{Tabs: []StatusTab{{Label: i18n.ConsolStatusAll, Path: "/consolidation", Current: true}},
		Filters: ConsolFilters{Status: "final", Groups: groups, Year: "2026", Period: "13", PeriodError: i18n.ConsolPeriodInvalid}, Rows: rows,
		More: "/consolidation?page=t", StartRefusal: &r, AssetSheet: true,
		Start: &ConsolStartForm{CSRF: "c", Key: "k", Groups: groups, Year: "2026", Period: "11", GroupError: i18n.ConsolGroupNeeded}}
}

// consolRunPage is a run's page: a failed one being told so with a
// refusal, a notice, its decisions and its companies, or a waiting one
// that reads nothing yet and offers nothing.
func consolRunPage(full bool) ConsolRunPage {
	if !full {
		return ConsolRunPage{Header: consolHeaderView(false), Waiting: true, Why: i18n.ConsolNotYours}
	}
	r := refusal()
	return ConsolRunPage{Header: consolHeaderView(true), Done: i18n.ConsolDoneStarted, Refusal: &r,
		Problem: &ConsolRunProblem{Code: "consolidation.rate_missing", Detail: "No rate USD/EUR"},
		Actions: []ConsolAction{{Verb: ConsolFinalize, Action: "/consolidation/r1/finalize", CSRF: "c", ETag: `"3"`, Key: "k"},
			{Verb: ConsolDiscard, Action: "/consolidation/r1/discard", CSRF: "c", ETag: `"3"`, Key: "k"}},
		Members: []ConsolMember{{Code: "2000", Name: "Acme GmbH", Role: Label{Key: i18n.ConsolRoleParent}, Currency: "EUR", Rate: "1"},
			{Code: "1000", Name: "Acme Corp US", Role: Label{Key: i18n.ConsolRoleMember}, Currency: "USD", Ownership: "100", FirstYear: 2026, FirstPeriod: 11,
				Rate: "0.9", RateFrom: &day, Period: Label{Key: i18n.PeriodStatusOpen, Raw: "open"}}},
		Counts: []ConsolCount{{Status: Label{Key: i18n.ConsolDiffOpen}, Count: 1}}}
}

func eur(amount string) Money { return Money{Amount: amount, Currency: "EUR"} }

// consolBalancesView is a page of balances with a next page: a company
// account's with a partner, and a translation difference.
func consolBalancesView() ConsolBalanceList {
	local := Money{Amount: "1000.00", Currency: "USD"}
	booked := eur("850.00")
	return ConsolBalanceList{Kind: "balance", GroupAccount: "G1250", Companies: []Option{{Value: "c1", Text: "1000 Acme Corp US"}}, More: "/consolidation/r1?page=t",
		Locals: []Money{local}, Booked: booked, Group: eur("900.00"),
		Rows: []ConsolBalance{{Company: "1000", CompanyName: "Acme Corp US", Kind: Label{Key: i18n.ConsolKindBalance}, GroupAccount: ConsolAccount{"G1250", "IC"},
			Account: &ConsolAccount{"125000", "IC receivables"}, Partner: "2000 Acme GmbH", Local: &local, Booked: &booked, Group: eur("900.00"), Rate: "0.9"},
			{Company: "1000", Kind: Label{Key: i18n.ConsolKindCTA}, GroupAccount: ConsolAccount{"G3900", "CTA"}, Group: eur("-50.00")}}}
}

// consolEntriesView is a page of entries: one of an elimination between
// two companies, one of none.
func consolEntriesView() ConsolEntryList {
	return ConsolEntryList{Kind: "intercompany", More: "/consolidation/r1?page=t",
		Totals: []ConsolEntryTotal{{Kind: Label{Key: i18n.ConsolEntryIntercompany}, Count: 2, Debits: eur("900.00")}},
		Entries: []ConsolEntry{{Number: 1, Kind: Label{Key: i18n.ConsolEntryIntercompany}, Elimination: "IC_BALANCES Receivables", Company: "1000 Acme Corp US",
			Partner: "2000 Acme GmbH", Debits: eur("900.00"), Lines: []ConsolEntryLine{{Line: 1, GroupAccount: ConsolAccount{"G1250", "IC"}, Company: "1000 Acme Corp US",
				Account: &ConsolAccount{"125000", "IC receivables"}, Partner: "2000 Acme GmbH", Amount: eur("-900.00")},
				{Line: 2, GroupAccount: ConsolAccount{"G6950", "Differences"}, Component: "difference", Amount: eur("5.00")}}},
			{Number: 2, Kind: Label{Raw: "other"}, Company: "1000 Acme Corp US", Debits: eur("0.00")}}}
}

// consolDifference is a difference: open, or accepted with who, when and
// why.
func consolDifference(open bool) ConsolDifference {
	amount, tolerance := eur("-895.00"), eur("10.00")
	d := ConsolDifference{Elimination: "IC_BALANCES Receivables", Company: "1000", CompanyName: "Acme Corp US", Partner: "2000 Acme GmbH",
		Status: Label{Key: i18n.ConsolDiffOpen}, Amount: eur("900.00"), PartnerAmount: &amount, Difference: &tolerance, Tolerance: &tolerance}
	if open {
		d.Accept = "/consolidation/r1/differences?accept=d1"
		return d
	}
	d.Status, d.AcceptedBy, d.AcceptedAt, d.Reason = Label{Key: i18n.ConsolDiffAccepted}, "Avery", &day, "Rates"
	return d
}

// consolDifferencesView are a run's differences: with an acceptance, a
// refusal and totals, or a plain page.
func consolDifferencesView(full bool) ConsolDifferencesPage {
	if !full {
		return ConsolDifferencesPage{Header: consolHeaderView(false), Rows: []ConsolDifference{consolDifference(true)}}
	}
	r := refusal()
	accepted := consolDifference(false)
	accepted.AcceptedAt = nil
	return ConsolDifferencesPage{Header: consolHeaderView(true), Done: i18n.ConsolDoneAccepted, Refusal: &r, More: "/consolidation/r1/differences?page=t",
		Tabs: []StatusTab{{Label: i18n.ConsolDiffOpen, Path: "/consolidation/r1/differences?status=open", Current: true}},
		Rows: []ConsolDifference{consolDifference(true), consolDifference(false), accepted,
			{Status: Label{Key: i18n.ConsolDiffMatched}, Amount: eur("1.00")}, {Status: Label{Raw: "new"}, Amount: eur("1.00")}},
		Totals: []ConsolDifferenceTotal{{Status: Label{Key: i18n.ConsolDiffOpen}, Count: 1, Amount: eur("900.00")}},
		Accept: &ConsolAcceptForm{Action: ConsolAcceptPath("r1"), ID: "d1", CSRF: "c", ETag: `"2"`, Key: "k", Difference: consolDifference(true),
			Text: "r", TextError: i18n.ActionReasonNeeded, Cancel: "/consolidation/r1/differences"}}
}

func consolFigures(v string) ConsolFigures { return ConsolFigures{eur(v), eur("0.00"), eur(v)} }

// consolStatementView is a statement with every total the API gives for
// it, an account of each type, one with a role and one of a type the
// workspace does not know; the profit and loss on a later page, with its
// translation reserve.
func consolStatementView(statement string) ConsolStatementPage {
	f := func(v string) *ConsolFigures { return new(consolFigures(v)) }
	line := func(number, kind string) ConsolAccountLine {
		return ConsolAccountLine{Account: ConsolAccount{number, "Account " + number}, Type: kind, Balances: "/consolidation/r1?tab=balances&group_account=" + number,
			Figures: consolFigures("100.00")}
	}
	sp := ConsolStatementPage{Header: consolHeaderView(true), Statement: statement, Currency: "EUR"}
	if statement == BalanceSheet {
		cta := line("G3900", "equity")
		cta.Role = Label{Key: i18n.ConsolRoleCTA, Raw: "cta"}
		sp.Accounts = []ConsolAccountLine{line("G1000", "asset"), line("G2000", "liability"), cta, line("G9000", "memo")}
		sp.Totals = ConsolTotals{Assets: f("100.00"), Liabilities: f("-60.00"), Equity: f("-30.00"), Profit: consolFigures("-10.00")}
		return sp
	}
	sp.Header = consolHeaderView(false)
	sp.Accounts = []ConsolAccountLine{line("G4000", "revenue"), line("G5000", "expense")}
	sp.Totals = ConsolTotals{Revenue: f("-100.00"), Expenses: f("60.00"), Profit: consolFigures("-40.00"), NonControlling: f("0.00"), Owners: f("-40.00"),
		OtherComprehensive: f("-5.00"), RevaluationTranslation: f("-1.00"), NetInvestment: f("0.00"), TotalComprehensive: f("-45.00"),
		ComprehensiveNonControlling: f("0.00"), ComprehensiveOwners: f("-45.00")}
	sp.More, sp.Paged, sp.OpeningRun = "/consolidation/r1/statements/profit_and_loss?page=t", true, "/consolidation/r0"
	sp.Reserve = []ConsolReserve{{Code: "1000", Name: "Acme Corp US", Role: Label{Key: i18n.ConsolRoleMember}, Ownership: "100", Opening: eur("-60.00"),
		Difference: eur("-40.00"), Closing: eur("-100.00"), Revaluation: eur("-4.00"), NetInvestment: eur("0.00"), NonControlling: eur("0.00"),
		Owners: eur("-40.00")}}
	return sp
}

// TestConsolidationPaths: the lane's addresses.
func TestConsolidationPaths(t *testing.T) {
	for name, tc := range map[string]struct{ got, want string }{
		"list":        {ConsolRunsPath(url.Values{"status": {"final"}, "period": {""}}), "/consolidation?status=final"},
		"run":         {ConsolRunPath("r1"), "/consolidation/r1"},
		"differences": {ConsolDifferencesList("r1", url.Values{"status": {""}}), "/consolidation/r1/differences"},
		"statement":   {ConsolStatementPath("r1", BalanceSheet), "/consolidation/r1/statements/balance_sheet"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

// TestConsolidationForms: each form of the lane posts the CSRF token
// first, then the version it was read at (If-Match) where it changes a
// run or a difference, its idempotency key and its own fields, in this
// order; its button keeps its id.
func TestConsolidationForms(t *testing.T) {
	const decide = "csrf_token if_match idempotency_key"
	run := consolRunPage(true)
	finalize, discard := run, run
	finalize.Actions, discard.Actions = run.Actions[:1], run.Actions[1:]
	for name, tc := range map[string]struct {
		form   templ.Component
		action string
		fields string
		button string
	}{
		"start":    {consolStartForm(*consolList(true).Start), ConsolStartPath, "csrf_token idempotency_key group_code fiscal_year period", "start-button"},
		"finalize": {consolActions(finalize), "/consolidation/r1/finalize", decide, "run-finalize-button"},
		"discard":  {consolActions(discard), "/consolidation/r1/discard", decide, "run-discard-button"},
		"accept":   {consolAcceptCard(*consolDifferencesView(true).Accept), "/consolidation/r1/differences/accept", decide + " difference comment", "accept-button"},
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
			if got, has := values[FieldIfMatch]; has && got != `"3"` && got != `"2"` {
				t.Errorf("If-Match: got %q, want the version read", got)
			}
			button := find(form, "button")
			if got, _ := attr(button, "id"); got != tc.button {
				t.Errorf("button: got id %q, want %q", got, tc.button)
			}
		})
	}
}

// TestConsolidationStatements: a statement shows the API's figures and
// nothing else. The balance sheet has its three sections, each closed by
// the API's total, an account of an unknown type under its own heading
// and the profit closing it; the profit and loss has revenue, expenses,
// the profit with its attribution, other comprehensive income with its
// parts and total comprehensive income. A total the API does not give is
// not shown, and no figure appears that the page was not given.
func TestConsolidationStatements(t *testing.T) {
	for name, tc := range map[string]struct {
		page  ConsolStatementPage
		wants []string
		not   []string
	}{
		"balance sheet": {consolStatementView(BalanceSheet), []string{
			"Assets", "G1000", "Total assets", "Liabilities", "Total liabilities", "Equity", "Translation reserve", "Total equity", "Other accounts", "G9000",
			"Profit or loss of the fiscal year through the period", "(60.00)", "(30.00)", "(10.00)", "sum to zero"},
			[]string{"Total revenue", "Other comprehensive income", "Total comprehensive income", "continue on another page"}},
		"profit and loss": {consolStatementView(ProfitAndLoss), []string{
			"Revenue", "Total revenue", "Expenses", "Total expenses", "Attributable to non-controlling interests", "Attributable to owners of the parent",
			"Other comprehensive income", "of which translation of group-currency revaluation differences", "Total comprehensive income", "(45.00)",
			"continue on another page", "Translation reserve by company", "The run the reserve opens from"},
			[]string{"Total assets", "Other accounts"}},
		"profit alone": {ConsolStatementPage{Header: consolHeaderView(false), Statement: ProfitAndLoss, Currency: "EUR",
			Totals: ConsolTotals{Profit: consolFigures("1.00")}}, []string{"Profit or loss of the fiscal year through the period", "1.00"},
			[]string{"Total revenue", "Total expenses", `rowgroup">Other comprehensive income`, "Total comprehensive income", "Attributable", "Translation reserve by company"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := markup(t, consolStatementDocument(tc.page))
			for _, w := range tc.wants {
				if !strings.Contains(got, w) {
					t.Errorf("got %s, want %q in it", got, w)
				}
			}
			for _, n := range tc.not {
				if strings.Contains(got, n) {
					t.Errorf("got %q in it, want none", n)
				}
			}
			if n := strings.Count(got, "<table"); n > 2 {
				t.Errorf("tables: got %d, want the statement as one (and the reserve)", n)
			}
		})
	}
	sheet := markup(t, consolStatementDocument(consolStatementView(BalanceSheet)))
	if want := `href="/consolidation/r1?tab=balances&amp;group_account=G1000"`; !strings.Contains(sheet, want) {
		t.Errorf("got %s, want the account's link %s to its balances", sheet, want)
	}
}

// TestConsolidationTabs: the run's parts are links, the page's own
// marked; a run without statements offers none, and a statement's page
// for it says they come once it is computed.
func TestConsolidationTabs(t *testing.T) {
	h := consolHeaderView(false)
	h.Tab = ProfitAndLoss
	got := markup(t, consolTabs(h))
	for _, want := range []string{`href="/consolidation/r1"`, `href="/consolidation/r1?tab=balances"`, `href="/consolidation/r1?tab=entries"`,
		`href="/consolidation/r1/differences"`, `href="/consolidation/r1/statements/balance_sheet"`,
		`aria-current="page" class="erp-tab" href="/consolidation/r1/statements/profit_and_loss"`} {
		if !strings.Contains(got, want) {
			t.Errorf("got %s, want %s in it", got, want)
		}
	}
	if n := strings.Count(got, "aria-current"); n != 1 {
		t.Errorf("current tabs: got %d, want 1", n)
	}
	h.Statements = false
	if got := markup(t, consolTabs(h)); strings.Contains(got, "/statements/") {
		t.Errorf("a run without statements: got %s, want no statement offered", got)
	}
	notYet := markup(t, consolStatementDocument(ConsolStatementPage{Header: h, Statement: ProfitAndLoss, NotYet: true}))
	if !strings.Contains(notYet, `id="consol-stmt-not-yet"`) || strings.Contains(notYet, "<table") {
		t.Errorf("a run without statements: got %s, want the notice alone", notYet)
	}
}
