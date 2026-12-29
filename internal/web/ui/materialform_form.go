package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MaterialFormPage is the material's form as a page: a new material's, or
// a change of one (ADR-0085). A person who may not write materials, a
// material whose creation or change waits for approval and a person with
// no company to create one in get the page saying so in place of the
// form.
func MaterialFormPage(s Shell, f MaterialForm) templ.Component { return Screen(s, materialFormPage(f)) }

// materialFormPage fills the page: under the materials in the breadcrumb,
// a change under its material too, with what of it does not change as
// the header's facts.
func materialFormPage(f MaterialForm) templ.Component {
	title := i18n.MaterialFormNew
	if f.Edit {
		title = i18n.MaterialFormEdit
	}
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.MaterialNav), Href: MaterialsPath}}
	header := ds.PageHeader{Sub: ds.M(i18n.MaterialFormLead)}
	if f.Number != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: f.Back})
		header.Code, header.Facts = f.Number, materialFormFacts(f)
	}
	crumbs = append(crumbs, ds.Crumb{Label: ds.M(title)})
	header.Title, header.Breadcrumb = ds.M(title), crumbs
	switch {
	case f.Barred:
		return barredPage(header, i18n.MaterialFormBarredTitle, i18n.MaterialFormBarred)
	case f.Waiting:
		return ds.DocumentPage{Header: header, Notice: materialFormWaiting(f)}
	case !f.Edit && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: materialFormNotice(f), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.MaterialFormNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: materialFormNotice(f), Form: materialFormOf(f)}
}

// materialFormFacts are what of a material does not change: its type,
// its base unit, and whether it is managed in batches or by serial
// numbers.
func materialFormFacts(f MaterialForm) ds.Facts {
	return ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MaterialFormType), Value: MaterialFormTypeText(f.Type)},
		{Label: ds.M(i18n.MaterialFormBaseUnit), Value: ds.Code(f.BaseUnit)},
		{Label: ds.M(i18n.MaterialFormBatch), Value: materialFormYes(f.Batch)}, {Label: ds.M(i18n.MaterialFormSerial), Value: materialFormYes(f.Serial)}}}
}

// MaterialFormTypeText is a material type in the person's words, its
// code for one the form does not know.
func MaterialFormTypeText(value string) templ.Component {
	for _, t := range MaterialFormTypes {
		if t.Value == value {
			return ds.M(t.Label)
		}
	}
	return ds.Code(value)
}

// materialFormYes is yes or no in words.
func materialFormYes(yes bool) templ.Component {
	if yes {
		return ds.M(i18n.MaterialFormYes)
	}
	return ds.M(i18n.MaterialFormNo)
}

// materialFormWaiting says the material waits for approval, with the
// way to the change that waits when the material names it.
func materialFormWaiting(f MaterialForm) ds.Message {
	m := ds.Message{Tone: ds.Warning, ID: "materialform-waiting", Title: ds.M(i18n.MaterialFormWaitingTitle), Body: ds.M(i18n.MaterialFormWaiting)}
	if f.Change != "" {
		m.Items = []ds.Link{{Label: ds.M(i18n.MaterialFormWaitingLink, f.ChangeNumber), Href: MaterialChangePath(f.Change)}}
	}
	return m
}

// materialFormNotice is the API's refusal, above the form.
func materialFormNotice(f MaterialForm) templ.Component {
	if f.Refusal == nil {
		return ds.Group()
	}
	return RefusalMessage(*f.Refusal)
}

// MaterialFormView is the form alone, which htmx swaps in when a new
// material's company is chosen.
func MaterialFormView(f MaterialForm) templ.Component { return materialFormOf(f) }

