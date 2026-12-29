package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// settleOrderTones are the tones of the orders' statuses the catalog
// names.
var settleOrderTones = map[string]string{"created": ds.Neutral, "released": ds.Success, "closed": ds.Info}

// settleOrderHeader is the header of a page about the order: the way
// back to the orders and to the order, its code, name, status and
// responsible cost center.
func settleOrderHeader(o SettleOrder, title i18n.Key) ds.PageHeader {
	return ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.IntOrderNav), Href: InternalOrdersPath}, {Label: ds.Raw(o.Code), Href: o.Path}, {Label: ds.M(title)}},
		Title:      ds.M(title), Code: o.Code, Sub: ds.Raw(o.Name), Status: labelTag(o.Status, settleOrderTones[o.Status.Raw]),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.SettleCenter), Value: code(o.Center)}}},
	}
}

// SettleOrderSettlements is an internal order's settlements on the
// document template: what was just done or refused, the reversal of its
// latest settlement in force, and its settlements, the latest first.
func SettleOrderSettlements(s Shell, p SettleOrderPage) templ.Component {
	return Screen(s, settleOrderDocument(p))
}

// settleOrderDocument fills the document. Settling the order is the
// page's one primary action.
func settleOrderDocument(p SettleOrderPage) ds.DocumentPage {
	header := settleOrderHeader(p.Order, i18n.SettleOrderTitle)
	if p.Settle != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.SettleButton), Kind: ds.Primary, Icon: "arrow-circle-right", Href: p.Settle,
			Attrs: templ.Attributes{"id": "settle-order"}}
	}
	var notices []templ.Component
	if p.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "settle-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(p.Done)})
	}
	if p.Refusal != nil {
		notices = append(notices, RefusalMessage(*p.Refusal))
	}
	body := []templ.Component{}
	if p.Reverse != nil {
		body = append(body, ds.Decisions{Label: ds.M(i18n.SettleActionsTitle), Forms: []ds.ActionForm{settleReverseForm(*p.Reverse)}})
	}
	if p.ListRefusal != nil {
		body = append(body, RefusalMessage(*p.ListRefusal))
	} else {
		body = append(body, ds.Card{Title: ds.M(i18n.SettleOrderTitle), Body: settleRowsTable(p.Rows, p.More)})
	}
	return ds.DocumentPage{Header: header, Notice: ds.Group(notices...), Body: ds.Group(body...)}
}

// settleReverseForm reverses the order's latest settlement in force: a
// danger, its help saying which entry it reverses and what follows.
func settleReverseForm(a SettleAction) ds.ActionForm {
	return ds.ActionForm{ID: "settle-reverse", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
		Help:   ds.M(i18n.SettleReverseHint, a.Entry),
		Submit: ds.Button{Label: ds.M(i18n.SettleReverseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "settle-reverse-button"}}}
}

// settlePeriod is a period of a fiscal year in words.
func settlePeriod(year, period int32) ds.Msg { return ds.M(i18n.PeriodHeading, period, yearText(year)) }

// settleEntry is a journal entry's number, linked where the person may
// open it, or the dash.
func settleEntry(e *SettleEntry) templ.Component {
	if e == nil {
		return none
	}
	return codeLink(e.Number, e.Path)
}

// settleRowsTable is a page of the order's settlements: amounts as the
// API wrote them, in the company's currency.
func settleRowsTable(rows []SettleRow, more string) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SettleOrderTitle),
		Columns: columns([]i18n.Key{i18n.SettlePeriodCol, i18n.SettlePosted, i18n.SettleReceiver, i18n.SettleAmount, i18n.SettleAccounts,
			i18n.SettleEntryCol, i18n.SettleBy, i18n.SettleReversalEntry, i18n.SettleReversedOn}, i18n.SettleAmount, i18n.SettleAccounts),
		Empty:      ds.Empty{Icon: "arrow-circle-right", Title: ds.M(i18n.SettleOrderEmpty)},
		Pagination: ds.Pagination{Next: more},
	}
	for _, r := range rows {
		entry := r.Entry
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{settlePeriod(r.Year, r.Period), ds.Date(r.Posted), ds.Code(r.Receiver), money(r.Amount),
			ds.Count(r.Accounts), settleEntry(&entry), principal(r.By), settleEntry(r.Reversal), optionalDate(r.ReversedAt)}})
	}
	return t
}

// SettleFormPage is the form that settles an order up to a period on the
// form template; for a person who may not settle, a notice alone.
func SettleFormPage(s Shell, f SettleForm) templ.Component {
	return Screen(s, settleFormPage(f))
}

// settleFormPage fills the form template: the fiscal year and period,
// what the settlement posts, and its one danger button.
func settleFormPage(f SettleForm) templ.Component {
	if f.Barred {
		title := ds.M(i18n.SettleFormTitle)
		return barredPage(ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.IntOrderNav), Href: InternalOrdersPath}, {Label: title}}, Title: title},
			i18n.MrpBarredTitle, i18n.SettleBarred)
	}
	header := settleOrderHeader(f.Order, i18n.SettleFormTitle)
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	year := msgError(settleYearField("settle-year", f.Year, f.Picks, ""), f.YearError)
	period := msgError(settlePeriodField("settle-period", f.Period, f.Picks), f.PeriodError)
	form := ds.Form{ID: "settle-form", Action: IntOrderSettlePath(f.Order.ID), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Help: ds.M(i18n.SettleFormHelp), Fields: []ds.Field{year, period}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.SettleSubmit), Kind: ds.DangerKind, Submit: true, Attrs: templ.Attributes{"id": "settle-submit"}},
			ds.Button{Label: ds.M(i18n.SettleBack), Href: IntOrderSettlementsPath(f.Order.ID)})}
	form.Errors = settleErrors("settle-errors", []ds.Field{year, period})
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// settleYearField and settlePeriodField are the fiscal year and the
// period a settlement or a run settles up to, chosen from the company's
// (the year's list asked for again when the company's field, a selector,
// changes; "" on a form of one order). The period's hint says what the
// period means, and stays.
func settleYearField(id, value string, picks PeriodPicks, company string) ds.Field {
	return picks.year(ds.Field{ID: id, Name: FieldYear, Label: ds.M(i18n.SettleYear), Help: ds.M(i18n.SettleYearHint), Value: value, Required: true,
		Attrs: templ.Attributes{"inputmode": "numeric"}}, value, company)
}

func settlePeriodField(id, value string, picks PeriodPicks) ds.Field {
	return listedField(ds.Field{ID: id, Name: FieldPeriod, Label: ds.M(i18n.SettlePeriod), Help: ds.M(i18n.SettlePeriodHint), Value: value,
		Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, picks.Periods.Choose(value, false, ""))
}

// settleErrors is a form's summary of the fields in error, each linked;
// nil when none is.
func settleErrors(id string, fields []ds.Field) *ds.Message {
	var items []ds.Link
	for _, f := range fields {
		if !f.Error.Empty() {
			items = append(items, ds.Link{Label: f.Label, Href: "#" + f.ID})
		}
	}
	if items == nil {
		return nil
	}
	return &ds.Message{ID: id, Title: ds.M(i18n.SupplierFormErrors), Items: items}
}
