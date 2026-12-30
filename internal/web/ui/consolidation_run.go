package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConsolidationRun is one consolidation run on the document template
// (ADR-0085): its group, period and status in the header with its parts
// as tabs, then what was done or refused, the person's decisions, and the
// part chosen: its companies, its translated balances or its elimination
// entries.
func ConsolidationRun(s Shell, rp ConsolRunPage) templ.Component {
	return Screen(s, consolRunDocument(rp))
}

// consolRunDocument fills the document.
func consolRunDocument(rp ConsolRunPage) ds.DocumentPage {
	var notices, body []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	notices = append(notices, consolRunState(rp)...)
	if rp.Why != "" || len(rp.Actions) > 0 {
		body = append(body, consolActions(rp))
	}
	switch {
	case rp.Balances != nil:
		body = append(body, consolBalancesCard(rp.Header, *rp.Balances))
	case rp.Entries != nil:
		body = append(body, consolEntriesCards(rp.Header, *rp.Entries)...)
	default:
		body = append(body, consolMembersCard(rp.Members))
		if len(rp.Counts) > 0 {
			body = append(body, consolCountsCard(rp.Header, rp.Counts))
		}
	}
	return ds.DocumentPage{Header: consolRunHeader(rp.Header), Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// consolRunState says what state stands in the way of the run's figures:
// it is still being computed, it failed, or its figures may be out of
// date.
func consolRunState(rp ConsolRunPage) []templ.Component {
	var out []templ.Component
	if rp.Waiting {
		out = append(out, ds.Message{Title: ds.M(i18n.ConsolWaitingTitle), Body: ds.M(i18n.ConsolWaitingBody),
			Actions: ds.Link{Label: ds.M(i18n.ConsolReload), Href: ConsolRunPath(rp.Header.ID), Inline: true}})
	}
	if rp.Problem != nil {
		out = append(out, ds.Message{Tone: ds.Danger, ID: "run-problem", Title: ds.M(i18n.ConsolFailedTitle),
			Body: ds.Group(ds.Note{Body: ds.Data(rp.Problem.Detail), Data: true},
				ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.RefusalCode), Value: ds.Code(rp.Problem.Code)}}})})
	}
	if rp.Header.Stale {
		out = append(out, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.ConsolStaleTitle), Body: ds.M(i18n.ConsolStaleBody)})
	}
	return out
}

// consolCrumbs is where a run's page is: the runs' list, then the run.
func consolCrumbs(h ConsolRunHeader) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.ConsolNav), Href: ConsolidationPath}, {Label: ds.Raw(h.Group)}}
}

// consolRunHeader is the top of each of a run's pages: its group and
// status, its key facts, and its parts as tabs.
func consolRunHeader(h ConsolRunHeader) ds.PageHeader {
	facts := []ds.Fact{
		{Label: ds.M(i18n.ConsolGroup), Value: ds.Data(h.GroupName)},
		{Label: ds.M(i18n.ConsolPeriod), Value: ds.M(i18n.PeriodHeading, h.Period, yearText(h.Year))},
		{Label: ds.M(i18n.ConsolPeriodStart), Value: ds.Date(h.Start)}, {Label: ds.M(i18n.ConsolPeriodEnd), Value: ds.Date(h.End)},
		{Label: ds.M(i18n.ConsolCurrency), Value: ds.Code(h.Currency)}, {Label: ds.M(i18n.ConsolRateType), Value: ds.Code(h.RateType)},
		{Label: ds.M(i18n.ConsolConfigVersion), Value: number(h.ConfigVersion)},
	}
	// Days in UTC, as the other documents' headers: no screen states a
	// time's zone yet.
	if h.ComputedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolComputedAt), Value: ds.Date(h.ComputedAt.UTC())})
	}
	if h.FinalizedBy != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolFinalizedBy), Value: party(h.FinalizedBy)})
	}
	if h.FinalizedAt != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolFinalizedAt), Value: ds.Date(h.FinalizedAt.UTC())})
	}
	if h.SupersededBy != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolSupersededBy), Value: ds.Link{Label: ds.M(i18n.ConsolOpenRun), Href: h.SupersededBy}})
	}
	if h.Supersedes != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolSupersedes), Value: ds.Link{Label: ds.M(i18n.ConsolOpenRun), Href: h.Supersedes}})
	}
	return ds.PageHeader{Breadcrumb: consolCrumbs(h), Title: ds.M(i18n.ConsolRunTitle), Code: h.Group, Status: consolState(h.Status, h.Stale),
		Facts: ds.Facts{Items: facts}, Tabs: consolTabs(h)}
}

