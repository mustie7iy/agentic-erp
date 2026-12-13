package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// revRecTones are the tones of the contracts' statuses the catalog names.
var revRecTones = map[string]string{"draft": ds.Neutral, "active": ds.Success}

// revRecStatus is a contract's status in its words, or Ended once its
// sales order is cancelled.
func revRecStatus(l Label, ended bool) ds.Tag {
	if ended {
		return ds.Tag{Label: ds.M(i18n.RevRecEnded), Tone: ds.Danger}
	}
	return labelTag(l, revRecTones[l.Raw])
}

// RevRecContracts is the revenue contracts' list on the list template: a
// company's or every one, by status (drafts first), each linked to its
// page. No new contract is made from the list: a confirmed order gets
// its own.
func RevRecContracts(s Shell, l RevRecContractList) templ.Component {
	return Screen(s, statusList{Title: i18n.RevRecNav, Lead: i18n.RevRecListLead, TabsLabel: i18n.RevRecTabs, RefusedTitle: i18n.RevRecListRefused,
		Path: RevenueContractsPath, FilterID: "revrec-company", Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return revRecContractsTable(l) }))
}

// revRecContractsTable is a page of contracts, amounts as the API wrote
// them.
func revRecContractsTable(l RevRecContractList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevRecNav),
		Columns: columns([]i18n.Key{i18n.RevRecOrderCol, i18n.RevRecCustomer, i18n.InvoiceCompany, i18n.RevRecStatusCol, i18n.RevRecObligationsCol,
			i18n.RevRecPrice}, i18n.RevRecObligationsCol, i18n.RevRecPrice),
		Empty:      ds.Empty{Icon: "document-checkmark", Title: ds.M(i18n.RevRecEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Order), partyCell(r.Customer), ds.Code(r.Company),
			revRecStatus(r.Status, r.Ended), ds.Count(r.Obligations), money(r.Price)}})
	}
	return t
}

// RevRecContract is a revenue contract on the document template: its
// obligations, or an active contract's recognition schedule, with the
// ways to change and to activate a draft.
func RevRecContract(s Shell, d RevRecContractDoc) templ.Component {
	return Screen(s, revRecContractDocument(d))
}

// revRecContractDocument fills the document. Changing the obligations is
// the page's primary action; activating is a danger of its own.
func revRecContractDocument(d RevRecContractDoc) ds.DocumentPage {
	title := ds.M(i18n.RevRecContractTitle)
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RevRecNav), Href: RevenueContractsPath}, {Label: ds.Raw(d.Order)}},
		Title:      title, Code: d.Order, Sub: ds.Raw(d.Customer.Name), Status: revRecStatus(d.Status, d.Ended != nil),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RevRecOrderCol), Value: codeLink(d.Order, d.OrderPath)},
			{Label: ds.M(i18n.RevRecCustomer), Value: partyCell(d.Customer)}, {Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(d.Company)},
			{Label: ds.M(i18n.RevRecPrice), Value: money(d.Price)}, {Label: ds.M(i18n.RevRecChanges), Value: ds.Count(d.Changes)},
			{Label: ds.M(i18n.RevRecCreated), Value: ds.DateTime(d.Created)}, {Label: ds.M(i18n.RevRecCreatedBy), Value: principal(d.By)},
			{Label: ds.M(i18n.RevRecEndedOn), Value: optionalDate(d.Ended)}}},
	}
	if d.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.RevRecEditButton), Kind: ds.Primary, Icon: "edit", Href: d.Edit, Attrs: templ.Attributes{"id": "revrec-edit"}}
	}
	if d.Active {
		header.Tabs = ds.Tabs{Label: ds.M(i18n.RevRecTabsLabel), Items: []ds.Tab{
			{Label: ds.M(i18n.RevRecTabObligations), Href: RevenueContractPath(d.ID), Current: !d.ScheduleShown},
			{Label: ds.M(i18n.RevRecTabSchedule), Href: RevenueContractSchedulePath(d.ID), Current: d.ScheduleShown}}}
	}
	return ds.DocumentPage{Header: header, Notice: revRecNotices(d), Body: ds.Group(revRecContractBody(d)...)}
}

