package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// AllocKeys is the statistical key figures' list
// (listStatisticalKeyFigures; ADR-0064 As built T60j): each with its code,
// name, unit and company.
func AllocKeys(s Shell, l AllocKeyList) templ.Component { return Screen(s, allocKeysPage(l)) }

// allocKeysPage fills the list.
func allocKeysPage(l AllocKeyList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.AllocKeysTitle), Sub: ds.M(i18n.AllocKeysLead)}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AllocKeyNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p.Filters = ds.FilterBar{Action: KeyFiguresPath, Clear: KeyFiguresPath}
	if l.Companies != nil {
		p.Filters.Fields = append(p.Filters.Fields, companyChoice("alloc-keys-company", l.Companies))
	}
	p.Filters.Fields = append(p.Filters.Fields, ds.Field{ID: "alloc-keys-code", Name: FieldAllocCode, Label: ds.M(i18n.AllocCode), Value: l.Code,
		Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}})
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.AllocKeysRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		t := ds.Table{Caption: ds.M(i18n.AllocKeysTitle), Columns: columns([]i18n.Key{i18n.AllocCode, i18n.AllocName, i18n.AllocUnit, i18n.AllocCompany}),
			Empty:      ds.Empty{Icon: "number-symbol", Title: ds.M(i18n.AllocKeysEmpty), Body: ds.M(i18n.AllocKeysEmptyHint)},
			Pagination: ds.Pagination{Next: l.More}}
		for _, r := range l.Rows {
			t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), code(r.Unit), ds.Data(r.Company)}})
		}
		p.Table = t
	}
	return p
}

// AllocKeyDocument is a key figure's page: its unit and company, and its
// values in the period asked for, per cost center, with the total the API
// gives. Posting values is its primary action.
func AllocKeyDocument(s Shell, kp AllocKeyPage) templ.Component {
	return Screen(s, allocKeyDocumentPage(kp))
}

// allocKeyDocumentPage fills the document.
func allocKeyDocumentPage(kp AllocKeyPage) ds.DocumentPage {
	var buttons []templ.Component
	if kp.Post != "" {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.AllocPostButton), Kind: ds.Primary, Icon: "add", Href: kp.Post})
	}
	if kp.Audit != "" {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.AuditLink), Href: kp.Audit, Icon: "history"})
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocKeysTitle), Href: KeyFiguresPath}, {Label: ds.Raw(kp.Code)}},
			Title: ds.M(i18n.AllocKeyOne), Code: kp.Code, Sub: ds.Raw(kp.Name),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AllocUnit), Value: code(kp.Unit)}, {Label: ds.M(i18n.AllocCompany), Value: ds.Data(kp.Company)}}}},
		Body: ds.Card{Title: ds.M(i18n.AllocValuesTitle), Body: ds.Group(allocPeriodFilter(kp), allocKeyValues(kp))},
	}
	if len(buttons) > 0 {
		p.Header.Actions = ds.Group(buttons...)
	}
	if kp.Done != "" {
		p.Notice = ds.Message{Tone: ds.Success, ID: "alloc-key-done", Title: ds.M(kp.Done)}
	}
	return p
}

// allocPeriodFilter asks for the period whose values are shown.
func allocPeriodFilter(kp AllocKeyPage) ds.FilterBar {
	return ds.FilterBar{Action: KeyFigurePath(kp.ID), Fields: []ds.Field{
		msgError(ds.Field{ID: "alloc-key-year", Name: FieldYear, Label: ds.M(i18n.AllocYear), Value: kp.Year, Attrs: templ.Attributes{"inputmode": "numeric"}},
			kp.YearError),
		msgError(ds.Field{ID: "alloc-key-period", Name: FieldPeriod, Label: ds.M(i18n.AllocPeriod), Value: kp.Period,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, kp.PeriodError),
	}}
}

// allocKeyValues are the period's values a page at a time with their
// total; before a period is asked for, the note that asks for one; the
// API's refusal in their place.
func allocKeyValues(kp AllocKeyPage) templ.Component {
	switch {
	case kp.ValuesError != nil:
		return RefusalMessage(*kp.ValuesError)
	case !kp.Asked:
		return ds.Note{Body: ds.M(i18n.AllocValuesAsk)}
	}
	t := ds.Table{Caption: ds.M(i18n.AllocValuesTitle), Columns: columns([]i18n.Key{i18n.AllocCenter, i18n.AllocValue}, i18n.AllocValue),
		Empty:      ds.Empty{Icon: "number-symbol", Title: ds.M(i18n.AllocValuesEmpty)},
		Pagination: ds.Pagination{Next: kp.More},
		Foot:       []templ.Component{ds.M(i18n.AllocTotal), ds.Money(kp.Total, kp.Unit)}}
	for _, v := range kp.Values {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(v.Center), ds.Money(v.Value, kp.Unit)}})
	}
	return t
}

// AllocKeyFormPage is the form of a new key figure
// (createStatisticalKeyFigure): its company, code, name and unit. A person
// who may not create key figures gets the page saying so.
func AllocKeyFormPage(s Shell, f AllocKeyForm) templ.Component { return Screen(s, allocKeyFormPage(f)) }

