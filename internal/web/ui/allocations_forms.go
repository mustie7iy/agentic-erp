package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The ids of the cycle form's suggestion lists.
const (
	allocCentersList  = "alloc-centers"
	allocAccountsList = "alloc-accounts"
)

// allocBasisValues are the share bases a new cycle takes, fixed
// percentages, the API's default, first.
var allocBasisValues = []EnumValue{{Value: "fixed_percentages", Label: i18n.AllocBasisPercentages},
	{Value: "statistical_key_figure", Label: i18n.AllocBasisKeyFigure}, {Value: "fixed_amounts", Label: i18n.AllocBasisAmounts},
	{Value: "actual_values", Label: i18n.AllocBasisActuals}}

// allocLineField is a field of a form's lines: its name, its column's
// label, the suggestions it offers and whether it is a number.
type allocLineField struct {
	name    string
	label   i18n.Key
	list    string
	numeric bool
}

// AllocCycleFormPage is the form of a new allocation cycle
// (createAllocationCycle; ADR-0064 §5): the company first, then its code,
// name and kind, the assessment account an assessment posts on, the share
// basis with its key figure, the sender, the basis accounts a line an
// account and the receivers with their shares. A person who may not create cycles gets the
// page saying so in place of the form.
func AllocCycleFormPage(s Shell, f AllocCycleForm) templ.Component {
	return Screen(s, allocCycleFormPage(f))
}

// allocCycleFormPage fills the page, under the cycles in the breadcrumb.
func allocCycleFormPage(f AllocCycleForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.AllocCycleNew), Sub: ds.M(i18n.AllocCycleNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocCyclesTitle), Href: AllocationCyclesPath}, {Label: ds.M(i18n.AllocCycleNew)}}}
	switch {
	case f.Barred:
		return barredPage(header, i18n.AllocCycleBarredTitle, i18n.AllocCycleBarred)
	case f.NoCompany:
		return ds.DocumentPage{Header: header, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.AllocNoCompany), Body: ds.M(i18n.AllocNoCompanyHint)}}
	case f.Company == "":
		return ds.FormPage{Header: header, Form: allocCompanyChoice(NewAllocationCyclePath, "alloc-cycle-company", f.Companies)}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AllocCompany), Value: ds.Data(f.CompanyName)},
		{Label: ds.M(i18n.AllocCurrency), Value: code(f.Currency)}}}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: allocCycleFormOf(f)}
}

// allocCompanyChoice asks for the company first: a plain GET form, so the
// chosen company is an address.
func allocCompanyChoice(action, id string, companies []Option) ds.Form {
	return ds.Form{ID: id, Action: action, Get: true,
		Sections: []ds.Section{{Help: ds.M(i18n.AllocChooseHelp), Fields: []ds.Field{
			{Kind: ds.SelectField, ID: id + "-choice", Name: FieldCompany, Label: ds.M(i18n.AllocCompany), Required: true, Options: options(companies)}}}},
		Actions: ds.Button{Label: ds.M(i18n.AllocChooseSubmit), Kind: ds.Primary, Submit: true}}
}

// allocCycleFormOf is the form: a real form posting the CSRF token, its
// idempotency key and the company; its header, its suggestions and its
// lines: the basis accounts', then the receivers', each with its button
// for one more. Create is its first button, the one Enter presses.
func allocCycleFormOf(f AllocCycleForm) ds.Form {
	fields := allocCycleFields(f)
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	buttons := []templ.Component{ds.Button{Label: ds.M(i18n.AllocCycleCreate), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "alloc-cycle-create"}}}
	if f.CanAdd() {
		buttons = append(buttons, addLineButton("alloc-cycle-add"))
	}
	buttons = append(buttons, ds.Button{Label: ds.M(i18n.AllocBasisAccountAdd), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAddBasis,
		Attrs: templ.Attributes{"id": "alloc-cycle-add-basis"}}, ds.Button{Label: ds.M(i18n.AllocCancel), Kind: ds.Subtle, Href: AllocationCyclesPath})
	form := ds.Form{ID: "alloc-cycle-form", Action: NewAllocationCyclePath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}},
		Sections: []ds.Section{{Title: ds.M(i18n.AllocCycleSection), Help: ds.M(i18n.AllocCycleHelp), Fields: fields}},
		Body: ds.Group(allocSuggestions(allocCentersList, f.Centers, f.Picks.Centers), allocSuggestions(allocAccountsList, f.Accounts, f.Picks.Accounts),
			allocBasisLines(f), allocLines("alloc-receivers", i18n.AllocReceivers, ds.M(i18n.AllocReceiversHint, f.Currency), f.LinesError, allocReceiverFields, f.Lines, f.Picks)),
		Actions: ds.Region{Row: true, Body: ds.Group(buttons...)}}
	if len(wrong) > 0 || f.LinesError != "" || f.basisWrong() {
		form.Errors = &ds.Message{ID: "alloc-cycle-errors", Title: ds.M(i18n.AllocFormErrors), Items: wrong}
	}
	return form
}