// revRecNotices are what was just done and the API's refusal.
func revRecNotices(d RevRecContractDoc) templ.Component {
	var notices []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "revrec-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Refusal != nil {
		notices = append(notices, RefusalMessage(*d.Refusal))
	}
	return ds.Group(notices...)
}

// revRecContractBody is the activation of a draft, then the obligations
// or the schedule.
func revRecContractBody(d RevRecContractDoc) []templ.Component {
	var body []templ.Component
	if d.Activate != nil {
		a := d.Activate
		body = append(body, ds.Decisions{Label: ds.M(i18n.RevRecActionsTitle), Forms: []ds.ActionForm{{ID: "revrec-activate", Action: a.Action, CSRF: a.CSRF,
			Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.RevRecActivateHint),
			Submit: ds.Button{Label: ds.M(i18n.RevRecActivateButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "revrec-activate-button"}}}}})
	}
	if d.ScheduleShown {
		return append(body, revRecScheduleCards(d)...)
	}
	if !d.Active && d.Ended == nil {
		body = append(body, ds.Message{ID: "revrec-draft", Body: ds.M(i18n.RevRecDraftNote)})
	}
	return append(body, ds.Card{Title: ds.M(i18n.RevRecTabObligations), Body: revRecObligationsTable(d.Obligations)})
}

// revRecTiming is an obligation's timing and, over time, its service
// period, or the day it is satisfied when one is named.
func revRecTiming(o RevRecObligation) templ.Component {
	parts := []templ.Component{labelTag(o.Timing, ds.Neutral)}
	switch {
	case o.From != nil && o.To != nil:
		parts = append(parts, ds.M(i18n.RevRecServicePeriod, o.From.Format("2006-01-02"), o.To.Format("2006-01-02")))
	case o.On != nil:
		parts = append(parts, ds.M(i18n.RevRecSatisfiedOnDay, o.On.Format("2006-01-02")))
	}
	return ds.Group(parts...)
}

// revRecObligationsTable is the contract's obligations, by number.
func revRecObligationsTable(obligations []RevRecObligation) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.RevRecTabObligations), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RevRecObligationNo, i18n.RevRecItem, i18n.RevRecDescription, i18n.RevRecTiming, i18n.RevRecNet, i18n.RevRecSSP,
			i18n.RevRecAllocated}, i18n.RevRecObligationNo, i18n.RevRecItem, i18n.RevRecNet, i18n.RevRecSSP, i18n.RevRecAllocated),
		Empty: ds.Empty{Icon: "document-checkmark", Title: ds.M(i18n.RevRecObligationsEmpty)},
	}
	for _, o := range obligations {
		desc := []templ.Component{ds.Data(o.Description)}
		if o.Key != "" {
			desc = append(desc, ds.Code(o.Key))
		}
		if o.Ended != nil {
			desc = append(desc, ds.Tag{Label: ds.M(i18n.RevRecEnded), Tone: ds.Danger})
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(o.No), number(o.Item), ds.Group(desc...), revRecTiming(o),
			money(o.Net), money(o.Price), optionalMoney(o.Allocated)}})
	}
	return t
}

