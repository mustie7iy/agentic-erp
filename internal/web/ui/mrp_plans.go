package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// mrpMaterials is the id of the list of materials the plans' filter and
// the new plan's form suggest.
const mrpMaterials = "mrp-materials"

// MrpPlans is the material plans' list (ADR-0084 §4, batch 120) on the
// list template (ADR-0085): every plan the person may see, or a plant's
// or a material's, each linked to its page, with the way to a new one.
func MrpPlans(s Shell, l MrpPlanList) templ.Component {
	return Screen(s, mrpPlansPage(l))
}

// mrpPlansPage fills the list. The new plan is the page's primary action,
// for a person who may plan.
func mrpPlansPage(l MrpPlanList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.MrpPlansTitle), Sub: ds.M(i18n.MrpPlansLead)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MrpPlanNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: mrpPlanFilters(l), Notice: mrpSuggestions(l.Materials)}
	switch {
	case l.Invalid:
		p.Notice = ds.Group(p.Notice, ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MrpPlansRefusedTitle), Body: ds.M(i18n.FilterInvalid)})
	case l.Refusal != nil:
		p.Notice = ds.Group(p.Notice, RefusalMessage(*l.Refusal))
	case l.MaterialError == "":
		p.Table = mrpPlansTable(l)
	}
	return p
}

// mrpSuggestions are the materials a field suggests, which show nothing
// by themselves.
func mrpSuggestions(materials []Option) ds.Suggestions {
	list := ds.Suggestions{ID: mrpMaterials}
	for _, m := range materials {
		list.Options = append(list.Options, ds.Option{Value: m.Value, Label: ds.Raw(m.Text)})
	}
	return list
}

// mrpPlanFilters are the plant (when the plants could be listed) and the
// material by its number, a plain GET form.
func mrpPlanFilters(l MrpPlanList) ds.FilterBar {
	bar := ds.FilterBar{Action: MaterialPlansPath, Clear: MaterialPlansPath}
	if l.Plants != nil {
		bar.Fields = append(bar.Fields, reportSelect("mrp-plans-plant", FieldPlant, i18n.MrpPlant, append([]Option{{Text: ""}}, l.Plants...), ""))
	}
	material := reportField("mrp-plans-material", FieldMaterial, i18n.MrpMaterial, i18n.MrpMaterialHint, l.Material, l.MaterialError)
	material.Code = true
	if !l.MaterialList.searched() {
		material.Attrs = templ.Attributes{"list": mrpMaterials, "autocomplete": "off"}
	}
	bar.Fields = append(bar.Fields, materialFilter(material, l.MaterialList))
	return bar
}

// mrpTypeTones are the tones of the MRP types: a material runs leave out
// is set apart.
var mrpTypeTones = map[string]string{"reorder_point": ds.Info}

// mrpType is how runs plan a material, in its words.
func mrpType(l Label) ds.Tag { return labelTag(l, mrpTypeTones[l.Raw]) }

// mrpPlansTable is a page of plans. A material's description is another
// party's text: data.
func mrpPlansTable(l MrpPlanList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MrpPlansTitle),
		Columns: columns([]i18n.Key{i18n.MrpMaterial, i18n.MrpDescription, i18n.MrpPlant, i18n.MrpCompany, i18n.MrpType, i18n.MrpReorder,
			i18n.MrpLotSize, i18n.MrpLeadTime}, i18n.MrpReorder, i18n.MrpLeadTime),
		Empty:      ds.Empty{Icon: "data-line", Title: ds.M(i18n.MrpPlansEmpty)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Material), ds.Excerpt(r.Description), ds.Data(r.Plant),
			ds.Code(r.Company), mrpType(r.Type), quantity(r.Reorder.Value, r.Reorder.Unit), labelMsg(r.LotSize), mrpDays(r.LeadTime)}})
	}
	return t
}

// mrpDays is a lead time or a tolerance in days, or the dash where there
// is none.
func mrpDays(days *int32) templ.Component {
	if days == nil {
		return none
	}
	return ds.M(i18n.MrpDays, *days)
}

// MrpPlan is one material plan on the document template: how runs plan
// the material at the plant, its stock there, the plant's latest runs,
// and the ways to change it and to plan the plant.
func MrpPlan(s Shell, d MrpPlanDoc) templ.Component {
	return Screen(s, mrpPlanDocument(d))
}