// allocCycleFields are the header's fields.
func allocCycleFields(f AllocCycleForm) []ds.Field {
	codeAttrs := func(list string) templ.Attributes {
		a := templ.Attributes{"autocomplete": "off"}
		if list != "" {
			a["list"] = list
		}
		return a
	}
	keyFigures := append([]ds.Option{{Label: ds.M(i18n.AllocKeyFigureNone)}}, options(markChosen(f.KeyFigures, f.Values[FieldAllocKeyFigure]))...)
	return []ds.Field{
		{ID: "alloc-cycle-code", Name: FieldAllocCode, Label: ds.M(i18n.AllocCode), Help: ds.M(i18n.AllocCodeHint), Code: true, Required: true,
			Attrs: codeAttrs("")},
		{ID: "alloc-cycle-name", Name: FieldAllocName, Label: ds.M(i18n.AllocName), Required: true},
		{Kind: ds.SelectField, ID: "alloc-cycle-kind", Name: FieldAllocKind, Label: ds.M(i18n.AllocKind), Help: ds.M(i18n.AllocKindHint), Required: true,
			Options: allocKindOptions(f.Values[FieldAllocKind], false)},
		searchedIn(ds.Field{ID: "alloc-cycle-account", Name: FieldAllocAccount, Label: ds.M(i18n.AllocAccount), Help: ds.M(i18n.AllocAccountHint), Code: true,
			Optional: true, Attrs: codeAttrs(allocAccountsList)}, f.Picks.Accounts, "", f.Picks.Company),
		{Kind: ds.SelectField, ID: "alloc-cycle-basis", Name: FieldAllocBasis, Label: ds.M(i18n.AllocBasis), Help: ds.M(i18n.AllocBasisHint),
			Options: choices("", allocBasisValues, f.Values[FieldAllocBasis])},
		{Kind: ds.SelectField, ID: "alloc-cycle-key", Name: FieldAllocKeyFigure, Label: ds.M(i18n.AllocKeyFigure), Help: ds.M(i18n.AllocKeyFigureHint),
			Optional: true, Options: keyFigures},
		searchedIn(ds.Field{ID: "alloc-cycle-sender", Name: FieldAllocSender, Label: ds.M(i18n.AllocSender), Help: ds.M(i18n.AllocSenderHint), Code: true, Required: true,
			Attrs: codeAttrs(allocCentersList)}, f.Picks.Centers, "", f.Picks.Company),
	}
}

// markChosen are the options with the chosen one selected.
func markChosen(in []Option, chosen string) []Option {
	out := make([]Option, 0, len(in))
	for _, o := range in {
		o.Selected = o.Value == chosen
		out = append(out, o)
	}
	return out
}

// allocReceiverFields are a receiver's line: its cost center, its
// percentage and its amount in the company's currency.
var allocReceiverFields = []allocLineField{{FieldAllocReceiver, i18n.AllocReceiver, allocCentersList, false},
	{FieldAllocPercentage, i18n.AllocPercentage, "", true}, {FieldAllocAmount, i18n.AllocAmount, "", true}}

// allocLines are a form's lines: a table of inputs, a line a row, each with
// its errors and its box to leave it out when the form is next sent.
func allocLines(id string, title i18n.Key, help ds.Msg, err i18n.Key, fields []allocLineField, lines []AllocFormLine, picks AllocPicks) ds.EditLines {
	labels, numeric := []i18n.Key{i18n.LineNo}, []i18n.Key{}
	for _, fd := range fields {
		labels = append(labels, fd.label)
		if fd.numeric {
			numeric = append(numeric, fd.label)
		}
	}
	rows := make([]ds.EditLine, 0, len(lines))
	for _, l := range lines {
		rows = append(rows, allocLine(l, fields, picks))
	}
	return ds.EditLines{ID: id, Title: ds.M(title), Help: help, Error: keyMsg(err), Columns: columns(append(labels, i18n.EntryLineRemove), numeric...),
		Lines: rows}
}