// revRecScheduleCards are an active contract's schedule: its totals as of
// the company's day, by obligation and by fiscal period; or the API's
// refusal in their place.
func revRecScheduleCards(d RevRecContractDoc) []templ.Component {
	if d.ScheduleRefusal != nil {
		return []templ.Component{RefusalMessage(*d.ScheduleRefusal)}
	}
	v := d.Schedule
	totals := ds.Card{Title: ds.M(i18n.RevRecTabSchedule), Body: ds.Group(ds.Message{ID: "revrec-schedule-lead", Body: ds.M(i18n.RevRecScheduleLead)},
		ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.RevRecAsOf), Value: ds.Date(v.AsOf)}, {Label: ds.M(i18n.RevRecPrice), Value: money(v.Price)},
			{Label: ds.M(i18n.RevRecRecognized), Value: money(v.Recognized)}, {Label: ds.M(i18n.RevRecPlanned), Value: money(v.Planned)},
			{Label: ds.M(i18n.RevRecUnscheduled), Value: money(v.Unscheduled)}}})}
	byObligation := ds.Table{
		Caption: ds.M(i18n.RevRecScheduleObligations), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RevRecObligationNo, i18n.RevRecDescription, i18n.RevRecTiming, i18n.RevRecAllocated, i18n.RevRecRecognized,
			i18n.RevRecPlanned, i18n.RevRecUnscheduled}, i18n.RevRecObligationNo, i18n.RevRecAllocated, i18n.RevRecRecognized, i18n.RevRecPlanned,
			i18n.RevRecUnscheduled),
		Empty: ds.Empty{Icon: "document-checkmark", Title: ds.M(i18n.RevRecObligationsEmpty)},
	}
	for _, o := range v.Obligations {
		byObligation.Rows = append(byObligation.Rows, ds.Row{Cells: []templ.Component{number(o.No), ds.Data(o.Description), labelTag(o.Timing, ds.Neutral),
			money(o.Allocated), money(o.Recognized), money(o.Planned), money(o.Unscheduled)}})
	}
	byPeriod := ds.Table{
		Caption: ds.M(i18n.RevRecPeriodsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.RevRecPeriodCol, i18n.RevRecAmount, i18n.RevRecRecognized, i18n.RevRecPlanned}, i18n.RevRecAmount,
			i18n.RevRecRecognized, i18n.RevRecPlanned),
		Empty: ds.Empty{Icon: "calendar", Title: ds.M(i18n.RevRecScheduleEmpty)},
	}
	for _, p := range v.Periods {
		byPeriod.Rows = append(byPeriod.Rows, ds.Row{Cells: []templ.Component{settlePeriod(p.Year, p.Period), money(p.Amount), money(p.Recognized),
			money(p.Planned)}})
	}
	return []templ.Component{totals, ds.Card{Title: ds.M(i18n.RevRecScheduleObligations), Body: byObligation},
		ds.Card{Title: ds.M(i18n.RevRecPeriodsTitle), Body: byPeriod}}
}

// RevRecNewPage is the page that creates a confirmed sales order's
// revenue contract on the form template; for a person who may not create
// contracts, or an address that names no order, a notice alone.
func RevRecNewPage(s Shell, f RevRecNewForm) templ.Component {
	return Screen(s, revRecNewPage(f))
}

// revRecNewPage fills the page: the order as read and the one danger
// button that creates its contract.
func revRecNewPage(f RevRecNewForm) templ.Component {
	title := ds.M(i18n.RevRecNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RevRecNav), Href: RevenueContractsPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.RevRecNewLead)}
	switch {
	case f.Barred:
		return barredPage(header, i18n.RevRecBarredTitle, i18n.RevRecBarred)
	case f.Missing:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "revrec-missing", Title: ds.M(i18n.RevRecMissingTitle),
			Body: ds.M(i18n.RevRecMissing)}}
	}
	if f.Number != "" {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RevRecOrderCol), Value: codeLink(f.Number, f.OrderPath)},
			{Label: ds.M(i18n.RevRecCustomer), Value: partyCell(f.Customer)}, {Label: ds.M(i18n.RevRecOrderStatus), Value: labelTag(f.Status, ds.Neutral)},
			{Label: ds.M(i18n.RevRecNetValue), Value: optionalMoney(f.Net)}}}
	}
	var notices []templ.Component
	for _, r := range []*Refusal{f.Refusal, f.OrderRefusal} {
		if r != nil {
			notices = append(notices, RefusalMessage(*r))
		}
	}
	form := ds.Form{ID: "revrec-new", Action: NewRevenueContractPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: RevRecOrder, Value: f.Order}},
		Sections: []ds.Section{{Help: ds.M(i18n.RevRecNewHelp)}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.RevRecNewCreate), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "revrec-create"}},
			ds.Button{Label: ds.M(i18n.RevRecBackOrder), Href: f.OrderPath})}
	return ds.FormPage{Header: header, Notice: ds.Group(notices...), Form: form}
}

// revRecNo is an obligation's number as text.
func revRecNo(no int32) string { return strconv.FormatInt(int64(no), 10) }
