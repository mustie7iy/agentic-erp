package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// DunningRuns is the dunning runs' list on the list template (ADR-0085):
// the runs by status as tabs, filtered by company in a plain GET form, the
// latest key date first, each linked to its page, and above them the
// start of a run for a person who may start one.
func DunningRuns(s Shell, l DunningList) templ.Component {
	return Screen(s, dunningListPage(l))
}

// dunningListPage fills the list: the new run and the refusals are its
// notices.
func dunningListPage(l DunningList) ds.ListPage {
	p := ds.ListPage{
		Header: ds.PageHeader{Title: ds.M(i18n.CollectionDunningTitle), Sub: ds.M(i18n.CollectionDunningLead),
			Tabs: statusTabs(i18n.CollectionStatusNav, l.Tabs)},
		Filters: dunningFilters(l),
	}
	var notices []templ.Component
	if l.StartRefusal != nil {
		notices = append(notices, RefusalMessage(*l.StartRefusal))
	}
	if l.Start != nil {
		notices = append(notices, ds.Card{Body: dunningStartForm(*l.Start)})
	}
	switch {
	case l.Invalid:
		notices = append(notices, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.CollectionDunningRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	default:
		p.Table = dunningRunsTable(l)
	}
	p.Notice = ds.Group(notices...)
	return p
}

// dunningFilters are the list's company, keeping the status.
func dunningFilters(l DunningList) ds.FilterBar {
	bar := ds.FilterBar{Action: DunningPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: l.Status}}, Clear: DunningFor(statusOnly(l.Status))}
	if l.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("dunning-company", l.Companies))
	}
	return bar
}

// dunningRunsTable is a page of runs, the latest key date first.
func dunningRunsTable(l DunningList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionDunningTitle),
		Columns: columns([]i18n.Key{i18n.CollectionKeyDate, i18n.CollectionCompany, i18n.CollectionStatus, i18n.CollectionNotices,
			i18n.CollectionOverdue, i18n.CollectionTotal, i18n.CollectionStarted}, i18n.CollectionNotices, i18n.CollectionOverdue, i18n.CollectionTotal),
		Empty:      ds.Empty{Icon: "mail", Title: ds.M(i18n.CollectionDunningEmpty), Body: ds.M(i18n.CollectionDunningEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Date(r.KeyDate), named(r.Company, r.CompanyName),
			labelTag(r.Status, dunningTone(r.Status)), number(r.Notices), money(r.Overdue), money(r.Total), ds.Date(r.Started.UTC())}})
	}
	return t
}

// dunningTone is the tone of a run's status; the word says it.
func dunningTone(l Label) string {
	switch l.Key {
	case i18n.CollectionRunConfirmed:
		return ds.Success
	case i18n.CollectionRunProposed:
		return ds.Info
	default:
		return ds.Neutral
	}
}

// dunningStartForm starts a run: the company and the key date, posted
// with the CSRF token and a fresh idempotency key. Its button is the
// list's primary action.
func dunningStartForm(f DunningStartForm) ds.Form {
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "start-company", Name: FieldCompany, Label: ds.M(i18n.CollectionCompany), Options: options(f.Companies),
			Required: true}, f.CompanyError),
		msgError(ds.Field{Kind: ds.DateField, ID: "start-key-date", Name: FieldKeyDate, Label: ds.M(i18n.CollectionKeyDate),
			Help: ds.M(i18n.CollectionKeyDateHint), Value: f.KeyDate, Required: true}, f.KeyDateError),
	}
	return ds.Form{Action: DunningStartPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.CollectionStartTitle), Help: ds.M(i18n.CollectionStartLead), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(i18n.CollectionStartSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "start-button"}}}
}

// DunningRun is one dunning run on the document template (ADR-0085): its
// company, key date, status and the API's totals in the header, then what
// was done or refused, the person's decisions, a page of its notices with
// their items, and the items it left out for their dispute cases.
func DunningRun(s Shell, rp DunningRunPage) templ.Component {
	return Screen(s, dunningRunDocument(rp))
}

