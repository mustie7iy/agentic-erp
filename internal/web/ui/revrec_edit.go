package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// RevRecEditPage is the form that sets a draft contract's obligations on
// the form template (ADR-0068 §2, §7): per obligation its timing, an
// over-time obligation's service period, the day a point-in-time one is
// satisfied when that is not its deliveries, and its stand-alone selling
// price. These are the person's judgement; the system checks only their
// form. A contract that is no draft, or a person who may not change
// contracts, is told so with no form.
func RevRecEditPage(s Shell, f RevRecEditForm) templ.Component {
	return Screen(s, revRecEditPage(f))
}

// revRecEditPage fills the page.
func revRecEditPage(f RevRecEditForm) templ.Component {
	title := ds.M(i18n.RevRecEditTitle)
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.RevRecNav), Href: RevenueContractsPath}}
	if f.Order != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Order), Href: RevenueContractPath(f.ID)})
	}
	header := ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: title}), Title: title, Code: f.Order, Sub: ds.M(i18n.RevRecEditLead)}
	switch {
	case f.Barred:
		return barredPage(header, i18n.RevRecBarredTitle, i18n.RevRecBarred)
	case f.Fixed:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "revrec-fixed", Title: ds.M(i18n.RevRecFixedTitle),
			Body: ds.M(i18n.RevRecFixed)}}
	}
	groups := make([]templ.Component, 0, len(f.Lines))
	var wrong []ds.Link
	for _, l := range f.Lines {
		set, bad := revRecLineFields(f, l)
		groups = append(groups, set)
		wrong = append(wrong, bad...)
	}
	form := ds.Form{ID: "revrec-edit-form", Action: RevenueContractEditPath(f.ID), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Body:    ds.Card{Title: ds.M(i18n.RevRecTabObligations), Body: ds.Group(groups...)},
		Actions: formActions(i18n.RevRecSave, "revrec-save", i18n.RevRecBackContract, RevenueContractPath(f.ID))}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "revrec-errors", Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// revRecLineFields are an obligation's fields holding what was typed,
// each with what is wrong with it, and the way to each wrong one.
func revRecLineFields(f RevRecEditForm, l RevRecEditLine) (ds.Fieldset, []ds.Link) {
	no := revRecNo(l.No)
	name := func(field string) string { return RevRecField(field, l.No) }
	timing := f.Values[name(FieldRevRecTiming)]
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "revrec-timing-" + no, Name: name(FieldRevRecTiming), Label: ds.M(i18n.RevRecTiming), Help: ds.M(i18n.RevRecTimingHint),
			Required: true, Options: []ds.Option{
				{Value: RevRecPointInTime, Label: ds.M(i18n.RevRecTimingPoint), Selected: timing == RevRecPointInTime},
				{Value: RevRecOverTime, Label: ds.M(i18n.RevRecTimingOver), Selected: timing == RevRecOverTime}}},
		{Kind: ds.DateField, ID: "revrec-from-" + no, Name: name(FieldRevRecService), Label: ds.M(i18n.RevRecServiceFrom), Help: ds.M(i18n.RevRecOverHint),
			Optional: true},
		{Kind: ds.DateField, ID: "revrec-to-" + no, Name: name(FieldRevRecServiceTo), Label: ds.M(i18n.RevRecServiceTo), Help: ds.M(i18n.RevRecOverHint),
			Optional: true},
		{Kind: ds.DateField, ID: "revrec-on-" + no, Name: name(FieldRevRecSatisfied), Label: ds.M(i18n.RevRecSatisfiedOn), Help: ds.M(i18n.RevRecOnHint),
			Optional: true},
		{Kind: ds.AmountField, ID: "revrec-price-" + no, Name: name(FieldRevRecPrice), Label: ds.M(i18n.RevRecSSP), Help: ds.M(i18n.RevRecPriceHint),
			Unit: f.Currency, Required: true, Attrs: templ.Attributes{"inputmode": "decimal"}},
	}
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	return ds.Fieldset{Legend: ds.M(i18n.RevRecObligationLegend, no, l.Description), Fields: fields,
		Below: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.RevRecNet), Value: money(l.Net)}}}}, wrong
}