// consolTabs are a run's parts, each a link: the parts of its own page by
// the tab parameter, its differences and, when it has them, its two
// statements on pages of their own.
func consolTabs(h ConsolRunHeader) ds.Tabs {
	run := ConsolRunPath(h.ID)
	tabs := ds.Tabs{Label: ds.M(i18n.ConsolTabsLabel)}
	for _, t := range []struct {
		tab   string
		label i18n.Key
		href  string
	}{
		{ConsolCompanies, i18n.ConsolTabCompanies, run},
		{ConsolBalances, i18n.ConsolTabBalances, run + "?" + TabParam + "=" + ConsolBalances},
		{ConsolEntries, i18n.ConsolTabEntries, run + "?" + TabParam + "=" + ConsolEntries},
		{ConsolDifferences, i18n.ConsolTabDifferences, ConsolDifferencesPath(h.ID)},
		{BalanceSheet, i18n.ConsolTabBalanceSheet, ConsolStatementPath(h.ID, BalanceSheet)},
		{ProfitAndLoss, i18n.ConsolTabProfitLoss, ConsolStatementPath(h.ID, ProfitAndLoss)},
	} {
		if (t.tab == BalanceSheet || t.tab == ProfitAndLoss) && !h.Statements {
			continue
		}
		tabs.Items = append(tabs.Items, ds.Tab{Label: ds.M(t.label), Href: t.href, Current: h.Tab == t.tab})
	}
	return tabs
}

// consolActionSpecs are what each decision's form says: finalizing is the
// page's primary action, discarding is not undone.
var consolActionSpecs = map[string]struct {
	Button, Hint i18n.Key
	Kind         string
}{
	ConsolFinalize: {i18n.ConsolFinalizeButton, i18n.ConsolFinalizeHint, ds.Primary},
	ConsolDiscard:  {i18n.ConsolDiscardButton, i18n.ConsolDiscardHint, ds.DangerKind},
}

// consolActions are the person's decisions on the run in its status, or
// why there are none, as the row of decisions at the head of the page
// (ds.Decisions): each a real form posting the CSRF token, the run's
// ETag as If-Match and its own idempotency key.
func consolActions(rp ConsolRunPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.ConsolActionsTitle)}
	if rp.Why != "" {
		d.Note = ds.Note{Body: ds.M(rp.Why)}
	}
	for _, a := range rp.Actions {
		spec := consolActionSpecs[a.Verb]
		d.Forms = append(d.Forms, ds.ActionForm{ID: "run-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Help: ds.M(spec.Hint), Hidden: sentHidden(a.ETag, a.Key),
			Submit: ds.Button{Label: ds.M(spec.Button), Kind: spec.Kind, Submit: true, Attrs: templ.Attributes{"id": "run-" + a.Verb + "-button"}}})
	}
	return d
}

// named is a code and the name it stands for, the name as data.
func named(code, name string) templ.Component {
	return ds.Group(ds.Code(code), ds.Value(" "), ds.Data(name))
}

// account is an account by number and name, or the dash for none.
func account(a *ConsolAccount) templ.Component {
	if a == nil {
		return none
	}
	return named(a.Number, a.Name)
}

// consolMembersCard is the run's companies, the parent first: each with
// its closing rate and its period's status when the run read its figures.
func consolMembersCard(members []ConsolMember) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolMembersTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolCompany)}, {Label: ds.M(i18n.ConsolMemberRole)}, {Label: ds.M(i18n.ConsolMemberCurrency)},
			{Label: ds.M(i18n.ConsolOwnership), Numeric: true}, {Label: ds.M(i18n.ConsolMemberFirst)}, {Label: ds.M(i18n.ConsolClosingRate), Numeric: true},
			{Label: ds.M(i18n.ConsolMemberRateFrom)}, {Label: ds.M(i18n.ConsolMemberPeriod)}},
		Empty: ds.Empty{Icon: "building-multiple", Title: ds.M(i18n.ConsolMembersNone)},
	}
	for _, m := range members {
		first, from, period := templ.Component(none), templ.Component(none), templ.Component(none)
		if m.FirstYear != 0 {
			first = ds.M(i18n.PeriodHeading, m.FirstPeriod, yearText(m.FirstYear))
		}
		if m.RateFrom != nil {
			from = ds.Date(*m.RateFrom)
		}
		if m.Period.Raw != "" {
			period = labelTag(m.Period, periodTone(m.Period))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{named(m.Code, m.Name), labelMsg(m.Role), ds.Code(m.Currency), decimal(m.Ownership), first,
			decimal(m.Rate), from, period}})
	}
	return ds.Card{Title: ds.M(i18n.ConsolMembersTitle), Body: t}
}