// allocKeyFormPage fills the page.
func allocKeyFormPage(f AllocKeyForm) ds.DocumentPage {
	header := ds.PageHeader{Title: ds.M(i18n.AllocKeyNew), Sub: ds.M(i18n.AllocKeyNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocKeysTitle), Href: KeyFiguresPath}, {Label: ds.M(i18n.AllocKeyNew)}}}
	if f.Barred {
		return barredPage(header, i18n.AllocKeyBarredTitle, i18n.AllocKeyBarred)
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "alloc-key-company", Name: FieldCompany, Label: ds.M(i18n.AllocCompany), Required: true,
			Options: options(markChosen(f.Companies, f.Values[FieldCompany]))},
		{ID: "alloc-key-code", Name: FieldAllocCode, Label: ds.M(i18n.AllocCode), Help: ds.M(i18n.AllocCodeHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off"}},
		{ID: "alloc-key-name", Name: FieldAllocName, Label: ds.M(i18n.AllocName), Required: true},
		{ID: "alloc-key-unit", Name: FieldAllocUnit, Label: ds.M(i18n.AllocUnit), Help: ds.M(i18n.AllocUnitHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off"}},
	}
	var wrong []ds.Link
	for i := range fields {
		fields[i] = saidField(f.Values, f.Errors, fields[i])
		if _, bad := f.Errors[fields[i].Name]; bad {
			wrong = append(wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	form := ds.Form{ID: "alloc-key-form", Action: NewKeyFigurePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.AllocKeySection), Help: ds.M(i18n.AllocKeyHelp), Fields: fields}},
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.AllocKeyCreate), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "alloc-key-create"}},
			ds.Button{Label: ds.M(i18n.AllocCancel), Kind: ds.Subtle, Href: KeyFiguresPath})}}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "alloc-key-errors", Title: ds.M(i18n.AllocFormErrors), Items: wrong}
	}
	return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Body: form}
}

// AllocPostFormPage is the form that posts a key figure's values for a
// period (createStatisticalKeyFigurePosting; SAP KB31N): the fiscal year
// and period, and a line per cost center with its value in the key
// figure's unit, which adds to what was posted before. A person who may
// not post values gets the page saying so.
func AllocPostFormPage(s Shell, f AllocPostForm) templ.Component {
	return Screen(s, allocPostFormPage(f))
}

// allocPostFieldsOf are a posting's line: its cost center and its value.
var allocPostFieldsOf = []allocLineField{{FieldAllocCenter, i18n.AllocCenter, allocCentersList, false}, {FieldAllocValue, i18n.AllocValue, "", true}}

// allocPostFormPage fills the page, under the key figure in the
// breadcrumb.
func allocPostFormPage(f AllocPostForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.AllocPostTitle), Code: f.KeyFigure, Sub: ds.Raw(f.Name),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocKeysTitle), Href: KeyFiguresPath}, {Label: ds.Raw(f.KeyFigure), Href: f.KeyPath},
			{Label: ds.M(i18n.AllocPostTitle)}}}
	if f.Barred {
		header.Code, header.Breadcrumb = "", ds.Breadcrumb{{Label: ds.M(i18n.AllocKeysTitle), Href: KeyFiguresPath}, {Label: ds.M(i18n.AllocPostTitle)}}
		return barredPage(header, i18n.AllocPostBarredTitle, i18n.AllocPostBarred)
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AllocUnit), Value: code(f.Unit)}}}
	fields := []ds.Field{
		{ID: "alloc-post-year", Name: FieldYear, Label: ds.M(i18n.AllocYear), Required: true, Attrs: templ.Attributes{"inputmode": "numeric"}},
		{ID: "alloc-post-period", Name: FieldPeriod, Label: ds.M(i18n.AllocPeriod), Help: ds.M(i18n.AllocPeriodHint), Required: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
	}
	var wrong []ds.Link
	for i := range fields {
		fields[i] = saidField(f.Values, f.Errors, fields[i])
		if _, bad := f.Errors[fields[i].Name]; bad {
			wrong = append(wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	buttons := []templ.Component{ds.Button{Label: ds.M(i18n.AllocPostButton), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "alloc-post-send"}}}
	if f.CanAdd() {
		buttons = append(buttons, addLineButton("alloc-post-add"))
	}
	form := ds.Form{ID: "alloc-post-form", Action: f.Action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.AllocPostSection), Help: ds.M(i18n.AllocPostHelp, f.Unit), Fields: fields}},
		Body: ds.Group(formSuggestions(allocCentersList, f.Centers),
			allocLines("alloc-post-lines", i18n.AllocValuesTitle, ds.M(i18n.AllocValuesHint, f.Unit), f.LinesError, allocPostFieldsOf, f.Lines)),
		Actions: ds.Region{Row: true, Body: ds.Group(append(buttons, ds.Button{Label: ds.M(i18n.AllocCancel), Kind: ds.Subtle, Href: f.KeyPath})...)}}
	if len(wrong) > 0 || f.LinesError != "" {
		form.Errors = &ds.Message{ID: "alloc-post-errors", Title: ds.M(i18n.AllocFormErrors), Items: wrong}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}
