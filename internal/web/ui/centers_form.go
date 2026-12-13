package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewCostCenter is the form that requests a new cost center
// (createCostCenter, SAP KS01): the company first, so that its profit
// centers and its date are offered; then the center's code and texts, its
// first period's category, profit center and validity, where it goes in
// the standard hierarchy, and why. The center is created pending and
// becomes active when a controller approves its change. A person who may
// not request cost centers gets the page saying so in place of the form.
func NewCostCenter(s Shell, f CenterForm) templ.Component { return Screen(s, centerFormPage(f)) }

// centerFormPage fills the page, under the cost centers in the
// breadcrumb.
func centerFormPage(f CenterForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CenterNewTitle), Sub: ds.M(i18n.CenterNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CenterTitle), Href: CostCentersPath}, {Label: ds.M(i18n.CenterNewTitle)}}}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.CenterBarredTitle, i18n.CenterBarred)
	case f.NoCompany:
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.CenterNoCompany),
			Body: ds.M(i18n.CenterNoCompanyHint)}}
	case f.Company == "":
		return ds.FormPage{Header: header, Notice: notice, Form: centerCompanyChoice(f)}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CenterCompany), Value: party(f.CompanyName)}}}
	return ds.FormPage{Header: header, Notice: notice, Form: centerForm(f)}
}

// centerCompanyChoice asks for the company first: a plain GET form, so
// the chosen company is an address.
func centerCompanyChoice(f CenterForm) ds.Form {
	return ds.Form{ID: "center-company", Action: NewCostCenterPath, Get: true,
		Sections: []ds.Section{{Help: ds.M(i18n.CenterChooseHelp), Fields: []ds.Field{{Kind: ds.SelectField, ID: "center-company-choice",
			Name: FieldCompany, Label: ds.M(i18n.CenterCompany), Required: true, Options: options(f.Companies)}}}},
		Actions: ds.Button{Label: ds.M(i18n.CenterChooseSubmit), Kind: ds.Primary, Submit: true}}
}

// centerForm is the form itself: a real form posting the CSRF token,
// its own idempotency key and the company, a summary of what is wrong
// first, and its one primary button.
func centerForm(f CenterForm) ds.Form {
	said := func(fd ds.Field) ds.Field { return centerSaid(f.Values, f.Errors, fd) }
	sections := []ds.Section{
		{Title: ds.M(i18n.CenterMasterSection), Fields: []ds.Field{
			said(ds.Field{ID: "center-code", Name: FieldCenterCode, Label: ds.M(i18n.CenterCode), Help: ds.M(i18n.CenterCodeHint), Code: true, Required: true,
				Attrs: templ.Attributes{"autocomplete": "off"}}),
			said(ds.Field{ID: "center-name", Name: FieldCenterName, Label: ds.M(i18n.CenterName), Required: true}),
			said(ds.Field{ID: "center-responsible", Name: FieldCenterResponsible, Label: ds.M(i18n.CenterResponsible), Help: ds.M(i18n.CenterResponsibleHint),
				Required: true}),
			said(ds.Field{Kind: ds.TextAreaField, ID: "center-description", Name: FieldCenterDescription, Label: ds.M(i18n.CenterDescription), Optional: true,
				Wide: true}),
		}},
		{Title: ds.M(i18n.CenterPeriodSection), Help: ds.M(i18n.CenterPeriodHelp), Fields: []ds.Field{
			said(ds.Field{ID: "center-category", Name: FieldCenterCategory, Label: ds.M(i18n.CenterCategory), Help: ds.M(i18n.CenterCategoryHint), Code: true,
				Required: true, Attrs: templ.Attributes{"autocomplete": "off"}}),
			said(centerProfitField(f.Profits, []ds.Option{{Label: ds.M(i18n.CenterProfitNone)}}, i18n.CenterProfitHint)),
			said(ds.Field{Kind: ds.DateField, ID: "center-from", Name: FieldCenterFrom, Label: ds.M(i18n.CenterFrom), Required: true}),
			said(ds.Field{Kind: ds.DateField, ID: "center-to", Name: FieldCenterTo, Label: ds.M(i18n.CenterTo), Help: ds.M(i18n.CenterToHint), Optional: true}),
		}},
		{Title: ds.M(i18n.CenterNodeSection), Fields: []ds.Field{said(ds.Field{Kind: ds.SelectField, ID: "center-node", Name: FieldCenterNode,
			Label: ds.M(i18n.CenterNode), Help: ds.M(i18n.CenterNodeHint),
			Options: append([]ds.Option{{Label: ds.M(i18n.CenterNodeNone)}}, options(f.Nodes)...)})}},
		{Title: ds.M(i18n.CenterReasonSection), Fields: []ds.Field{said(centerReasonField())}},
	}
	form := ds.Form{ID: "center-form", Action: NewCostCenterPath, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}}, Sections: sections,
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.CenterNewSubmit), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "center-save"}},
			ds.Button{Label: ds.M(i18n.CenterOtherCompany), Kind: ds.Subtle, Href: NewCostCenterPath})}}
	form.Errors = centerErrors(sections, f.Errors)
	return form
}

// centerProfitField is the choice of a profit center: first the choices
// besides the company's own (none, or as it is), then theirs; without
// them (nil: they could not be listed) only the first.
func centerProfitField(profits []Option, first []ds.Option, help i18n.Key) ds.Field {
	return ds.Field{Kind: ds.SelectField, ID: "center-profit", Name: FieldProfitCenter, Label: ds.M(i18n.CenterProfit), Help: ds.M(help),
		Options: append(first, options(profits)...)}
}

// centerReasonField is why the change is asked for, which the approver
// reads.
func centerReasonField() ds.Field {
	return ds.Field{Kind: ds.TextAreaField, ID: "center-reason", Name: FieldCenterReason, Label: ds.M(i18n.CenterReason), Help: ds.M(i18n.CenterReasonHint),
		Required: true, Wide: true}
}

// centerSaid is a form's field with its value and what is wrong with it,
// by its name; a select keeps its options as the handler chose them, a
// checkbox is ticked by its value.
func centerSaid(values map[string]string, errs map[string]i18n.Key, f ds.Field) ds.Field {
	switch f.Kind {
	case ds.SelectField:
	case ds.CheckboxField:
		f.Checked = values[f.Name] != ""
	default:
		f.Value = values[f.Name]
	}
	if f.Attrs == nil {
		f.Attrs = templ.Attributes{}
	}
	f.Attrs["translate"] = "no"
	return msgError(f, errs[f.Name])
}

// centerErrors is the summary of what is wrong, each field linked; nil
// when nothing is.
func centerErrors(sections []ds.Section, errs map[string]i18n.Key) *ds.Message {
	var wrong []ds.Link
	for _, s := range sections {
		for _, f := range s.Fields {
			if _, bad := errs[f.Name]; bad {
				wrong = append(wrong, ds.Link{Label: f.Label, Href: "#" + f.ID})
			}
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "center-errors", Title: ds.M(i18n.CenterFormErrors), Items: wrong}
}