// decimal is a rate or a percentage as the API writes it (a plain decimal,
// never an amount), or the dash for none.
func decimal(v string) templ.Component {
	if v == "" {
		return none
	}
	return ds.Number(v)
}

// consolCountsCard is how many intercompany differences the run has in
// each status, as the API counts them, and the way to them.
func consolCountsCard(h ConsolRunHeader, counts []ConsolCount) ds.Card {
	facts := make([]ds.Fact, 0, len(counts))
	for _, c := range counts {
		facts = append(facts, ds.Fact{Label: labelMsg(c.Status), Value: number(c.Count)})
	}
	return ds.Card{Title: ds.M(i18n.ConsolTabDifferences), Body: ds.Facts{Items: facts},
		Foot: ds.Link{Label: ds.M(i18n.ConsolDifferencesOpen), Href: ConsolDifferencesPath(h.ID), Standalone: true}}
}

// consolBalancesCard is a page of the run's translated balances under
// their filters, with the API's totals over the filter below them; the
// API's refusal, or that a filter is not valid, in their place.
func consolBalancesCard(h ConsolRunHeader, b ConsolBalanceList) ds.Card {
	c := ds.Card{Title: ds.M(i18n.ConsolTabBalances)}
	filters := consolBalanceFilters(h, b)
	switch {
	case b.Invalid:
		c.Body = ds.Group(filters, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ConsolRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case b.Error != nil:
		c.Body = ds.Group(filters, RefusalMessage(*b.Error))
	default:
		c.Body = ds.Group(filters, consolBalanceLines(b))
	}
	return c
}

// consolBalanceFilters choose the balances: by kind, company and group
// account, a plain GET form that keeps the tab.
func consolBalanceFilters(h ConsolRunHeader, b ConsolBalanceList) ds.FilterBar {
	kinds := []ds.Option{{Value: "", Label: ds.M(i18n.ConsolKindAll)}}
	for _, k := range []struct {
		value string
		label i18n.Key
	}{{"balance", i18n.ConsolKindBalance}, {"prior_results", i18n.ConsolKindPrior}, {"cta", i18n.ConsolKindCTA}} {
		kinds = append(kinds, ds.Option{Value: k.value, Label: ds.M(k.label), Selected: b.Kind == k.value})
	}
	run := ConsolRunPath(h.ID)
	bar := ds.FilterBar{Action: run, Hidden: []ds.Hidden{{Name: TabParam, Value: ConsolBalances}}, Clear: run + "?" + url.Values{TabParam: {ConsolBalances}}.Encode(),
		Fields: []ds.Field{{Kind: ds.SelectField, ID: "balances-kind", Name: FieldBalanceKind, Label: ds.M(i18n.ConsolKind), Options: kinds}}}
	if b.Companies != nil {
		all := []ds.Option{{Value: "", Label: ds.M(i18n.FilterCompanyAll)}}
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "balances-company", Name: FieldCompany, Label: ds.M(i18n.ConsolCompany),
			Options: append(all, options(b.Companies)...)})
	}
	bar.Fields = append(bar.Fields, barSearch(ds.Field{ID: "balances-account", Name: FieldGroupAccount, Label: ds.M(i18n.ConsolGroupAccount),
		Help: ds.M(i18n.ConsolGroupAccountHint), Value: b.GroupAccount, Code: true}, b.Accounts, "", ""))
	return bar
}

// consolBalanceLines are the balances as a document's lines: the table,
// then the API's totals over the filter (never the page's, and never
// added up here).
func consolBalanceLines(b ConsolBalanceList) ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolTabBalances),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolCompany)}, {Label: ds.M(i18n.ConsolKind)}, {Label: ds.M(i18n.ConsolGroupAccount)},
			{Label: ds.M(i18n.ConsolCompanyAccount)}, {Label: ds.M(i18n.ConsolTradingPartner)}, {Label: ds.M(i18n.ConsolLocalAmount), Numeric: true},
			{Label: ds.M(i18n.ConsolClosingRate), Numeric: true}, {Label: ds.M(i18n.ConsolBookedAmount), Numeric: true},
			{Label: ds.M(i18n.ConsolGroupAmount), Numeric: true}},
		Empty:      ds.Empty{Title: ds.M(i18n.ConsolBalancesNone)},
		Pagination: ds.Pagination{Next: b.More},
	}
	for _, r := range b.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{named(r.Company, r.CompanyName), labelMsg(r.Kind), account(&r.GroupAccount),
			account(r.Account), ds.Data(r.Partner), optionalMoney(r.Local), decimal(r.Rate), optionalMoney(r.Booked), money(r.Group)}})
	}
	lines := ds.LineItems{Table: t}
	if len(b.Rows) > 0 {
		for _, l := range b.Locals {
			lines.Totals = append(lines.Totals, ds.Total{Label: ds.M(i18n.ConsolTotalLocal), Value: money(l)})
		}
		lines.Totals = append(lines.Totals, ds.Total{Label: ds.M(i18n.ConsolTotalBooked), Value: money(b.Booked)},
			ds.Total{Label: ds.M(i18n.ConsolTotalGroup), Value: money(b.Group), Grand: true})
	}
	return lines
}