// allocSuggestions are the codes a typed field suggests, drawn once for
// the form: none for a person who reads the kind's pick list, whose
// field searches it.
func allocSuggestions(id string, list []Option, l Lookup) templ.Component {
	if l.searched() {
		return templ.NopComponent
	}
	return formSuggestions(id, list)
}

// allocLine is one line of a form: its cost center searched in the
// company's pick list by a person who reads it, else typed with the
// form's suggestions as before.
func allocLine(l AllocFormLine, fields []allocLineField, picks AllocPicks) ds.EditLine {
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for i, fd := range fields {
		attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
		var pick *ds.Pick
		switch {
		case fd.list == "":
			attrs["inputmode"] = "decimal"
		case picks.Centers.searched():
			pick = searchIn(picks.Centers, picks.Company)
		default:
			attrs["list"], pick = fd.list, picks.Centers.Search("")
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		cell := ds.EditCell{ID: lineID(l.No, fd.name), Name: fd.name, Value: l.Values[fd.name], Numeric: fd.numeric, Code: !fd.numeric, Attrs: attrs,
			Pick: pick}
		if said, bad := l.Errors[fd.name]; bad {
			cell.Error = formSaid(said)
		}
		line.Cells = append(line.Cells, cell)
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true})
	return line
}

// AllocRunFormPage is the form that runs a cycle for a period
// (runAllocationCycle; SAP KSU5/KSV5): the cycle, its kind and sender, and
// the fiscal year and period, sent by a danger button that says what it
// posts. A person who may not run cycles gets the page saying so.
func AllocRunFormPage(s Shell, f AllocRunForm) templ.Component { return Screen(s, allocRunFormPage(f)) }

// allocRunFormPage fills the page, under the cycle in the breadcrumb.
func allocRunFormPage(f AllocRunForm) ds.DocumentPage {
	header := ds.PageHeader{Title: ds.M(i18n.AllocRunTitle), Code: f.Cycle, Sub: ds.Raw(f.Name),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AllocCyclesTitle), Href: AllocationCyclesPath}, {Label: ds.Raw(f.Cycle), Href: f.CyclePath},
			{Label: ds.M(i18n.AllocRunTitle)}}}
	if f.Barred {
		header.Code, header.Breadcrumb = "", ds.Breadcrumb{{Label: ds.M(i18n.AllocCyclesTitle), Href: AllocationCyclesPath}, {Label: ds.M(i18n.AllocRunTitle)}}
		return barredPage(header, i18n.AllocRunBarredTitle, i18n.AllocRunBarred)
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AllocKind), Value: labelMsg(f.Kind)}, {Label: ds.M(i18n.AllocSender), Value: code(f.Sender)}}}
	fields := allocPeriodFields("alloc-run", f.Values, f.Period)
	for i := range fields {
		fields[i] = saidField(f.Values, f.Errors, fields[i])
	}
	run := ds.ActionForm{ID: "alloc-run", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Help: ds.M(i18n.AllocRunHelp), Fields: fields,
		Submit: ds.Button{Label: ds.M(i18n.AllocRunButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "alloc-run-button"}}}
	return ds.DocumentPage{Header: header, Notice: orderEntryNotice(false, f.Refusal),
		Body: ds.Decisions{Label: ds.M(i18n.AllocRunTitle), Forms: []ds.ActionForm{run}}}
}

// allocPeriodFields are a form's fiscal year and period, each chosen from
// the company's (PeriodPicks), with the ids prefix names them by.
func allocPeriodFields(prefix string, values map[string]string, picks PeriodPicks) []ds.Field {
	return []ds.Field{
		picks.year(ds.Field{ID: prefix + "-year", Name: FieldYear, Label: ds.M(i18n.AllocYear), Required: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, values[FieldYear], ""),
		picks.period(ds.Field{ID: prefix + "-period", Name: FieldPeriod, Label: ds.M(i18n.AllocPeriod), Help: ds.M(i18n.AllocPeriodHint), Required: true,
			Attrs: templ.Attributes{"inputmode": "numeric"}}, values[FieldPeriod]),
	}
}