// mrpPlanDocument fills the document. Its change is the page's primary
// action.
func mrpPlanDocument(d MrpPlanDoc) ds.DocumentPage {
	var notices, actions []templ.Component
	if d.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, ID: "mrp-plan-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(d.Done)})
	}
	if d.Edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.MrpPlanEditButton), Kind: ds.Primary, Icon: "edit", Href: d.Edit,
			Attrs: templ.Attributes{"id": "mrp-plan-edit"}})
	}
	if d.Run != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.MrpRunStartButton), Icon: "arrow-sync", Href: d.Run, Attrs: templ.Attributes{"id": "mrp-plan-run"}})
	}
	title := ds.M(i18n.MrpPlanTitle)
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MrpPlansTitle), Href: MaterialPlansPath}, {Label: title}},
			Title:      title, Code: d.Material, Status: mrpType(d.Type),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MrpDescription), Value: ds.Data(d.Description)},
				{Label: ds.M(i18n.MrpPlant), Value: ds.Data(d.Plant)}, {Label: ds.M(i18n.MrpCompany), Value: ds.Code(d.Company)},
				{Label: ds.M(i18n.MrpReorder), Value: quantity(d.Reorder.Value, d.Reorder.Unit)}}},
			Actions: ds.Group(actions...),
		},
		Notice: ds.Group(notices...),
		Body: ds.Group(ds.Card{Title: ds.M(i18n.MrpPlanLotTitle), Body: mrpPlanFacts(d)}, mrpPlanStock(d),
			ds.Card{Title: ds.M(i18n.MrpPlanRunsTitle), Body: mrpPlanRuns(d), Foot: mrpRunsLink(d.RunsPath)}),
	}
}

// mrpPlanFacts are how a run sizes and dates what it proposes, the
// account it names, the lead time and the push-out tolerance: each quantity only when the plan
// has it, the day a lot is needed by only for a procedure by period.
func mrpPlanFacts(d MrpPlanDoc) ds.Facts {
	facts := []ds.Fact{{Label: ds.M(i18n.MrpLotSize), Value: labelMsg(d.LotSize)}}
	for _, q := range []struct {
		label i18n.Key
		q     MrpQuantity
	}{{i18n.MrpFixedLot, d.FixedLot}, {i18n.MrpMaxStock, d.MaxStock}, {i18n.MrpMinLot, d.MinLot}, {i18n.MrpMaxLot, d.MaxLot},
		{i18n.MrpRounding, d.Rounding}} {
		if q.q.Value != "" {
			facts = append(facts, ds.Fact{Label: ds.M(q.label), Value: quantity(q.q.Value, q.q.Unit)})
		}
	}
	if d.Period {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.MrpLotDate), Value: labelMsg(d.LotDate)})
	}
	var lead templ.Component = ds.M(i18n.MrpLeadTimeNone)
	if d.LeadTime != nil {
		lead = mrpDays(d.LeadTime)
	}
	var pushOut templ.Component = ds.M(i18n.MrpLeadTimeNone)
	if d.PushOut != nil {
		pushOut = mrpDays(d.PushOut)
	}
	return ds.Facts{Rows: true, Items: append(facts, ds.Fact{Label: ds.M(i18n.MrpAccount), Value: ds.Code(d.Account)},
		ds.Fact{Label: ds.M(i18n.MrpLeadTime), Value: lead}, ds.Fact{Label: ds.M(i18n.MrpPushOut), Value: pushOut},
		ds.Fact{Label: ds.M(i18n.MrpChanged), Value: ds.Date(d.Updated.UTC())})}
}

// mrpPlanStock is the material's stock at the plant by storage location,
// with the way to the stock's page; its refusal in its place; nothing for
// a person who may not read stock.
func mrpPlanStock(d MrpPlanDoc) templ.Component {
	if d.StockHidden {
		return templ.NopComponent
	}
	card := ds.Card{Title: ds.M(i18n.MrpPlanStockTitle)}
	if d.StockPath != "" {
		card.Foot = ds.Link{Label: ds.M(i18n.MrpPlanStockLink), Href: d.StockPath, Standalone: true}
	}
	if d.StockRefusal != nil {
		card.Body = RefusalMessage(*d.StockRefusal)
		return card
	}
	t := ds.Table{Caption: ds.M(i18n.MrpPlanStockTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.MrpLocation, i18n.MrpUnrestricted, i18n.MrpQI, i18n.MrpBlocked}, i18n.MrpUnrestricted, i18n.MrpQI, i18n.MrpBlocked),
		Empty:   ds.Empty{Icon: "box", Title: ds.M(i18n.MrpPlanStockEmpty)}}
	for _, r := range d.Stock {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(r.Location), quantity(r.Unrestricted.Value, r.Unrestricted.Unit),
			quantity(r.QI.Value, r.QI.Unit), quantity(r.Blocked.Value, r.Blocked.Unit)}})
	}
	card.Body = t
	return card
}

