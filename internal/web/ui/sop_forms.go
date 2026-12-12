package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewSopPlan is the form of a new S&OP review (createSopPlan) on the form
// template (ADR-0085): the company and the months of its horizon. A
// person who may not start a review gets the notice and no form.
func NewSopPlan(s Shell, f SopForm) templ.Component {
	return Screen(s, sopFormPage(f))
}

// sopFormPage fills the page for the state the form is in.
func sopFormPage(f SopForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SopTitle), Href: SopPlansPath}, {Label: ds.M(i18n.SopNewTitle)}},
		Title:      ds.M(i18n.SopNewTitle), Sub: ds.M(i18n.SopNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.SopBarredTitle, i18n.SopBarred)
	}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "sop-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Options: options(f.Companies)},
			f.Errors[FieldCompany]),
		msgError(ds.Field{ID: "sop-months", Name: FieldSopMonths, Label: ds.M(i18n.SopMonths), Help: ds.M(i18n.SopMonthsHint), Value: f.Months,
			Required: true, Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}, f.Errors[FieldSopMonths]),
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: ds.Form{
		ID: "sop-form", Action: NewSopPlanPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.SopNewSection), Help: ds.M(i18n.SopNewHelp), Fields: fields}},
		Actions:  ds.Button{Label: ds.M(i18n.SopCreateButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "sop-create-button"}},
	}}
}

// EditSopPlan is the form that changes a draft version's consensus
// (updateSopPlan) on the form template: a line a row, its consensus
// typed in the line's unit. A person who may not change plans, or a
// version that is no draft, gets the notice and no form.
func EditSopPlan(s Shell, f SopEditForm) templ.Component {
	return Screen(s, sopEditPage(f))
}

// sopEditPage fills the page for the state the form is in.
func sopEditPage(f SopEditForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SopTitle), Href: SopPlansPath}, {Label: ds.M(i18n.SopDocTitle), Href: f.Back},
			{Label: ds.M(i18n.SopEditTitle)}},
		Title: ds.M(i18n.SopEditTitle), Sub: ds.M(i18n.SopEditLead, f.Number, f.Company),
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.SopEditBarredTitle, i18n.SopEditBarred)
	case f.Closed:
		header.Status = sopStatus(f.Status)
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "sop-closed", Title: ds.M(i18n.SopClosedTitle),
			Body: ds.M(i18n.SopClosed), Actions: ds.Link{Label: ds.M(i18n.SopEditBack), Href: f.Back, Inline: true}}}
	}
	lines := ds.EditLines{ID: "sop-lines", Title: ds.M(i18n.SopEditLinesTitle), Help: ds.M(i18n.SopEditLinesHint), Error: keyMsg(f.Error),
		Columns: []ds.Column{{Label: ds.M(i18n.SopEditLineLabel)}, {Label: ds.M(i18n.SopConsensus), Numeric: true}}}
	for i, l := range f.Lines {
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.SopEditLineHead, l.Group, l.Unit, l.Month, l.Forecast), Cells: []ds.EditCell{{
			ID: "sop-consensus-" + number(i+1).Text, Name: FieldSopConsensus + l.Key, Value: l.Value, Error: keyMsg(l.Error), Numeric: true,
			Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}}}})
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: ds.Form{
		ID: "sop-edit-form", Action: f.Back + "/" + SopEdit, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Body: lines,
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.SopEditButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "sop-edit-button"}},
			ds.Button{Label: ds.M(i18n.SopEditBack), Href: f.Back}),
	}}
}
