package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OversightExportFormPage is the form that requests an audit evidence
// export on the form template: the companies, the period and its one
// primary button; for a person who may not request one, a notice alone.
func OversightExportFormPage(s Shell, f OversightExportForm) templ.Component {
	return Screen(s, oversightExportFormPage(f))
}

// oversightExportFormPage fills the form template.
func oversightExportFormPage(f OversightExportForm) templ.Component {
	title := ds.M(i18n.OversightExportNewTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OversightExportsTitle), Href: OversightExportsPath}, {Label: title}},
		Title: title, Sub: ds.M(i18n.OversightExportNewLead)}
	if f.Barred {
		return barredPage(header, i18n.OversightBarredTitle, i18n.OversightExportBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.DateField, ID: "oversight-from", Name: FieldFrom, Label: ds.M(i18n.OversightExportFrom), Required: true},
		{Kind: ds.DateField, ID: "oversight-to", Name: FieldTo, Label: ds.M(i18n.OversightExportTo), Required: true,
			Help: ds.M(i18n.OversightExportToHint)}})
	said, bad := f.Errors[FieldOversightCompanies]
	if bad {
		wrong = append([]ds.Link{{Label: ds.M(i18n.OversightExportCompanies), Href: "#oversight-companies-error"}}, wrong...)
	}
	form := ds.Form{ID: "oversight-export-form", Action: NewOversightExportPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Help: ds.M(i18n.OversightExportFormHelp), Fields: fields}},
		Body:     oversightCompanyBoxes(f.Companies, said, bad),
		Actions:  formActions(i18n.OversightExportSubmit, "oversight-export-submit", i18n.OversightBack, OversightExportsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "oversight-errors", Title: ds.M(i18n.OversightFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// oversightCompanyBoxes are the companies to choose, a box each in a
// table, with what is wrong with the choice; none to choose is said so.
func oversightCompanyBoxes(companies []OversightChoice, wrong FormSaid, bad bool) templ.Component {
	var parts []templ.Component
	if bad {
		parts = append(parts, ds.Message{Tone: ds.Danger, ID: "oversight-companies-error", Title: formSaid(wrong)})
	}
	if len(companies) == 0 {
		parts = append(parts, ds.Empty{Icon: "building", Title: ds.M(i18n.OversightNoCompany), Body: ds.M(i18n.OversightNoCompanyHint)})
		return ds.Card{Title: ds.M(i18n.OversightExportCompanies), Body: ds.Group(parts...)}
	}
	t := ds.Table{Caption: ds.M(i18n.OversightExportCompanies), Density: "compact", Columns: columns([]i18n.Key{i18n.OversightExportCompany})}
	for i, c := range companies {
		box := ds.Check{ID: "oversight-company-" + strconv.Itoa(i), Name: FieldOversightCompanies, Value: c.Value, Label: ds.Raw(c.Text),
			Checked: c.Chosen}
		if bad {
			box.DescribedBy = "oversight-companies-error"
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{box}})
	}
	parts = append(parts, ds.Note{Body: ds.M(i18n.OversightExportCompaniesHint), Muted: true}, t)
	return ds.Card{Title: ds.M(i18n.OversightExportCompanies), Body: ds.Group(parts...)}
}

// OversightVerifyFormPage is the form that checks the audit chain on the
// form template: the range, both ends optional, and its one primary
// button; for a person who may not check it, a notice alone.
func OversightVerifyFormPage(s Shell, f OversightVerifyForm) templ.Component {
	return Screen(s, oversightVerifyFormPage(f))
}

// oversightVerifyFormPage fills the form template.
func oversightVerifyFormPage(f OversightVerifyForm) templ.Component {
	title := ds.M(i18n.OversightVerifyTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.OversightExportsTitle), Href: OversightExportsPath}, {Label: title}},
		Title: title, Sub: ds.M(i18n.OversightVerifyLead)}
	if f.Barred {
		return barredPage(header, i18n.OversightBarredTitle, i18n.OversightVerifyBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	numeric := templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.TextField, ID: "oversight-from-seq", Name: FieldOversightFromSeq, Label: ds.M(i18n.OversightVerifyFrom), Optional: true,
			Code: true, Help: ds.M(i18n.OversightVerifyFromHint), Attrs: numeric},
		{Kind: ds.TextField, ID: "oversight-to-seq", Name: FieldOversightToSeq, Label: ds.M(i18n.OversightVerifyTo), Optional: true,
			Code: true, Help: ds.M(i18n.OversightVerifyToHint), Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}})
	form := ds.Form{ID: "oversight-verify-form", Action: OversightVerifyPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Help: ds.M(i18n.OversightVerifyHelp), Fields: fields}},
		Actions:  formActions(i18n.OversightVerifySubmit, "oversight-verify-submit", i18n.OversightBack, OversightExportsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "oversight-errors", Title: ds.M(i18n.OversightFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}