// mrpPlanRuns are the plant's latest runs, or their refusal.
func mrpPlanRuns(d MrpPlanDoc) templ.Component {
	if d.RunsRefusal != nil {
		return RefusalMessage(*d.RunsRefusal)
	}
	return mrpRunsTable(d.Runs, "", true)
}

// mrpRunsLink is the way to every run of the plant.
func mrpRunsLink(path string) templ.Component {
	return ds.Link{Label: ds.M(i18n.MrpPlanRunsLink), Href: path, Standalone: true}
}

// MrpPlanFormPage is the form of a new material plan or of a plan's
// change on the form template; for a person who may not plan, a notice
// alone.
func MrpPlanFormPage(s Shell, f MrpPlanForm) templ.Component {
	return Screen(s, mrpPlanFormPage(f))
}

// mrpPlanFormPage fills the form template.
func mrpPlanFormPage(f MrpPlanForm) templ.Component {
	title := ds.M(i18n.MrpPlanNewTitle)
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.MrpPlansTitle), Href: MaterialPlansPath}}
	if f.Edit {
		title = ds.M(i18n.MrpPlanEditTitle)
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Material), Href: f.Back})
	}
	header := ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: title}), Title: title, Sub: ds.M(i18n.MrpPlanFormLead)}
	if f.Barred {
		return barredPage(header, i18n.MrpBarredTitle, i18n.MrpPlanBarred)
	}
	if f.Edit {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MrpMaterial), Value: ds.Code(f.Material)}, {Label: ds.M(i18n.MrpPlant), Value: ds.Data(f.Plant)}}}
	}
	var notice templ.Component
	switch {
	case f.Refusal != nil:
		notice = RefusalMessage(*f.Refusal)
	case f.Unchanged:
		notice = ds.Message{Tone: ds.Warning, ID: "mrp-plan-unchanged", Title: ds.M(i18n.MrpPlanUnchanged)}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: mrpPlanFormOf(f)}
}

// mrpOption is a choice of a select by its value and its words.
type mrpOption struct {
	value string
	label i18n.Key
}

// The choices of the plan form's selects, in their order.
var (
	mrpTypeChoices = []mrpOption{{"reorder_point", i18n.MrpTypeReorder}, {"no_planning", i18n.MrpTypeNone}}
	mrpLotChoices  = []mrpOption{{"lot_for_lot", i18n.MrpLotForLot}, {"fixed", i18n.MrpLotFixed}, {"replenish_to_maximum", i18n.MrpLotMaximum},
		{"daily", i18n.MrpLotDaily}, {"weekly", i18n.MrpLotWeekly}, {"monthly", i18n.MrpLotMonthly}}
	mrpDateChoices = []mrpOption{{"first_requirement", i18n.MrpLotDateFirst}, {"period_start", i18n.MrpLotDateStart}}
)

// mrpChoices are a select's choices with the one chosen; a value the
// workspace does not know (an open enumeration's) is offered as it is,
// so a change keeps it.
func mrpChoices(of []mrpOption, chosen string) []ds.Option {
	out := make([]ds.Option, 0, len(of)+1)
	known := false
	for _, o := range of {
		out = append(out, ds.Option{Value: o.value, Label: ds.M(o.label), Selected: o.value == chosen})
		known = known || o.value == chosen
	}
	if !known && chosen != "" {
		out = append(out, ds.Option{Value: chosen, Label: ds.Raw(chosen), Selected: true})
	}
	return out
}

