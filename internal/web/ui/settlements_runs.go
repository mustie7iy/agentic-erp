package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// settlePollSeconds is how often a running run's page asks for its
// status.
const settlePollSeconds = 2

// settleTones are the tones of the runs', the reversals' and the orders'
// statuses and outcomes the catalog names.
var settleTones = map[string]string{"queued": ds.Warning, "running": ds.Warning, "completed": ds.Success, "failed": ds.Danger,
	"reversed": ds.Info, "partly_reversed": ds.Warning, "not_reversed": ds.Danger, "pending": ds.Warning, "settled": ds.Success,
	"settle": ds.Success, "nothing_to_settle": ds.Neutral, "refused": ds.Danger}

// settleTag is a status or an outcome in its words, or the dash for none.
func settleTag(l Label) templ.Component {
	if l == (Label{}) {
		return none
	}
	return labelTag(l, settleTones[l.Raw])
}

// settleCount is a count the API gives once a run started, or the dash.
func settleCount(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return ds.Count(*n)
}

// settleWhy is why an order was or would be refused: the code in the
// person's words, else the API's detail, as data; the dash for none.
func settleWhy(r *SettleReason) templ.Component {
	switch {
	case r == nil:
		return none
	case r.Message != "":
		return ds.M(r.Message)
	default:
		return ds.Excerpt(r.Detail)
	}
}

// SettleRuns is the settlement runs' list (ADR-0064 As built, settlement
// run) on the list template: a company's or every run, the latest first,
// by status, each linked to its page, with the way to a new one.
func SettleRuns(s Shell, l SettleRunList) templ.Component {
	return Screen(s, statusList{Title: i18n.SettleNav, Lead: i18n.SettleRunsLead, TabsLabel: i18n.SettleRunsTabs, NewLabel: i18n.SettleRunNew,
		RefusedTitle: i18n.SettleRunsRefusedTitle, Path: SettlementRunsPath, FilterID: "settle-runs-company", New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return settleRunsTable(l) }))
}

// settleRunsTable is a page of runs.
func settleRunsTable(l SettleRunList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SettleNav),
		Columns: columns([]i18n.Key{i18n.SettleRunStarted, i18n.InvoiceCompany, i18n.SettlePeriodCol, i18n.SettleRunStatus, i18n.SettleRunSettled,
			i18n.SettleRunRefused, i18n.SettleRunAmount, i18n.SettleRunReversal, i18n.SettleRunBy}, i18n.SettleRunSettled, i18n.SettleRunRefused,
			i18n.SettleRunAmount),
		Empty:      ds.Empty{Icon: "arrow-circle-right", Title: ds.M(i18n.SettleRunsEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.DateTime(r.Started), ds.Code(r.Company), settlePeriod(r.Year, r.Period),
			settleTag(r.Status), settleCount(r.Settled), settleCount(r.Refused), optionalMoney(r.Amount), settleTag(r.Reversal), principal(r.By)}})
	}
	return t
}

// SettleRun is a settlement run on the document template: what it did,
// its reversal, its orders by outcome and the reversal's form; while it
// or its reversal runs, its status, asked for again until it has ended.
func SettleRun(s Shell, d SettleRunDoc) templ.Component {
	return Screen(s, settleRunDocument(d))
}

// settleRunDocument fills the document.
func settleRunDocument(d SettleRunDoc) ds.DocumentPage {
	title := ds.M(i18n.SettleRunTitle)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SettleNav), Href: SettlementRunsPath}, {Label: title}},
			Title:      title, Status: settleTag(d.Status),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(d.Company)},
				{Label: ds.M(i18n.SettlePeriodCol), Value: settlePeriod(d.Year, d.Period)}, {Label: ds.M(i18n.SettlePosted), Value: ds.Date(d.Posted)},
				{Label: ds.M(i18n.SettleRunStarted), Value: ds.DateTime(d.Started)}, {Label: ds.M(i18n.SettleRunBy), Value: principal(d.By)}}},
		},
		Notice: settleRunNotices(d),
		Body:   ds.Group(settleRunBody(d)...),
	}
}

// settleRunNotices are what was just done, the API's refusal of the
// reversal, and the problems that failed the run or its reversal.
func settleRunNotices(d SettleRunDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "settle-run-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	for _, r := range []*Refusal{d.Refusal, d.Error} {
		if r != nil {
			notices = append(notices, RefusalMessage(*r))
		}
	}
	if d.Reversal != nil && d.Reversal.Error != nil {
		notices = append(notices, RefusalMessage(*d.Reversal.Error))
	}
	return ds.Group(notices...)
}