// dunningRunDocument fills the document.
func dunningRunDocument(rp DunningRunPage) ds.DocumentPage {
	var notices, body []templ.Component
	if rp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(rp.Done)})
	}
	if rp.Refusal != nil {
		notices = append(notices, RefusalMessage(*rp.Refusal))
	}
	if rp.Header.Cancellation != "" {
		notices = append(notices, ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CollectionCancelledTitle), Body: ds.Data(rp.Header.Cancellation)})
	}
	if rp.Why != "" || len(rp.Actions) > 0 {
		body = append(body, dunningActions(rp))
	}
	body = append(body, dunningFiguresCard(rp.Header))
	if rp.NoticesError != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.CollectionNoticesTitle), Body: RefusalMessage(*rp.NoticesError)})
	} else {
		body = append(body, dunningNoticesCard(rp))
		if items, ok := dunningItemsCard(rp.Notices); ok {
			body = append(body, items)
		}
	}
	if len(rp.DisputedItems) > 0 {
		body = append(body, dunningDisputedCard(rp.DisputedItems))
	}
	return ds.DocumentPage{Header: dunningRunHeader(rp.Header), Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// dunningRunHeader is the top of a run's page: its company, key date and
// status, and the totals of what its notices ask for.
func dunningRunHeader(h DunningRunHeader) ds.PageHeader {
	facts := []ds.Fact{
		{Label: ds.M(i18n.CollectionCompany), Value: named(h.Company, h.CompanyName)},
		{Label: ds.M(i18n.CollectionKeyDate), Value: ds.Date(h.KeyDate)},
		{Label: ds.M(i18n.CollectionCurrency), Value: ds.Code(h.Currency)},
		{Label: ds.M(i18n.CollectionNotices), Value: number(h.Notices)},
		{Label: ds.M(i18n.CollectionItems), Value: number(h.Items)},
		{Label: ds.M(i18n.CollectionOverdue), Value: money(h.Overdue)},
		{Label: ds.M(i18n.CollectionCharges), Value: money(h.Charges)},
		{Label: ds.M(i18n.CollectionInterest), Value: money(h.Interest)},
		{Label: ds.M(i18n.CollectionTotal), Value: money(h.Total)},
		{Label: ds.M(i18n.CollectionStarted), Value: ds.Date(h.Started.UTC())},
	}
	return ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CollectionNavDunning), Href: DunningPath}, {Label: ds.Raw(h.Company)}},
		Title: ds.M(i18n.CollectionRunTitle), Code: h.Company, Status: labelTag(h.Status, dunningTone(h.Status)), Facts: ds.Facts{Items: facts}}
}

// dunningFiguresCard is the dunning procedure the run kept, and what it
// left out of its notices: below the minimum, disputed, blocked and
// promised, each as the API counts and adds it.
func dunningFiguresCard(h DunningRunHeader) ds.Card {
	rate := templ.Component(none)
	if h.InterestRate != "" {
		rate = ds.Number(h.InterestRate)
	}
	facts := []ds.Fact{
		{Label: ds.M(i18n.CollectionGraceDays), Value: number(h.GraceDays)},
		{Label: ds.M(i18n.CollectionMinimum), Value: money(h.Minimum)},
		{Label: ds.M(i18n.CollectionInterestRate), Value: rate},
		{Label: ds.M(i18n.CollectionBelowMinimum), Value: countAndAmount(h.BelowMinimum, h.BelowAmount)},
		{Label: ds.M(i18n.CollectionDisputedItems), Value: countAndAmount(h.Disputed, h.DisputedAmount)},
		{Label: ds.M(i18n.CollectionBlockedItems), Value: countAndAmount(h.Blocked, h.BlockedAmount)},
		{Label: ds.M(i18n.CollectionPromisedItems), Value: countAndAmount(h.Promised, h.PromisedAmount)},
		{Label: ds.M(i18n.CollectionChargeDocuments), Value: number(h.ChargeDocuments)},
	}
	return ds.Card{Title: ds.M(i18n.CollectionProcedureTitle), Body: ds.Facts{Items: facts}}
}

// countAndAmount is a count of items and the amount the API gives beside
// it.
func countAndAmount(n int32, m Money) templ.Component {
	return ds.Group(ds.M(i18n.CollectionItemCount, n), ds.Value(" "), money(m))
}

// dunningNoticesCard is a page of the run's notices, one per customer,
// with what each asks for and the debit memo its charges were posted
// with.
func dunningNoticesCard(rp DunningRunPage) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionNoticesTitle),
		Columns: columns([]i18n.Key{i18n.CollectionCustomer, i18n.CollectionLevel, i18n.CollectionItems, i18n.CollectionOverdue, i18n.CollectionCharges,
			i18n.CollectionInterest, i18n.CollectionTotal, i18n.CollectionChargeDocument},
			i18n.CollectionLevel, i18n.CollectionItems, i18n.CollectionOverdue, i18n.CollectionCharges, i18n.CollectionInterest, i18n.CollectionTotal),
		Empty:      ds.Empty{Icon: "mail", Title: ds.M(i18n.CollectionNoticesNone)},
		Pagination: ds.Pagination{Next: rp.More},
	}
	for _, n := range rp.Notices {
		memo := templ.Component(none)
		if n.Memo != nil {
			memo = ds.Group(ds.Link{Label: ds.Raw(n.Memo.Number), Href: n.Memo.Path, Code: true}, ds.Value(" "), labelTag(n.Memo.Status, ds.Neutral))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{named(n.Customer, n.CustomerName), number(n.Level), number(n.Items), money(n.Overdue),
			money(n.Charge), money(n.Interest), money(n.Total), memo}})
	}
	return ds.Card{Title: ds.M(i18n.CollectionNoticesTitle), Body: t}
}