// materialFormOf is the form: a real form posting the CSRF token, its
// own idempotency key, a change's ETag as If-Match and the company its
// plants were drawn for; its header and the base unit's measures, then
// the plants, the further descriptions and the alternative units. The
// save is the form's first button, so it is the one Enter presses.
func materialFormOf(f MaterialForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldMaterialFormPlantsOf, Value: f.PlantsOf}}
	if f.Edit {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	}
	body := []templ.Component{formSuggestions(materialFormUnits, f.UnitOptions)}
	if f.Changed {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "materialform-changed", Title: ds.M(i18n.EntryCompanyChangedTitle), Body: ds.M(i18n.MaterialFormChanged)})
	}
	if f.Similar != "" {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "materialform-similar", Title: ds.M(i18n.MaterialFormSimilarTitle), Body: ds.Data(f.Similar)})
	}
	body = append(body, materialFormPlants(f),
		materialFormLines("materialform-text-lines", i18n.MaterialFormTextsTitle, i18n.MaterialFormTextsHint, MaterialFormTextFields, FieldMaterialFormTextRemove, f.Texts,
			f.Picks),
		materialFormLines("materialform-unit-lines", i18n.MaterialFormUnitsTitle, i18n.MaterialFormUnitsHint, MaterialFormUnitFields, FieldMaterialFormUnitRemove, f.Units,
			f.Picks))
	return ds.Form{ID: "materialform", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.MaterialFormHeaderTitle), Fields: materialFormHeader(f)},
			{Title: ds.M(i18n.MaterialFormMeasuresTitle), Help: ds.M(i18n.MaterialFormMeasuresHint), Fields: materialFormMeasures(f)}},
		Body: ds.Group(body...), Actions: materialFormButtons(f)}
}

