package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CarryForwards is the balance carry-forward runs' list (ADR-0060 §5, §7)
// on the list template: the runs by status as tabs, filtered by company
// and fiscal year, each linked to its page, and above them the run of a
// year for a person who may run it. Every figure is the API's.
func CarryForwards(s Shell, l CarryList) templ.Component {
	return Screen(s, carryListPage(l))
}

// carryListPage fills the list: the run's form, the notice of a run just
// made and the refusals are its notices.
func carryListPage(l CarryList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.YearEndNav), Href: YearEndPath}, {Label: ds.M(i18n.YearEndCarryTitle)}},
			Title:      ds.M(i18n.YearEndCarryTitle), Sub: ds.M(i18n.YearEndCarryLead), Tabs: statusTabs(i18n.YearEndCarryStatusNav, l.Tabs)},
		Filters: yearEndFilters(CarryForwardsPath, CarryForwardsFor(statusOnly(l.Filters.Status)), "carry", l.Filters),
	}
	var notices []templ.Component
	if l.DoneNotice != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "carry-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(l.DoneNotice)})
	}
	if l.RunRefusal != nil {
		notices = append(notices, RefusalMessage(*l.RunRefusal))
	}
	if l.Run != nil {
		notices = append(notices, ds.Card{Body: yearEndStartForm(*l.Run, CarryRunPath, "carry-run", i18n.YearEndCarryRunTitle, i18n.YearEndCarryRunLead,
			i18n.YearEndCarryRunSubmit)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.YearEndCarryRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = carryRunsTable(l)
	}
	p.Notice = noticeGroup(notices)
	return p
}

// carryRunsTable is a page of runs, the newest first.
func carryRunsTable(l CarryList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.YearEndCarryListLabel),
		Columns: []ds.Column{{Label: ds.M(i18n.InvoiceCompany)}, {Label: ds.M(i18n.PeriodLedger)}, {Label: ds.M(i18n.YearEndCarryYears)},
			{Label: ds.M(i18n.YearEndColStatus)}, {Label: ds.M(i18n.YearEndCarryBasis)}, {Label: ds.M(i18n.YearEndCarryResult), Numeric: true},
			{Label: ds.M(i18n.YearEndCarryRows), Numeric: true}, {Label: ds.M(i18n.YearEndCarryRunBy)}, {Label: ds.M(i18n.YearEndCarryRunAt)}},
		Empty:      ds.Empty{Icon: "arrow-right", Title: ds.M(i18n.YearEndCarryEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			yearEndCompany(r.CompanyCode, r.Company), ds.Data(r.Ledger), ds.M(i18n.YearEndCarryInto, yearText(r.From), yearText(r.To)),
			carryState(r.Status, r.Stale), labelMsg(r.Basis), money(r.Result), ds.Count(r.Rows), party(r.RunBy), ds.Date(r.RunAt.UTC()),
		}})
	}
	return t
}

// carryState is a run's state in words: its status, and that it is stale.
func carryState(status Label, stale bool) templ.Component {
	tone := ds.Neutral
	if status.Key == i18n.YearEndCarryCurrent {
		tone = ds.Success
	}
	state := []templ.Component{labelTag(status, tone)}
	if stale {
		state = append(state, ds.Value(" "), ds.Tag{Label: ds.M(i18n.YearEndCarryStale), Tone: ds.Warning})
	}
	return ds.Group(state...)
}

// CarryForward is one carry-forward run on the document template: its
// summary in the header, the periods that make it stale, its totals as
// the API gives them, and its rows, the next year's opening balances, a
// page at a time.
func CarryForward(s Shell, cp CarryPage) templ.Component {
	return Screen(s, carryDocument(cp))
}

// carryDocument fills the document.
func carryDocument(cp CarryPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.YearEndNav), Href: YearEndPath}, {Label: ds.M(i18n.YearEndCarryTitle), Href: cp.Back},
				{Label: ds.M(i18n.YearEndCarryOneTitle)}},
			Title:  ds.M(i18n.YearEndCarryHeading, yearText(cp.From), yearText(cp.To)),
			Status: carryState(cp.Status, cp.Stale),
			Facts:  carryFacts(cp),
		},
		Body: ds.Group(carryTotalsCard(cp), carryBalancesCard(cp)),
	}
	if cp.Stale {
		body := []templ.Component{ds.M(i18n.YearEndCarryStaleBody)}
		for _, o := range cp.Opened {
			body = append(body, ds.Value(" "), ds.M(i18n.YearEndCarryOpenedPeriod, o.Ledger, o.Period, yearText(o.Year)))
		}
		p.Notice = ds.Message{Tone: ds.Warning, ID: "carry-stale", Title: ds.M(i18n.YearEndCarryStaleTitle), Body: ds.Group(body...)}
	}
	if cp.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Audit, Icon: "history"}
	}
	return p
}