// dunningItemsCard is the items of the page's notices, each with the
// level it reaches beside the one it was last dunned at; nothing when the
// page has no notice (ok false).
func dunningItemsCard(notices []DunningNoticeRow) (ds.Card, bool) {
	var rows []DunningItemRow
	for _, n := range notices {
		rows = append(rows, n.Lines...)
	}
	if len(rows) == 0 {
		return ds.Card{}, false
	}
	t := ds.Table{
		Caption: ds.M(i18n.CollectionItemsTitle),
		Columns: columns([]i18n.Key{i18n.CollectionCustomer, i18n.CollectionDocument, i18n.CollectionDueDate, i18n.CollectionDaysOverdue,
			i18n.CollectionAmount, i18n.CollectionLocalAmount, i18n.CollectionLevels, i18n.CollectionInterest},
			i18n.CollectionDaysOverdue, i18n.CollectionAmount, i18n.CollectionLocalAmount, i18n.CollectionInterest),
		Density: "compact",
	}
	for _, it := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(it.Customer), dunningDocument(it), ds.Date(it.Due), number(it.DaysOverdue),
			money(it.Amount), money(it.Local), ds.M(i18n.CollectionLevelFromTo, it.Previous, it.Level), optionalMoney(it.Interest)}})
	}
	return ds.Card{Title: ds.M(i18n.CollectionItemsTitle), Body: t}, true
}

// dunningDocument is an item's document number and the reference it was
// posted with, the reference as data.
func dunningDocument(it DunningItemRow) templ.Component {
	if it.Reference == "" {
		return code(it.Document)
	}
	return ds.Group(code(it.Document), ds.Value(" "), ds.Data(it.Reference))
}

// dunningDisputedCard is the items the run left out for their open
// dispute cases, each linked to its case.
func dunningDisputedCard(items []DunningItemRow) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.CollectionDisputedItems),
		Columns: columns([]i18n.Key{i18n.CollectionDocument, i18n.CollectionCustomer, i18n.CollectionDueDate, i18n.CollectionDaysOverdue,
			i18n.CollectionAmount, i18n.CollectionLocalAmount}, i18n.CollectionDaysOverdue, i18n.CollectionAmount, i18n.CollectionLocalAmount),
		Density: "compact",
	}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Href: it.Case, Cells: []templ.Component{dunningDocument(it), code(it.Customer), ds.Date(it.Due),
			number(it.DaysOverdue), money(it.Amount), money(it.Local)}})
	}
	return ds.Card{Title: ds.M(i18n.CollectionDisputedItems), Body: t}
}

// dunningActions are the person's decisions on the run in its status, or
// why there are none: confirming is the page's primary action; cancelling
// reverses the debit memos its confirmation posted and asks for a reason,
// confirmed in a dialog.
func dunningActions(rp DunningRunPage) ds.Card {
	var body []templ.Component
	if rp.Why != "" {
		body = append(body, ds.Note{Body: ds.M(rp.Why)})
	}
	for _, a := range rp.Actions {
		if a.Verb == DunningConfirm {
			body = append(body, ds.ActionForm{Action: a.Action, CSRF: a.CSRF, Help: ds.M(i18n.CollectionConfirmHint), Hidden: sentHidden(a.ETag, a.Key),
				Submit: ds.Button{Label: ds.M(i18n.CollectionConfirmButton), Kind: ds.Primary, Attrs: templ.Attributes{"id": "run-confirm-button"}}})
			continue
		}
		form := ds.ActionForm{Action: a.Action, CSRF: a.CSRF, Help: ds.M(i18n.CollectionCancelHint), Hidden: sentHidden(a.ETag, a.Key),
			Fields: []ds.Field{msgError(ds.Field{Kind: ds.TextAreaField, ID: "run-cancel-text", Name: FieldComment, Label: ds.M(i18n.CollectionReason),
				Help: ds.M(i18n.ActionReasonHint), Value: a.Text, Required: true}, a.TextError)},
			Submit: ds.Button{Label: ds.M(i18n.CollectionCancelButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "run-cancel-button"}}}
		body = append(body, confirmedAction("run-cancel", i18n.CollectionCancelButton, i18n.CollectionCancelTitle, form, a.Open))
	}
	return ds.Card{Title: ds.M(i18n.CollectionActionsTitle), Body: ds.Group(body...)}
}

// confirmedAction is a destructive action's form in a dialog its button
// opens, so it is confirmed before it is sent (README: destructive
// actions confirm in a ds.Dialog); open, it is the form itself in the
// page: it came back refused with what was typed.
func confirmedAction(id string, button, title i18n.Key, form ds.ActionForm, open bool) templ.Component {
	if open {
		form.Title = ds.M(title)
		return form
	}
	return ds.Group(ds.Button{Label: ds.M(button), Kind: ds.DangerKind, Attrs: merged(ds.Opens(id+"-dialog"), templ.Attributes{"id": id + "-open"})},
		ds.Dialog{ID: id + "-dialog", Title: ds.M(title), Body: form})
}

// merged is a's attributes with b's added.
func merged(a, b templ.Attributes) templ.Attributes {
	for k, v := range b {
		a[k] = v
	}
	return a
}