// materialFormHeader are the material's own fields: a new material's
// company, language, type, base unit and management in batches and by
// serial numbers besides what a change may change too, and, when the
// API found materials of the same description, the box that confirms it
// is another.
func materialFormHeader(f MaterialForm) []ds.Field {
	field := func(d ds.Field) ds.Field { return saidField(f.Values, f.Errors, d) }
	units := templ.Attributes{"list": materialFormUnits, "autocomplete": "off"}
	var fields []ds.Field
	if !f.Edit {
		fields = append(fields, field(ds.Field{Kind: ds.SelectField, ID: "materialform-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
			Help: ds.M(i18n.MaterialFormCompanyHint), Options: options(f.Companies), Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)),
				"hx-trigger": "change", "hx-target": "#materialform", "hx-swap": "outerHTML", "hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}))
	}
	fields = append(fields, field(ds.Field{ID: "materialform-description", Name: FieldMaterialFormDescription, Label: ds.M(i18n.MaterialFormDescription), Wide: true}))
	if !f.Edit {
		fields = append(fields,
			searchField(field(ds.Field{ID: "materialform-language", Name: FieldMaterialFormLanguage, Label: ds.M(i18n.MaterialFormLanguage),
				Help: ds.M(i18n.MaterialFormLanguageHint), Code: true, Optional: true}), f.Picks.Languages, i18n.MaterialFormLanguagePick),
			field(ds.Field{Kind: ds.SelectField, ID: "materialform-type", Name: FieldMaterialFormType, Label: ds.M(i18n.MaterialFormType),
				Help: ds.M(i18n.MaterialFormTypeHint), Options: materialFormTypeOptions(f.Values[FieldMaterialFormType])}),
			listedField(field(ds.Field{ID: "materialform-base-unit", Name: FieldMaterialFormBaseUnit, Label: ds.M(i18n.MaterialFormBaseUnit),
				Help: ds.M(i18n.MaterialFormBaseUnitHint), Code: true, Attrs: units}), f.Picks.Units.Choose(f.Values[FieldMaterialFormBaseUnit], false, "")))
	}
	fields = append(fields, picked(field(ds.Field{ID: "materialform-group", Name: FieldMaterialFormGroup, Label: ds.M(i18n.MaterialFormGroup),
		Help: ds.M(i18n.MaterialFormGroupHint), Code: true, Attrs: templ.Attributes{"autocomplete": "off"}}),
		f.Picks.Groups.Choose(f.Values[FieldMaterialFormGroup], false, "")))
	if !f.Edit {
		fields = append(fields, materialFormBox(f, FieldMaterialFormBatch, i18n.MaterialFormBatch, i18n.MaterialFormBatchHint),
			materialFormBox(f, FieldMaterialFormSerial, i18n.MaterialFormSerial, i18n.MaterialFormSerialHint))
	}
	fields = append(fields, field(ds.Field{Kind: ds.TextAreaField, ID: "materialform-reason", Name: FieldMaterialFormReason, Label: ds.M(i18n.MaterialFormReason),
		Optional: true, Wide: true}))
	if f.Confirm && !f.Edit {
		box := materialFormBox(f, FieldMaterialFormConfirm, i18n.MaterialFormConfirm, i18n.MaterialFormConfirmHint)
		box.Checked, box.Wide = f.Confirmed, true
		fields = append(fields, box)
	}
	return fields
}

// materialFormBox is a yes-or-no field of the form, ticked as it was
// sent.
func materialFormBox(f MaterialForm, name string, label, help i18n.Key) ds.Field {
	return ds.Field{Kind: ds.CheckboxField, ID: "materialform-" + name, Name: name, Label: ds.M(label), Help: ds.M(help), Checked: f.Values[name] == "true"}
}

// materialFormTypeOptions are the material types, the chosen one marked.
func materialFormTypeOptions(chosen string) []ds.Option {
	out := make([]ds.Option, 0, len(MaterialFormTypes))
	for _, t := range MaterialFormTypes {
		out = append(out, ds.Option{Value: t.Value, Label: ds.M(t.Label), Selected: t.Value == chosen})
	}
	return out
}

// materialFormMeasures are the base unit's dimensions, weights and GTIN,
// each optional; a unit's field suggests the units.
func materialFormMeasures(f MaterialForm) []ds.Field {
	fields := make([]ds.Field, 0, len(MaterialFormMeasures))
	for _, m := range MaterialFormMeasures {
		name := FieldMaterialFormBase + m.Name
		attrs := templ.Attributes{"autocomplete": "off"}
		switch {
		case m.Unit:
			attrs["list"] = materialFormUnits
		case m.Decimal:
			attrs["inputmode"] = "decimal"
		default:
			attrs["inputmode"] = "numeric"
		}
		field := saidField(f.Values, f.Errors, ds.Field{ID: "materialform-" + name, Name: name, Label: ds.M(m.Label), Code: !m.Decimal,
			Optional: true, Attrs: attrs})
		if m.Unit {
			field = listedField(field, f.Picks.Units.Choose(f.Values[name], true, ""))
		}
		fields = append(fields, field)
	}
	return fields
}

// materialFormPlants are the company's plants as a table of boxes, each
// plant's storage locations beside it; or why there are none to tick.
// What the API refused of the plants is said above them.
func materialFormPlants(f MaterialForm) templ.Component {
	var parts []templ.Component
	if f.PlantsSaid != nil {
		parts = append(parts, ds.Message{Tone: ds.Danger, ID: "materialform-plants-error", Body: formSaid(*f.PlantsSaid)})
	}
	switch {
	case f.PlantsUnread != "":
		parts = append(parts, ds.Message{Tone: ds.Warning, ID: "materialform-plants-unread", Title: ds.M(i18n.MaterialFormPlantsUnread), Body: ds.M(f.PlantsUnread)})
	case len(f.Plants) == 0:
		parts = append(parts, ds.Empty{Icon: "building", Title: ds.M(i18n.MaterialFormNoPlants)})
	default:
		parts = append(parts, ds.Note{Body: ds.M(i18n.MaterialFormPlantsHint), Muted: true}, materialFormPlantTable(f.Plants))
	}
	return ds.Card{Title: ds.M(i18n.MaterialFormPlantsTitle), Body: ds.Group(parts...)}
}

// materialFormPlantTable is a row a plant: its box, then a box for each
// of its storage locations, valued by the plant and the location.
func materialFormPlantTable(plants []MaterialFormPlant) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MaterialFormPlantsTitle), Density: "compact",
		Columns: []ds.Column{{Label: ds.M(i18n.MaterialFormPlant)}, {Label: ds.M(i18n.MaterialFormLocations)}}}
	for i, p := range plants {
		id := "materialform-plant-" + strconv.Itoa(i)
		var locations templ.Component = ds.M(i18n.MaterialFormNoLocation)
		if len(p.Locations) > 0 {
			boxes := make([]templ.Component, 0, len(p.Locations))
			for j, l := range p.Locations {
				boxes = append(boxes, ds.Check{ID: id + "-" + strconv.Itoa(j), Name: FieldMaterialFormLocation, Value: MaterialFormLocationValue(p.ID, l.Value),
					Label: ds.Raw(l.Text), Checked: l.Selected})
			}
			locations = ds.Group(boxes...)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Check{ID: id, Name: FieldMaterialFormPlant, Value: p.ID, Label: ds.Raw(p.Text),
			Checked: p.Chosen}, locations}})
	}
	return t
}