// mrpFormFields are the plan's own fields, each with its value as typed
// and what is wrong with it.
func mrpFormFields(f MrpPlanForm) []ds.Field {
	quantityField := func(name string, label, help i18n.Key) ds.Field {
		return ds.Field{Kind: ds.AmountField, Name: name, Label: ds.M(label), Help: ds.M(help), Optional: true}
	}
	account := ds.Field{Name: FieldMrpAccount, Label: ds.M(i18n.MrpAccount), Help: ds.M(i18n.MrpAccountHint), Required: true, Code: true,
		Pick: f.AccountList.Search(mrpCompanyField)}
	if f.Accounts != nil && !f.AccountList.searched() {
		account.Attrs = templ.Attributes{"list": "mrp-accounts", "autocomplete": "off"}
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, Name: FieldMrpType, Label: ds.M(i18n.MrpType), Help: ds.M(i18n.MrpTypeHint), Required: true,
			Options: mrpChoices(mrpTypeChoices, f.Values[FieldMrpType])},
		{Kind: ds.AmountField, Name: FieldMrpReorder, Label: ds.M(i18n.MrpReorder), Help: ds.M(i18n.MrpQuantityHint), Required: true},
		{Kind: ds.SelectField, Name: FieldMrpLotSize, Label: ds.M(i18n.MrpLotSize), Help: ds.M(i18n.MrpLotSizeHint), Required: true,
			Options: mrpChoices(mrpLotChoices, f.Values[FieldMrpLotSize])},
		quantityField(FieldMrpFixedLot, i18n.MrpFixedLot, i18n.MrpFixedLotHint),
		quantityField(FieldMrpMaxStock, i18n.MrpMaxStock, i18n.MrpMaxStockHint),
		quantityField(FieldMrpMinLot, i18n.MrpMinLot, i18n.MrpLotLimitHint),
		quantityField(FieldMrpMaxLot, i18n.MrpMaxLot, i18n.MrpLotLimitHint),
		quantityField(FieldMrpRounding, i18n.MrpRounding, i18n.MrpLotLimitHint),
		{Kind: ds.SelectField, Name: FieldMrpLotDate, Label: ds.M(i18n.MrpLotDate), Help: ds.M(i18n.MrpLotDateHint), Required: true,
			Options: mrpChoices(mrpDateChoices, f.Values[FieldMrpLotDate])},
		account,
		{Name: FieldMrpLeadTime, Label: ds.M(i18n.MrpLeadTime), Help: ds.M(i18n.MrpLeadTimeHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
		{Name: FieldMrpPushOut, Label: ds.M(i18n.MrpPushOut), Help: ds.M(i18n.MrpPushOutHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}},
	}
	return fields
}

// mrpCompanyField is the selector of the form's company, which the
// account's search is asked with: a hidden field the server fills, as
// the form has no choice of company (a new plan's is its plant's, known
// once the form was sent; a change's is the plan's).
const mrpCompanyField = "#mrp-plan-form input[name='" + FieldCompany + "']"

// mrpPlanFormOf is the form itself: a real form posting the CSRF token,
// the plan's ETag as If-Match (a change's) and its own idempotency key; a
// new plan's plant and material first; a summary of what is wrong; its
// one primary button.
func mrpPlanFormOf(f MrpPlanForm) ds.Form {
	var fields []ds.Field
	if !f.Edit {
		material := ds.Field{Name: FieldMaterial, Label: ds.M(i18n.MrpMaterial), Help: ds.M(i18n.MrpMaterialFormHint), Required: true, Code: true}
		if !f.MaterialList.searched() {
			material.Attrs = templ.Attributes{"list": mrpMaterials, "autocomplete": "off"}
		}
		material.Pick = f.MaterialList.Search("")
		fields = append(fields, ds.Field{Kind: ds.SelectField, Name: FieldPlant, Label: ds.M(i18n.MrpPlant), Required: true,
			Options: options(append([]Option{{Text: ""}}, f.Plants...))}, material)
	}
	fields = append(fields, mrpFormFields(f)...)
	var wrong []ds.Link
	for i := range fields {
		fd := &fields[i]
		fd.ID = "mrp-plan-" + fd.Name
		if fd.Kind != ds.SelectField {
			fd.Value = f.Values[fd.Name]
		}
		*fd = msgError(*fd, f.Errors[fd.Name])
		if f.Errors[fd.Name] != "" {
			wrong = append(wrong, ds.Link{Label: fd.Label, Href: "#" + fd.ID})
		}
	}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = sentHidden(f.ETag, f.Key)
	}
	if f.AccountList.searched() {
		hidden = append(hidden, ds.Hidden{Name: FieldCompany, Value: f.Company})
	}
	form := ds.Form{ID: "mrp-plan-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Fields: fields}},
		Body:     ds.Group(mrpSuggestions(f.Materials), mrpAccountSuggestions(f.Accounts)),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.MrpPlanSave), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "mrp-plan-save"}},
			ds.Button{Label: ds.M(i18n.MrpBack), Href: f.Back})}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "mrp-plan-errors", Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
	}
	return form
}

// mrpAccountSuggestions are the plan's company's accounts the account
// field suggests (a change's), which show nothing by themselves.
func mrpAccountSuggestions(accounts []Option) templ.Component {
	if accounts == nil {
		return templ.NopComponent
	}
	list := ds.Suggestions{ID: "mrp-accounts"}
	for _, a := range accounts {
		list.Options = append(list.Options, ds.Option{Value: a.Value, Label: ds.Raw(a.Text)})
	}
	return list
}