// consolEntriesCards are a page of the run's elimination entries: the
// kinds as a filter with the API's totals by kind, then each entry with
// its lines; the API's refusal in their place.
func consolEntriesCards(h ConsolRunHeader, e ConsolEntryList) []templ.Component {
	kinds := []ds.Option{{Value: "", Label: ds.M(i18n.ConsolKindAll)}}
	for _, k := range []struct {
		value string
		label i18n.Key
	}{{"intercompany", i18n.ConsolEntryIntercompany}, {"investment", i18n.ConsolEntryInvestment}, {"nci", i18n.ConsolEntryNCI}} {
		kinds = append(kinds, ds.Option{Value: k.value, Label: ds.M(k.label), Selected: e.Kind == k.value})
	}
	run := ConsolRunPath(h.ID)
	filters := ds.FilterBar{Action: run, Hidden: []ds.Hidden{{Name: TabParam, Value: ConsolEntries}}, Clear: run + "?" + url.Values{TabParam: {ConsolEntries}}.Encode(),
		Fields: []ds.Field{{Kind: ds.SelectField, ID: "entries-kind", Name: FieldBalanceKind, Label: ds.M(i18n.ConsolKind), Options: kinds}}}
	head := ds.Card{Title: ds.M(i18n.ConsolTabEntries)}
	if e.Error != nil {
		head.Body = ds.Group(filters, RefusalMessage(*e.Error))
		return []templ.Component{head}
	}
	totals := ds.Table{
		Caption: ds.M(i18n.ConsolEntryTotals),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolKind)}, {Label: ds.M(i18n.ConsolEntryCount), Numeric: true}, {Label: ds.M(i18n.ConsolEntryDebits), Numeric: true}},
		Empty:   ds.Empty{Title: ds.M(i18n.ConsolEntriesNone)}, Density: "compact",
		Pagination: ds.Pagination{Next: e.More},
	}
	for _, tt := range e.Totals {
		totals.Rows = append(totals.Rows, ds.Row{Cells: []templ.Component{labelMsg(tt.Kind), number(tt.Count), money(tt.Debits)}})
	}
	head.Body = ds.Group(filters, totals)
	out := []templ.Component{head}
	for _, en := range e.Entries {
		out = append(out, consolEntryCard(en))
	}
	return out
}

// consolEntryCard is one elimination entry: what it eliminates between
// which companies, its lines, and its debits as the API sums them.
func consolEntryCard(e ConsolEntry) ds.Card {
	facts := []ds.Fact{{Label: ds.M(i18n.ConsolKind), Value: labelMsg(e.Kind)}}
	if e.Elimination != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolElimination), Value: ds.Data(e.Elimination)})
	}
	facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolCompany), Value: ds.Data(e.Company)})
	if e.Partner != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.ConsolPartner), Value: ds.Data(e.Partner)})
	}
	t := ds.Table{
		Caption: ds.M(i18n.ConsolEntryTitle, e.Number),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolLine), Numeric: true}, {Label: ds.M(i18n.ConsolGroupAccount)}, {Label: ds.M(i18n.ConsolCompany)},
			{Label: ds.M(i18n.ConsolCompanyAccount)}, {Label: ds.M(i18n.ConsolTradingPartner)}, {Label: ds.M(i18n.ConsolComponent)},
			{Label: ds.M(i18n.ConsolAmount), Numeric: true}},
	}
	for _, l := range e.Lines {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(l.Line), account(&l.GroupAccount), ds.Data(l.Company), account(l.Account),
			ds.Data(l.Partner), code(l.Component), money(l.Amount)}})
	}
	return ds.Card{Title: ds.M(i18n.ConsolEntryTitle, e.Number), Body: ds.Group(ds.Facts{Items: facts},
		ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.ConsolEntryDebits), Value: money(e.Debits), Grand: true}}})}
}