// settleRunBody is the run's reversal form, what it did, its waiting
// status, its reversal and its orders.
func settleRunBody(d SettleRunDoc) []templ.Component {
	var body []templ.Component
	if d.Reverse != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.SettleActionsTitle), Forms: []ds.ActionForm{settleRunReverseForm(*d.Reverse)}})
	}
	body = append(body, ds.Card{Title: ds.M(i18n.SettleRunFactsTitle), Body: settleRunFacts(d)})
	if d.Waiting {
		body = append(body, ds.Card{Title: ds.M(i18n.SettleRunWaitingTitle), Body: ds.Group(
			ds.Live{Get: SettlementRunStatusPath(d.ID), Every: settlePollSeconds, Status: true, Body: SettleRunStatus(d)},
			ds.Note{Body: ds.M(i18n.SettleRunAuto), Muted: true}),
			Foot: ds.Link{Label: ds.M(i18n.SettleRunRefresh), Href: SettlementRunPath(d.ID), Standalone: true}})
	}
	if d.Reversal != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.SettleReversalTitle), Aside: settleTag(d.Reversal.Status), Body: settleReversalFacts(*d.Reversal)})
	}
	orders := ds.Card{Title: ds.M(i18n.SettleRunOrdersTitle), Body: ds.Group(statusTabs(i18n.SettleOutcomeTabs, d.Tabs), settleRunOrdersTable(d))}
	if d.OrdersRefusal != nil {
		orders.Body = RefusalMessage(*d.OrdersRefusal)
	}
	return append(body, orders)
}

// SettleRunStatus is a running run's status, as its page asks for it:
// the run's, and its reversal's once asked for.
func SettleRunStatus(d SettleRunDoc) templ.Component {
	items := []ds.Fact{{Label: ds.M(i18n.SettleRunStatus), Value: settleTag(d.Status)}}
	if d.Reversal != nil {
		items = append(items, ds.Fact{Label: ds.M(i18n.SettleReversalTitle), Value: settleTag(d.Reversal.Status)})
	}
	return ds.Facts{Rows: true, Items: items}
}

// settleRunFacts are which orders the run settles and, once started, its
// counts and the amount it settled.
func settleRunFacts(d SettleRunDoc) ds.Facts {
	scope := ds.M(i18n.SettleRunScopeAll)
	if d.Named > 0 {
		scope = ds.M(i18n.SettleRunScopeNamed, d.Named)
	}
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.SettleRunScope), Value: scope},
		{Label: ds.M(i18n.SettleRunSelected), Value: settleCount(d.Selected)}, {Label: ds.M(i18n.SettleRunSettled), Value: settleCount(d.Settled)},
		{Label: ds.M(i18n.SettleRunNothing), Value: settleCount(d.Nothing)}, {Label: ds.M(i18n.SettleRunRefused), Value: settleCount(d.Refused)},
		{Label: ds.M(i18n.SettleRunPending), Value: settleCount(d.Pending)}, {Label: ds.M(i18n.SettleRunAmount), Value: optionalMoney(d.Amount)}}}
}

// settleReversalFacts are the run's reversal: its outcome, who asked for
// it and when, its counts and the amount it reversed.
func settleReversalFacts(r SettleRunReversal) ds.Facts {
	return ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.SettleReversalOutcome), Value: settleTag(r.Outcome)},
		{Label: ds.M(i18n.SettleReversalRequested), Value: ds.DateTime(r.Requested)}, {Label: ds.M(i18n.SettleRunBy), Value: principal(r.By)},
		{Label: ds.M(i18n.SettleReversalToReverse), Value: ds.Count(r.ToReverse)}, {Label: ds.M(i18n.SettleReversalReversed), Value: ds.Count(r.Reversed)},
		{Label: ds.M(i18n.SettleRunRefused), Value: ds.Count(r.Refused)}, {Label: ds.M(i18n.SettleRunPending), Value: ds.Count(r.Pending)},
		{Label: ds.M(i18n.SettleReversalAmount), Value: money(r.Amount)}}}
}

// settleRunOrdersTable is a page of the run's orders: what became of
// each, its settlement's entry and, once the run's reversal was asked
// for, what became of its settlement's reversal.
func settleRunOrdersTable(d SettleRunDoc) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SettleRunOrdersTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.SettleOrderCol, i18n.SettleOrderName, i18n.SettleOutcomeCol, i18n.SettleReceiver, i18n.SettleAmount,
			i18n.SettleEntryCol, i18n.SettleWhy, i18n.SettleReversalTitle, i18n.SettleReversalEntry, i18n.SettleReversalWhy}, i18n.SettleAmount),
		Empty:      ds.Empty{Icon: "arrow-circle-right", Title: ds.M(i18n.SettleRunOrdersEmpty)},
		Pagination: ds.Pagination{Next: d.More},
	}
	for _, o := range d.Orders {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{codeLink(o.Code, o.Path), ds.Excerpt(o.Name), settleTag(o.Outcome), code(o.Receiver),
			optionalMoney(o.Amount), settleEntry(o.Entry), settleWhy(o.Refusal), settleTag(o.ReversalOutcome), settleEntry(o.Reversal),
			settleWhy(o.ReversalRefusal)}})
	}
	return t
}

// settleRunReverseForm reverses the run: a danger, its help saying what
// it posts back.
func settleRunReverseForm(a SettleAction) ds.ActionForm {
	return ds.ActionForm{ID: "settle-run-reverse", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.SettleRunReverseHint),
		Submit: ds.Button{Label: ds.M(i18n.SettleRunReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "settle-run-reverse-button"}}}
}
