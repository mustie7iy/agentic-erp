package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostCenterRequest is one of a cost center's forms (SAP KS02): its texts,
// which are changed at once; or a request that waits for a controller's
// approval (a center change): a new validity, its locks from a date (a
// person's decision alone, its button the dangerous kind), or another
// profit center or category from a date. Each sends the center's ETag as
// If-Match. A person who may not change cost centers gets the page saying
// so in place of the form.
func CostCenterRequest(s Shell, f CenterRequestForm) templ.Component {
	return Screen(s, centerRequestPage(f))
}

// centerVerb is what one form of a cost center says and asks: its title,
// its lead, its fields, its button and whether that is the dangerous
// kind.
type centerVerb struct {
	title, lead, submit i18n.Key
	danger              bool
	fields              func(CenterRequestForm) []ds.Field
}

// centerVerbs are the forms by verb.
var centerVerbs = map[string]centerVerb{
	CenterEdit:   {title: i18n.CenterEditTitle, lead: i18n.CenterEditLead, submit: i18n.CenterEditSubmit, fields: centerEditFields},
	CenterRedate: {title: i18n.CenterRedateTitle, lead: i18n.CenterRedateLead, submit: i18n.CenterRedateSubmit, fields: centerRedateFields},
	CenterLock:   {title: i18n.CenterLockTitle, lead: i18n.CenterLockLead, submit: i18n.CenterLockSubmit, danger: true, fields: centerLockFields},
	CenterMove:   {title: i18n.CenterMoveTitle, lead: i18n.CenterMoveLead, submit: i18n.CenterMoveSubmit, fields: centerMoveFields},
}

// centerRequestPage fills the page, under the cost center in the
// breadcrumb.
func centerRequestPage(f CenterRequestForm) templ.Component {
	v := centerVerbs[f.Verb]
	header := ds.PageHeader{Title: ds.M(v.title), Sub: ds.M(v.lead), Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CenterTitle), Href: CostCentersPath}}}
	if f.Barred {
		header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.M(v.title)})
		return barredPage(header, i18n.CenterChangeBarredTitle, i18n.CenterChangeBarred)
	}
	header.Breadcrumb = append(header.Breadcrumb, ds.Crumb{Label: ds.Raw(f.Code), Href: CostCenterPath(f.ID)}, ds.Crumb{Label: ds.M(v.title)})
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CenterOne), Value: code(f.Code)}, {Label: ds.M(i18n.CenterName), Value: ds.Data(f.Name)}}}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	fields := v.fields(f)
	for i := range fields {
		fields[i] = centerSaid(f.Values, f.Errors, fields[i])
	}
	sections := []ds.Section{{Fields: fields}}
	submit := ds.Button{Label: ds.M(v.submit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "center-request-save"}}
	if v.danger {
		submit.Kind = ds.DangerKind
	}
	form := ds.Form{ID: "center-request", Action: CostCenterRequestPath(f.ID, f.Verb), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: sections, Errors: centerErrors(sections, f.Errors),
		Actions: ds.Region{Row: true, Body: ds.Group(submit,
			ds.Button{Label: ds.M(i18n.CenterBack), Kind: ds.Subtle, Href: CostCenterPath(f.ID)})}}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// centerEditFields are the texts: the name, the person responsible and
// the description, which an empty field clears.
func centerEditFields(CenterRequestForm) []ds.Field {
	return []ds.Field{
		{ID: "center-name", Name: FieldCenterName, Label: ds.M(i18n.CenterName), Required: true},
		{ID: "center-responsible", Name: FieldCenterResponsible, Label: ds.M(i18n.CenterResponsible), Help: ds.M(i18n.CenterResponsibleHint), Required: true},
		{Kind: ds.TextAreaField, ID: "center-description", Name: FieldCenterDescription, Label: ds.M(i18n.CenterDescription),
			Help: ds.M(i18n.CenterDescriptionHint), Optional: true, Wide: true},
	}
}

// centerRedateFields are a new validity: a new start, a new end or none
// (open-ended), at least one, and why.
func centerRedateFields(CenterRequestForm) []ds.Field {
	return []ds.Field{
		{Kind: ds.DateField, ID: "center-from", Name: FieldCenterFrom, Label: ds.M(i18n.CenterNewFrom), Help: ds.M(i18n.CenterNewFromHint), Optional: true},
		{Kind: ds.DateField, ID: "center-to", Name: FieldCenterTo, Label: ds.M(i18n.CenterNewTo), Help: ds.M(i18n.CenterToHint), Optional: true},
		{Kind: ds.CheckboxField, ID: "center-open-end", Name: FieldCenterOpenEnd, Label: ds.M(i18n.CenterOpenEndLabel), Value: "true"},
		centerReasonField(),
	}
}

// centerLockFields are the locks from a date to another or the end of
// the validity: each set, cleared or left as it is, and why.
func centerLockFields(f CenterRequestForm) []ds.Field {
	lock := func(id, name string, label i18n.Key) ds.Field {
		chosen := f.Values[name]
		return ds.Field{Kind: ds.SelectField, ID: id, Name: name, Label: ds.M(label), Options: []ds.Option{
			{Value: CenterKeep, Label: ds.M(i18n.CenterKeep), Selected: chosen == CenterKeep},
			{Value: CenterSet, Label: ds.M(i18n.CenterSetLock), Selected: chosen == CenterSet},
			{Value: CenterClear, Label: ds.M(i18n.CenterClearLock), Selected: chosen == CenterClear}}}
	}
	return []ds.Field{
		{Kind: ds.DateField, ID: "center-from", Name: FieldCenterFrom, Label: ds.M(i18n.CenterLockFrom), Required: true},
		{Kind: ds.DateField, ID: "center-to", Name: FieldCenterTo, Label: ds.M(i18n.CenterLockTo), Help: ds.M(i18n.CenterLockToHint), Optional: true},
		lock("center-lock-cost", FieldCenterLockCost, i18n.CenterLockCost),
		lock("center-lock-revenue", FieldCenterLockRevenue, i18n.CenterLockRevenue),
		lock("center-lock-plan", FieldCenterLockPlan, i18n.CenterLockPlan),
		centerReasonField(),
	}
}

// centerMoveFields are another profit center (or none) and another
// category from a date, at least one, and why.
func centerMoveFields(f CenterRequestForm) []ds.Field {
	keep := []ds.Option{{Value: CenterKeep, Label: ds.M(i18n.CenterKeep)},
		{Value: CenterNoProfit, Label: ds.M(i18n.CenterProfitNone), Selected: f.Values[FieldProfitCenter] == CenterNoProfit}}
	return []ds.Field{
		{Kind: ds.DateField, ID: "center-from", Name: FieldCenterFrom, Label: ds.M(i18n.CenterMoveFrom), Required: true},
		centerProfitField(f.Profits, keep, i18n.CenterMoveProfitHint),
		// The hint says what an empty choice means, and stays.
		listedField(ds.Field{ID: "center-category", Name: FieldCenterCategory, Label: ds.M(i18n.CenterCategory), Help: ds.M(i18n.CenterMoveCategoryHint),
			Code: true, Optional: true, Attrs: templ.Attributes{"autocomplete": "off"}},
			f.Categories.Choose(f.Values[FieldCenterCategory], true, "")),
		centerReasonField(),
	}
}
