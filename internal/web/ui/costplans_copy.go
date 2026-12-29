package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostPlanCopyPage is the form that copies a plan version's plan of a
// company and year into another version as a new batch, scaled by a
// percentage (copyPlanCategory, SAP KP97): the version copied is not
// changed. A target that already has a plan of the company and year is
// refused until the person asks, on a dangerous button, to replace it
// all. A person who may not copy plans gets the page saying so in place
// of the form.
func CostPlanCopyPage(s Shell, f CostPlanCopyForm) templ.Component {
	return Screen(s, costPlanCopyPage(f))
}

// costPlanCopyPage fills the page, under the version in the breadcrumb.
func costPlanCopyPage(f CostPlanCopyForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CostPlanCopyTitle), Sub: ds.M(i18n.CostPlanCopyLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CostPlanTitle), Href: PlanCategoriesPath}, {Label: ds.M(i18n.CostPlanOne), Href: PlanCategoryPath(f.ID)},
			{Label: ds.M(i18n.CostPlanCopyTitle)}}}
	if f.Code != "" {
		header.Breadcrumb[1].Label = ds.Raw(f.Code)
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.CostPlanCopyBarredTitle, i18n.CostPlanCopyBarred)
	case f.NoTarget:
		return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Body: ds.Empty{Icon: "stack",
			Title: ds.M(i18n.CostPlanNoTarget), Body: ds.M(i18n.CostPlanNoTargetHint)}}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CostPlanCopyFrom), Value: ds.Group(code(f.Code), ds.Value(" "), ds.Data(f.Name))}}}
	if f.Replace {
		return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Body: costPlanReplace(f)}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: costPlanCopyForm(f)}
}

// costPlanCopyFields are the copy's fields: the target version, the
// company and year whose plan is copied, and the percentage.
func costPlanCopyFields(f CostPlanCopyForm) []ds.Field {
	return saidFields(f.Values, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "costplan-copy-target", Name: FieldCostPlanTarget, Label: ds.M(i18n.CostPlanTarget), Help: ds.M(i18n.CostPlanTargetHint),
			Required: true, Options: options(f.Targets)},
		{Kind: ds.SelectField, ID: "costplan-copy-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true, Options: options(f.Companies)},
		picked(ds.Field{ID: "costplan-copy-year", Name: FieldYear, Label: ds.M(i18n.CostPlanYear), Required: true, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}, f.Years.Choose(f.Values[FieldYear], false, "#costplan-copy-company")),
		{ID: "costplan-copy-percentage", Name: FieldCostPlanPercentage, Label: ds.M(i18n.CostPlanPercentage), Help: ds.M(i18n.CostPlanPercentageHint),
			Required: true, Unit: "%", Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}},
	})
}

// costPlanCopyForm is the form itself: a real form posting the CSRF
// token, the version's ETag as If-Match and its own idempotency key.
func costPlanCopyForm(f CostPlanCopyForm) ds.Form {
	fields := costPlanCopyFields(f)
	form := ds.Form{ID: "costplan-copy-form", Action: CostPlanCopyPath(f.ID), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Help: ds.M(i18n.CostPlanCopyHelp), Fields: fields}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.CostPlanCopyButton), Kind: ds.Primary, Submit: true, Icon: "copy",
			Attrs: templ.Attributes{"id": "costplan-copy-save"}}, ds.Button{Label: ds.M(i18n.CostPlanBackOne), Kind: ds.Subtle, Href: PlanCategoryPath(f.ID)})}
	form.Errors = costPlanErrors("costplan-copy-errors", fields, f.Errors)
	return form
}

// costPlanReplace asks to replace the target's plan of the company and
// year, which the API refused to copy over: the copy as it was typed,
// sent again with replace, on the dangerous button; or back to the form.
func costPlanReplace(f CostPlanCopyForm) templ.Component {
	hidden := sentHidden(f.ETag, f.Key)
	for _, name := range []string{FieldCostPlanTarget, FieldCompany, FieldYear, FieldCostPlanPercentage} {
		hidden = append(hidden, ds.Hidden{Name: name, Value: f.Values[name]})
	}
	hidden = append(hidden, ds.Hidden{Name: FieldCostPlanReplace, Value: "true"})
	facts := ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.CostPlanTarget), Value: ds.Data(optionText(f.Targets, f.Values[FieldCostPlanTarget]))},
		{Label: ds.M(i18n.FilterCompany), Value: ds.Data(optionText(f.Companies, f.Values[FieldCompany]))},
		{Label: ds.M(i18n.CostPlanYear), Value: code(f.Values[FieldYear])},
		{Label: ds.M(i18n.CostPlanPercentage), Value: ds.Group(code(f.Values[FieldCostPlanPercentage]), ds.Value(" %"))},
	}}
	return ds.Group(ds.Card{Title: ds.M(i18n.CostPlanReplaceTitle), Body: facts},
		ds.Decisions{Label: ds.M(i18n.CostPlanReplaceTitle), Forms: []ds.ActionForm{{ID: "costplan-replace", Action: CostPlanCopyPath(f.ID), CSRF: f.CSRF,
			Hidden: hidden, Help: ds.M(i18n.CostPlanReplaceHint), Submit: ds.Button{Label: ds.M(i18n.CostPlanReplaceButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "costplan-replace-button"}}}}},
		ds.Button{Label: ds.M(i18n.CostPlanCopyAgain), Kind: ds.Subtle, Href: CostPlanCopyPath(f.ID)})
}

// optionText is the text of the option of the value, the value itself
// when none is.
func optionText(opts []Option, value string) string {
	for _, o := range opts {
		if o.Value == value {
			return o.Text
		}
	}
	return value
}