// carryFacts are a run's key facts; the names are the API's.
func carryFacts(cp CarryPage) ds.Facts {
	items := []ds.Fact{
		{Label: ds.M(i18n.InvoiceCompany), Value: yearEndCompany(cp.CompanyCode, cp.Company)},
		{Label: ds.M(i18n.PeriodLedger), Value: ds.Data(cp.Ledger)},
		{Label: ds.M(i18n.YearEndCarryBasis), Value: labelMsg(cp.Basis)},
	}
	if cp.ChainedFrom != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.YearEndCarryChained), Value: ds.Link{Label: ds.M(i18n.YearEndCarryOpenRun), Href: cp.ChainedFrom}})
	}
	items = append(items, ds.Fact{Label: ds.M(i18n.YearEndCarryRetained), Value: ds.Data(cp.Retained)},
		ds.Fact{Label: ds.M(i18n.YearEndCarryRows), Value: ds.Count(cp.Rows)},
		ds.Fact{Label: ds.M(i18n.YearEndCarryRunBy), Value: party(cp.RunBy)},
		ds.Fact{Label: ds.M(i18n.YearEndCarryRunAt), Value: ds.Date(cp.RunAt.UTC())})
	if cp.SupersededBy != "" {
		items = append(items, ds.Fact{Label: ds.M(i18n.YearEndCarrySupersededBy), Value: ds.Link{Label: ds.M(i18n.YearEndCarryOpenRun), Href: cp.SupersededBy}},
			ds.Fact{Label: ds.M(i18n.YearEndCarrySupersededAt), Value: yearEndDay(cp.SupersededAt)})
	}
	return ds.Facts{Items: items}
}

// carryTotalsCard is the run's totals: over every currency in local and
// group currency, then per transaction currency. They are the API's
// figures of the whole run; nothing is summed here.
func carryTotalsCard(cp CarryPage) ds.Card {
	overall := ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.YearEndCarryResult), Value: money(cp.ResultLC)},
		{Label: ds.M(i18n.YearEndCarryDebitLC), Value: money(cp.DebitLC)},
		{Label: ds.M(i18n.YearEndCarryCrLC), Value: money(cp.CreditLC)},
		{Label: ds.M(i18n.YearEndCarryResultGC), Value: money(cp.ResultGC)},
		{Label: ds.M(i18n.YearEndCarryDebitGC), Value: money(cp.DebitGC)},
		{Label: ds.M(i18n.YearEndCarryCrGC), Value: money(cp.CreditGC)},
	}}
	t := ds.Table{
		Caption: ds.M(i18n.YearEndCarryTotalsCaption),
		Columns: []ds.Column{{Label: ds.M(i18n.YearEndCarryCurrency)}, {Label: ds.M(i18n.YearEndCarryYearResult), Numeric: true},
			{Label: ds.M(i18n.YearEndCarryDebit), Numeric: true}, {Label: ds.M(i18n.YearEndCarryCr), Numeric: true},
			{Label: ds.M(i18n.YearEndCarryYearResultLC), Numeric: true}, {Label: ds.M(i18n.YearEndCarryDebitLC), Numeric: true},
			{Label: ds.M(i18n.YearEndCarryCrLC), Numeric: true}},
		Density: "compact",
	}
	for _, tot := range cp.Totals {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(tot.Currency), money(tot.Result), money(tot.Debit), money(tot.Credit),
			money(tot.ResultLC), money(tot.DebitLC), money(tot.CreditLC)}})
	}
	return ds.Card{Title: ds.M(i18n.YearEndCarryTotalsTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.YearEndCarrySignNote), Muted: true}, overall, t)}
}

// carryBalancesCard is a page of the run's rows by account number, or the
// API's refusal to list them in their place.
func carryBalancesCard(cp CarryPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.YearEndCarryBalancesTitle)}
	if cp.BalancesError != nil {
		c.Body = RefusalMessage(*cp.BalancesError)
		return c
	}
	t := ds.Table{
		Caption: ds.M(i18n.YearEndCarryBalancesTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.YearEndCarryAccount)}, {Label: ds.M(i18n.YearEndCarryAccountName)}, {Label: ds.M(i18n.YearEndCarryAccountType)},
			{Label: ds.M(i18n.YearEndCarryKind)}, {Label: ds.M(i18n.YearEndCarryAmount), Numeric: true},
			{Label: ds.M(i18n.YearEndCarryAmountLC), Numeric: true}, {Label: ds.M(i18n.YearEndCarryAmountGC), Numeric: true}},
		Empty:      ds.Empty{Icon: "arrow-right", Title: ds.M(i18n.YearEndCarryBalancesNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: cp.BalancesMore},
	}
	for _, b := range cp.Balances {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(b.Number), ds.Data(b.Name), labelMsg(b.Type), labelMsg(b.Kind),
			money(b.Amount), money(b.AmountLC), money(b.AmountGC)}})
	}
	c.Body = t
	return c
}