// materialFormLines are one of the form's lists of lines (the further
// descriptions, the alternative units): a table of inputs, a line a row,
// each with its errors, what the API refused of it, and its box to leave
// it out when the form is next sent.
func materialFormLines(id string, title, help i18n.Key, fields []MaterialFormField, remove string, lines []MaterialFormLine, picks MaterialFormPicks) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range fields {
		cols = append(cols, ds.Column{Label: ds.M(fd.Label), Numeric: fd.Decimal || fd.Whole})
	}
	out := ds.EditLines{ID: id, Title: ds.M(title), Help: ds.M(help), Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	for _, l := range lines {
		out.Lines = append(out.Lines, materialFormLine(fields, remove, l, picks))
	}
	return out
}

// materialFormLine is one line of a list. A unit's cell is a drop-down
// of the units (units), with "None" first, so a line left empty stays
// empty and is left out; a person who may not read the units types the
// code, with the suggestions the form holds. A language's cell searches
// the language tags.
func materialFormLine(fields []MaterialFormField, remove string, l MaterialFormLine, picks MaterialFormPicks) ds.EditLine {
	units := picks.Units
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for i, fd := range fields {
		attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
		var pick *ds.Pick
		switch {
		case fd.Unit && units.searched():
			attrs, pick = templ.Attributes{"translate": "no"}, units.Choose(l.Values[fd.Name], true, "")
		case fd.Unit:
			attrs["list"], pick = materialFormUnits, units.Choose(l.Values[fd.Name], true, "")
		case fd.Language:
			pick = picks.Languages.Search("")
		case fd.Decimal:
			attrs["inputmode"] = "decimal"
		case fd.Whole:
			attrs["inputmode"] = "numeric"
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, fd.Name), Name: fd.Name, Value: l.Values[fd.Name], Numeric: fd.Decimal || fd.Whole,
			Code: !fd.Decimal && !fd.Whole && !fd.Text, Error: keyMsg(l.Errors[fd.Name]), Attrs: attrs, Pick: pick})
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, remove), Name: remove, Value: strconv.Itoa(l.No), Check: true})
	for _, rf := range l.Refused {
		line.Notes = append(line.Notes, lineRefusedText(rf))
	}
	return line
}

// materialFormButtons are the form's buttons: the save, its one primary
// button (a new material's creation, a change's request); a line more of
// descriptions and of units while each list takes another; and the way
// back.
func materialFormButtons(f MaterialForm) templ.Component {
	save := i18n.MaterialFormCreate
	if f.Edit {
		save = i18n.MaterialFormRequest
	}
	buttons := []templ.Component{ds.Button{Label: ds.M(save), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "materialform-save"}}}
	if len(f.Texts) < MaxMaterialFormTexts {
		buttons = append(buttons, materialFormAdd("materialform-add-text", i18n.MaterialFormAddText, OpMaterialFormAddText))
	}
	if len(f.Units) < MaxMaterialFormUnits {
		buttons = append(buttons, materialFormAdd("materialform-add-unit", i18n.MaterialFormAddUnit, OpMaterialFormAddUnit))
	}
	return ds.Region{Row: true, Body: ds.Group(append(buttons, ds.Button{Label: ds.M(i18n.MaterialFormCancel), Kind: ds.Subtle, Href: f.Back})...)}
}

// materialFormAdd is a button that draws the form again with a line more
// of one of its lists, sending nothing to the API.
func materialFormAdd(id string, label i18n.Key, op string) ds.Button {
	return ds.Button{Label: ds.M(label), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: op, Attrs: templ.Attributes{"id": id}}
}
