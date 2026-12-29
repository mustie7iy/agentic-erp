package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// CostPlans is the plan versions' list (listPlanCategories, SAP's plan
// versions and categories, KP06's version): each version's code, name,
// whether it is locked and when it last changed, by code.
func CostPlans(s Shell, l CostPlanList) templ.Component { return Screen(s, costPlansPage(l)) }

// costPlansPage fills the list: a new version is its primary action; a
// code that is not one or the API's refusal takes the table's place.
func costPlansPage(l CostPlanList) ds.ListPage {
	code := msgError(ds.Field{ID: "costplans-code", Name: FieldCostPlanCode, Label: ds.M(i18n.CostPlanCode), Help: ds.M(i18n.CostPlanCodeHint),
		Value: l.Code, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, l.CodeError)
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.CostPlanTitle), Sub: ds.M(i18n.CostPlanLead)},
		Filters: ds.FilterBar{Action: PlanCategoriesPath, Clear: PlanCategoriesPath, Fields: []ds.Field{code}}}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.CostPlanNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.CodeError == "":
		p.Table = costPlanTable(l)
	}
	return p
}

// costPlanTable is a page of versions, each leading to its page.
func costPlanTable(l CostPlanList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.CostPlanCaption),
		Columns:    columns([]i18n.Key{i18n.CostPlanCode, i18n.CostPlanName, i18n.CostPlanStatus, i18n.CostPlanUpdated}),
		Empty:      ds.Empty{Icon: "stack", Title: ds.M(i18n.CostPlanEmpty), Body: ds.M(i18n.CostPlanEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Code), ds.Data(r.Name), costPlanStatus(r.Locked),
			ds.DateTime(r.Updated)}})
	}
	return t
}

// costPlanStatus is a version's state as a tag: locked, so its plan does
// not move, or open.
func costPlanStatus(locked bool) ds.Tag {
	if locked {
		return ds.Tag{Label: ds.M(i18n.CostPlanLocked), Tone: ds.Warning}
	}
	return ds.Tag{Label: ds.M(i18n.CostPlanOpen), Tone: ds.Success}
}

// CostPlanDocument is a plan version's page on the document template
// (ADR-0085; SAP KP06's version, its lock): its code, name and state,
// what was just done or refused, its lock or unlock, the first page of
// its lines in a company's year, and the pages it leads to. The page
// computes nothing: every amount is the API's.
func CostPlanDocument(s Shell, cp CostPlanPage) templ.Component {
	return Screen(s, costPlanDocumentPage(cp))
}

// costPlanDocumentPage fills the document.
func costPlanDocumentPage(cp CostPlanPage) ds.DocumentPage {
	p := ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CostPlanTitle), Href: PlanCategoriesPath}, {Label: ds.Raw(cp.Code)}},
			Title:      ds.M(i18n.CostPlanOne), Code: cp.Code, Sub: ds.Raw(cp.Name), Status: costPlanStatus(cp.Locked),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.CostPlanUpdated), Value: ds.DateTime(cp.Updated)}}},
		},
		Notice: doneOrRefused("costplan-done", cp.Done, cp.Refusal),
		Body:   ds.Group(costPlanCards(cp)...),
	}
	if cp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: cp.Links.Audit, Icon: "history"}
	}
	return p
}

// costPlanCards are the page's sections: its decision first (polish 2),
// its lines, and the pages it leads to.
func costPlanCards(cp CostPlanPage) []templ.Component {
	cards := []templ.Component{costPlanActions(cp), ds.Card{Title: ds.M(i18n.CostPlanLinesTitle), Body: costPlanLinesCard(cp)}}
	l := cp.Links
	return append(cards, journalLinks(journalLink{l.New, i18n.CostPlanNewLinesLink}, journalLink{l.Upload, i18n.CostPlanUploadLink},
		journalLink{l.Copy, i18n.CostPlanCopyLink}, journalLink{l.Lines, i18n.CostPlanAllLinesLink})...)
}

// costPlanActions are the version's lock or unlock, or why there is
// none. Locking keeps its plan from moving; unlocking lets batches
// replace it again, so it is the dangerous kind.
func costPlanActions(cp CostPlanPage) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.CostPlanActionsTitle)}
	if cp.Why != "" {
		d.Note = ds.Note{Body: ds.M(cp.Why)}
	}
	if a := cp.Lock; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "costplan-lock", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.CostPlanLockHint), Submit: ds.Button{Label: ds.M(i18n.CostPlanLockButton), Icon: "lock-closed",
				Attrs: templ.Attributes{"id": "costplan-lock-button"}}})
	}
	if a := cp.Unlock; a != nil {
		d.Forms = append(d.Forms, ds.ActionForm{ID: "costplan-unlock", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.CostPlanUnlockHint), Submit: ds.Button{Label: ds.M(i18n.CostPlanUnlockButton), Kind: ds.DangerKind,
				Attrs: templ.Attributes{"id": "costplan-unlock-button"}}})
	}
	return d
}

// costPlanLinesCard is the version's lines in the company and year the
// filter chose, a first page of them; no company to choose, a year that
// is none or the API's refusal in their place.
func costPlanLinesCard(cp CostPlanPage) templ.Component {
	bar := ds.FilterBar{Action: PlanCategoryPath(cp.ID), Fields: costPlanYearFields("costplan", cp.Filters)}
	switch {
	case cp.NoCompany:
		return ds.Empty{Icon: "building", Title: ds.M(i18n.CostPlanNoCompany), Body: ds.M(i18n.CostPlanNoCompanyHint)}
	case cp.LinesError != nil:
		return ds.Group(bar, RefusalMessage(*cp.LinesError))
	case len(cp.Filters.Errors) > 0:
		return bar
	}
	return ds.Group(bar, costPlanLineTable(cp.Lines, cp.LinesMore, false))
}

