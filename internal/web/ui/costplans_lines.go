package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostPlanLinesPage is the plan lines of a company's fiscal year
// (listPlanLines, SAP KP06's overview): every version's or one's, a cost
// center's (by its code), a profit center's or an account's (by its
// number), or the lines one batch wrote, by period. Each amount is the
// API's in the company's currency, debit positive: costs positive,
// revenue negative, never summed here.
func CostPlanLinesPage(s Shell, l CostPlanLines) templ.Component {
	return Screen(s, costPlanLinesPage(l))
}

// costPlanLinesPage fills the list: planning by batch is its primary
// action, a file its other; no company, a filter that names nothing or
// the API's refusal takes the table's place.
func costPlanLinesPage(l CostPlanLines) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.CostPlanLinesTitle), Sub: ds.M(i18n.CostPlanLinesLead)}, Filters: costPlanLineFilters(l.Filters)}
	var actions []templ.Component
	if l.New != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CostPlanNewLinesLink), Kind: ds.Primary, Icon: "add", Href: l.New})
	}
	if l.Upload != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.CostPlanUploadLink), Icon: "arrow-upload", Href: l.Upload})
	}
	p.Header.Actions = ds.Group(actions...)
	var notices []templ.Component
	if l.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "costplan-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(l.Done)})
	}
	if l.AllLines != "" {
		notices = append(notices, ds.Message{ID: "costplan-batch", Title: ds.M(i18n.CostPlanBatchShown), Body: ds.M(i18n.CostPlanBatchShownHint),
			Items: []ds.Link{{Label: ds.M(i18n.CostPlanAllLinesLink), Href: l.AllLines}}})
	}
	switch {
	case l.NoCompany:
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "costplan-no-company", Title: ds.M(i18n.CostPlanNoCompany),
			Body: ds.M(i18n.CostPlanNoCompanyHint)})
	case l.Refusal != nil:
		notices = append(notices, RefusalMessage(*l.Refusal))
	case l.Wrong:
		notices = append(notices, ds.Message{Tone: ds.Warning, ID: "costplan-wrong", Title: ds.M(i18n.CostPlanFilterWrong),
			Body: ds.M(i18n.CostPlanFilterWrongHint)})
	default:
		p.Table = costPlanLineTable(l.Rows, l.More, true)
	}
	p.Notice = ds.Group(notices...)
	return p
}

// costPlanLineFilters are the list's company and year, its version
// (offered when the versions could be listed), the codes it may be
// narrowed to, and the batch kept.
func costPlanLineFilters(f CostPlanFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: PlanLinesPath, Clear: PlanLinesPath, Fields: costPlanYearFields("costplan-lines", f)}
	if f.Versions != nil {
		bar.Fields = append(bar.Fields, msgError(ds.Field{Kind: ds.SelectField, ID: "costplan-lines-version", Name: FieldPlanVersion,
			Label: ds.M(i18n.CostPlanVersion), Options: append([]ds.Option{{Label: ds.M(i18n.CostPlanVersionAll)}}, options(f.Versions)...)},
			f.Errors[FieldPlanVersion]))
	}
	// Each code is searched in the company's pick list, asked with the
	// bar's own choice of company, else with the page's company.
	company, of := "", f.Picks.Company
	if f.Companies != nil {
		company, of = "#costplan-lines-company", ""
	}
	typed := func(id, name string, label, hint i18n.Key, value string, l Lookup) ds.Field {
		return barSearch(msgError(ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(hint), Value: value, Code: true,
			Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, f.Errors[name]), l, company, of)
	}
	bar.Fields = append(bar.Fields,
		typed("costplan-lines-cost", FieldCostPlanCostCenter, i18n.CostPlanCostCenter, i18n.CostPlanCostCenterHint, f.CostCenter, f.Picks.Centers),
		typed("costplan-lines-profit", FieldCostPlanProfitCenter, i18n.CostPlanProfitCenter, i18n.CostPlanProfitCenterHint, f.ProfitCenter, f.Picks.Profits),
		typed("costplan-lines-account", FieldCostPlanAccount, i18n.CostPlanAccount, i18n.CostPlanAccountHint, f.Account, f.Picks.Accounts))
	if f.Batch != "" {
		bar.Hidden = []ds.Hidden{{Name: FieldCostPlanBatch, Value: f.Batch}}
	}
	return bar
}

// CostPlanUploadPage is the form that loads plan lines from a CSV file
// (uploadPlanLines, SAP's planning upload): the version, the company and
// the year it plans, and the file, whose rows replace the plan of the
// centers they name. The API checks every row first and names each one
// it refuses by the file's line and column. A person who may not plan
// gets the page saying so in place of the form.
func CostPlanUploadPage(s Shell, f CostPlanUploadForm) templ.Component {
	return Screen(s, costPlanUploadPage(f))
}

// costPlanUploadPage fills the page, under the plan lines in the
// breadcrumb.
func costPlanUploadPage(f CostPlanUploadForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CostPlanUploadTitle), Sub: ds.M(i18n.CostPlanUploadLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CostPlanLinesTitle), Href: PlanLinesPath}, {Label: ds.M(i18n.CostPlanUploadTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.CostPlanLinesBarredTitle, i18n.CostPlanLinesBarred)
	}
	fields := saidFields(map[string]string{FieldYear: f.Year}, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "costplan-upload-version", Name: FieldPlanVersion, Label: ds.M(i18n.CostPlanVersion), Required: true,
			Options: options(f.Versions)},
		{Kind: ds.SelectField, ID: "costplan-upload-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
			Options: options(f.Companies)},
		picked(ds.Field{ID: "costplan-upload-year", Name: FieldYear, Label: ds.M(i18n.CostPlanYear), Required: true, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}, f.Years.Choose(f.Year, false, "#costplan-upload-company")),
	})
	file := ds.File(ds.Field{ID: "costplan-upload-file", Name: FieldFile, Label: ds.M(i18n.CostPlanUploadFile), Help: ds.M(i18n.CostPlanUploadFileHint),
		Required: true, Wide: true}, ".csv,text/csv")
	if said, bad := f.Errors[FieldFile]; bad {
		file.Error = formSaid(said)
	}
	fields = append(fields, file)
	form := ds.Form{ID: "costplan-upload-form", Action: UploadPlanLinesPath, Multipart: true, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCostPlanBatchKey, Value: f.BatchKey}},
		Sections: []ds.Section{{Help: ds.M(i18n.CostPlanUploadHelp), Fields: fields}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.CostPlanUploadButton), Kind: ds.Primary, Icon: "arrow-upload", Submit: true,
			Attrs: templ.Attributes{"id": "costplan-upload-save"}}, ds.Button{Label: ds.M(i18n.CostPlanBackLines), Kind: ds.Subtle, Href: PlanLinesPath})}
	form.Errors = costPlanErrors("costplan-upload-errors", fields, f.Errors)
	if f.Again {
		form.Note = ds.M(i18n.UploadChooseAgain)
	}
	notice := orderEntryNotice(false, f.Refusal)
	if len(f.Rows) > 0 {
		notice = ds.Group(notice, costPlanUploadRows(f.Rows))
	}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// costPlanUploadRows are the file's rows the API refused, by the file's
// line, the column and the API's reason.
func costPlanUploadRows(rows []CostPlanUploadRow) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CostPlanUploadRowsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.CostPlanUploadRow, i18n.CostPlanUploadColumn, i18n.CostPlanUploadReason}, i18n.CostPlanUploadRow)}
	for _, r := range rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(r.Row), code(r.Column), code(r.Reason)}})
	}
	return t
}