// costPlanYearFields are a company's choice (offered when the companies
// could be listed) and the fiscal year, each with what is wrong with it;
// prefix makes their ids the page's own.
func costPlanYearFields(prefix string, f CostPlanFilters) []ds.Field {
	var fields []ds.Field
	company := ""
	if f.Companies != nil {
		company = "#" + prefix + "-company"
		fields = append(fields, msgError(ds.Field{Kind: ds.SelectField, ID: prefix + "-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany),
			Options: options(f.Companies)}, f.Errors[FieldCompany]))
	}
	// A plan is always one year's: the year is chosen from the company's,
	// asked for again when the bar's company changes.
	return append(fields, filtered(msgError(ds.Field{ID: prefix + "-year", Name: FieldYear, Label: ds.M(i18n.CostPlanYear), Value: f.Year, Code: true,
		Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}, f.Errors[FieldYear]), f.Picks.Period.Years.Choose(f.Year, false, company)))
}

// costPlanLineTable is a page of plan lines, the latest period last as
// the API orders them; versioned adds each line's version.
func costPlanLineTable(rows []CostPlanLineRow, more string, versioned bool) ds.Table {
	labels := []i18n.Key{i18n.CostPlanPeriod, i18n.CostPlanCostCenter, i18n.CostPlanProfitCenter, i18n.CostPlanAccount, i18n.CostPlanAmount,
		i18n.CostPlanQuantity}
	if versioned {
		labels = append([]i18n.Key{i18n.CostPlanVersion}, labels...)
	}
	t := ds.Table{Caption: ds.M(i18n.CostPlanLinesTitle), Columns: columns(labels, i18n.CostPlanPeriod, i18n.CostPlanAmount, i18n.CostPlanQuantity),
		Empty:      ds.Empty{Icon: "table", Title: ds.M(i18n.CostPlanLinesEmpty), Body: ds.M(i18n.CostPlanLinesEmptyHint)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: more}}
	for _, r := range rows {
		cells := []templ.Component{number(r.Period), costPlanData(r.CostCenter), costPlanData(r.ProfitCenter), costPlanData(r.Account), money(r.Amount),
			costPlanQuantity(r.Quantity, r.Unit)}
		if versioned {
			cells = append([]templ.Component{code(r.Version)}, cells...)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: cells})
	}
	return t
}

// costPlanData is a center or an account by its code and name, data,
// or the dash where a line has none.
func costPlanData(s string) templ.Component {
	if s == "" {
		return none
	}
	return ds.Data(s)
}

// costPlanQuantity is a line's quantity with its unit, the dash for none.
func costPlanQuantity(value, unit string) templ.Component {
	if value == "" {
		return none
	}
	return ds.Money(value, unit)
}

// CostPlanFormPage is the form of a new plan version (createPlanCategory,
// SAP's plan version): its code, unique in the tenant, and its name. A
// person who may not create versions gets the page saying so in place of
// the form.
func CostPlanFormPage(s Shell, f CostPlanForm) templ.Component { return Screen(s, costPlanFormPage(f)) }

// costPlanFormPage fills the page, under the versions in the breadcrumb.
func costPlanFormPage(f CostPlanForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CostPlanNewTitle), Sub: ds.M(i18n.CostPlanNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CostPlanTitle), Href: PlanCategoriesPath}, {Label: ds.M(i18n.CostPlanNewTitle)}}}
	if f.Barred {
		return barredPage(header, i18n.CostPlanBarredTitle, i18n.CostPlanBarred)
	}
	fields := []ds.Field{
		{ID: "costplan-code", Name: FieldCostPlanCode, Label: ds.M(i18n.CostPlanCode), Help: ds.M(i18n.CostPlanCodeNewHint), Code: true, Required: true,
			Attrs: templ.Attributes{"autocomplete": "off"}},
		{ID: "costplan-name", Name: FieldCostPlanName, Label: ds.M(i18n.CostPlanName), Required: true, Wide: true},
	}
	form := ds.Form{ID: "costplan-form", Action: NewPlanCategoryPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Help: ds.M(i18n.CostPlanNewHelp), Fields: saidFields(f.Values, f.Errors, fields)}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.CostPlanCreate), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "costplan-save"}},
			ds.Button{Label: ds.M(i18n.CostPlanBack), Kind: ds.Subtle, Href: PlanCategoriesPath})}
	form.Errors = costPlanErrors("costplan-errors", form.Sections[0].Fields, f.Errors)
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// saidFields are a form's fields each with its value and what the form
// says of it.
func saidFields(values map[string]string, errs map[string]FormSaid, fields []ds.Field) []ds.Field {
	for i := range fields {
		fields[i] = saidField(values, errs, fields[i])
	}
	return fields
}

// costPlanErrors is a form's summary of what is wrong, each wrong field
// linked; nil when nothing is.
func costPlanErrors(id string, fields []ds.Field, errs map[string]FormSaid) *ds.Message {
	var wrong []ds.Link
	for _, f := range fields {
		if _, bad := errs[f.Name]; bad {
			wrong = append(wrong, ds.Link{Label: f.Label, Href: "#" + f.ID})
		}
	}
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: id, Title: ds.M(i18n.CostPlanFormErrors), Items: wrong}
}
