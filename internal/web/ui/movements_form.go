package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MovementFormPage is the form that posts a goods movement as a page
// (ADR-0085): the movement types to choose from while the address names
// none, else the form of the type. A person who may not post movements
// gets the page saying so in place of either.
func MovementFormPage(s Shell, f MovementForm) templ.Component { return Screen(s, movementFormPage(f)) }

// The ids of the form's suggestion lists.
const (
	movementMaterials = "movement-materials"
	movementPlants    = "movement-plants"
	movementLocations = "movement-locations"
	movementCenters   = "movement-centers"
	movementUnits     = "movement-units"
)

// movementLineField is a field of the form's lines: its name, its
// column's label, the suggestions it offers and whether it is a
// quantity.
type movementLineField struct {
	name    string
	label   i18n.Key
	list    string
	numeric bool
}

// movementLineFields are the fields of each line, in their order.
var movementLineFields = []movementLineField{
	{FieldMovementMaterial, i18n.MovementMaterial, movementMaterials, false},
	{FieldMovementPlant, i18n.MovementPlant, movementPlants, false},
	{FieldMovementLocation, i18n.MovementLocation, movementLocations, false},
	{FieldMovementQuantity, i18n.MovementQuantity, "", true},
	{FieldMovementUnit, i18n.MovementUnit, movementUnits, false},
}

// movementFormPage fills the page: under the material documents in the
// breadcrumb, the movement type named in the header.
func movementFormPage(f MovementForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.MovementNew), Sub: ds.M(i18n.MovementFormLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MovementNav), Href: MovementsPath}, {Label: ds.M(i18n.MovementNew)}}}
	switch {
	case f.Barred:
		return barredPage(header, i18n.MovementBarredTitle, i18n.MovementBarred)
	case f.Type == "":
		return movementChooser(header, f)
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MovementType), Value: labelMsg(f.Kind)}}}
	header.Actions = ds.Button{Label: ds.M(i18n.MovementOtherType), Href: NewMovementPath}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: movementFormOf(f)}
}

// movementGroups are the movement types the form posts, by what they
// do: receipts, issues, transfers and transfers between stock types.
var movementGroups = []struct {
	title i18n.Key
	types []string
}{
	{i18n.MovementGroupReceipts, []string{"561", "501"}},
	{i18n.MovementGroupIssues, []string{"201", "551", "553", "555"}},
	{i18n.MovementGroupTransfers, []string{"311", "301"}},
	{i18n.MovementGroupStockTypes, []string{"321", "322", "343", "344", "349", "350"}},
}

// movementChooser offers the movement types, a card for each group, each
// type a link to its form; when the address named a type the form does
// not post, the page says so first.
func movementChooser(header ds.PageHeader, f MovementForm) ds.DocumentPage {
	byType := map[string]MovementChoice{}
	for _, c := range f.Choices {
		byType[c.Type] = c
	}
	var cards []templ.Component
	for _, g := range movementGroups {
		var list ds.List
		for _, t := range g.types {
			if c, ok := byType[t]; ok {
				list = append(list, ds.ListItem{Title: labelMsg(c.Label), Href: c.Path, End: ds.Glyph{Name: "chevron-right", Small: true, Flip: true}})
			}
		}
		cards = append(cards, ds.Card{Title: ds.M(g.title), Body: list})
	}
	p := ds.DocumentPage{Header: header, Body: ds.Group(cards...)}
	if f.Unknown {
		p.Notice = ds.Message{Tone: ds.Warning, ID: "movement-unknown", Title: ds.M(i18n.MovementUnknownTitle), Body: ds.M(i18n.MovementUnknown)}
	}
	return p
}

// movementFormOf is the form: a real form posting the CSRF token, its
// own idempotency key and the movement type; its header with what the
// type asks, the suggestions, then its lines. The post is the form's
// first button, so it is the one Enter presses in a field.
func movementFormOf(f MovementForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: MovementType, Value: f.Type}}
	lists := f.Lists
	body := ds.Group(formSuggestions(movementMaterials, lists.Materials), formSuggestions(movementPlants, lists.Plants),
		formSuggestions(movementLocations, lists.Locations), formSuggestions(movementCenters, lists.Centers), formSuggestions(movementUnits, lists.Units),
		movementFormLines(f))
	if f.Picks.On { // every list is a pick list: no suggestions are drawn
		body = ds.Group(movementFormLines(f))
	}
	return ds.Form{ID: "movement-form", Action: NewMovementFor(f.Type), CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.MovementHeaderTitle), Help: ds.M(i18n.MovementHeaderHint), Fields: movementHeaderFields(f)}},
		Body:     body, Actions: movementFormButtons(f)}
}

// movementHeaderFields are the movement's header: what the type asks
// (the cost center, where a transfer is received), the reason every item
// names, and the document's text. What the person typed is data, never
// translated.
func movementHeaderFields(f MovementForm) []ds.Field {
	asks, picks, v := MovementAsks(f.Type), f.Picks, f.Values
	var fields []ds.Field
	if picks.On {
		fields = append(fields, msgError(ds.Field{Kind: ds.SelectField, ID: movementCompanyID, Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)}, f.Errors[FieldCompany]))
	}
	if asks.Center {
		fields = append(fields, movementPicked(f, ds.Field{ID: "movement-center", Name: FieldMovementCenter, Label: ds.M(i18n.MovementCenter),
			Help: ds.M(i18n.MovementCenterHint), Code: true}, movementCenters, picks.Centers.Search(movementCompany)))
	}
	if asks.ToPlant {
		fields = append(fields, movementPicked(f, ds.Field{ID: "movement-to-plant", Name: FieldMovementToPlant, Label: ds.M(i18n.MovementToPlant),
			Help: ds.M(i18n.MovementToPlantHint), Code: true}, movementPlants, picks.Plants.Choose(v[FieldMovementToPlant], false, movementCompany)))
	}
	if asks.ToLocation {
		fields = append(fields, movementPicked(f, ds.Field{ID: "movement-to-location", Name: FieldMovementToLocation, Label: ds.M(i18n.MovementToLocation),
			Help: ds.M(i18n.MovementToLocationHint), Code: true}, movementLocations,
			picks.Locations.Choose(v[FieldMovementToLocation], false, movementCompany)))
	}
	return append(fields,
		movementPicked(f, ds.Field{ID: "movement-reason", Name: FieldMovementReason, Label: ds.M(i18n.MovementReason), Help: ds.M(i18n.MovementReasonHint),
			Code: true, Optional: true}, "", picks.Reasons.Choose(v[FieldMovementReason], true, "")),
		movementField(f, ds.Field{Kind: ds.TextAreaField, ID: "movement-text", Name: FieldMovementText, Label: ds.M(i18n.MovementText), Optional: true,
			Wide: true}))
}

// The form's company, of a form that picks: its field's id and the
// selector the company's lists are asked with.
const (
	movementCompanyID = "movement-company"
	movementCompany   = "#" + movementCompanyID
)

// movementPicked is a header's field of a code with its pick list: a
// drop-down, which says no more how a code is typed (picked), or the
// search of a long list; typed, by a person who may not read the list,
// it says so and suggests what the form holds under list ("" for none).
func movementPicked(f MovementForm, field ds.Field, list string, pick *ds.Pick) ds.Field {
	field.Attrs = templ.Attributes{"autocomplete": "off"}
	if list != "" && !f.Picks.On {
		field.Attrs["list"] = list
	}
	return picked(movementField(f, field), pick)
}

// movementLinePick is the pick list of a line's field that holds value:
// the material searched, the company's plants and storage locations and
// the units chosen, each with "None" first, so a line left empty stays
// empty and is left out; none for the quantity.
func movementLinePick(p MovementPicks, name, value string) *ds.Pick {
	switch name {
	case FieldMovementMaterial:
		return p.Materials.Search("")
	case FieldMovementPlant:
		return p.Plants.Choose(value, true, movementCompany)
	case FieldMovementLocation:
		return p.Locations.Choose(value, true, movementCompany)
	case FieldMovementUnit:
		return p.Units.Choose(value, true, "")
	}
	return nil
}

// movementField is a header's field with its value and its error, by
// its name, its value kept from translation.
func movementField(f MovementForm, field ds.Field) ds.Field {
	field.Value = f.Values[field.Name]
	field.Error = keyMsg(f.Errors[field.Name])
	if field.Attrs == nil {
		field.Attrs = templ.Attributes{}
	}
	field.Attrs["translate"] = "no"
	return field
}

// movementFormLines are the form's lines: a table of inputs, a line a
// row, each with its errors and its box to leave it out when the form is
// next sent.
func movementFormLines(f MovementForm) ds.EditLines {
	labels, numeric := []i18n.Key{i18n.LineNo}, []i18n.Key{}
	for _, fd := range movementLineFields {
		labels = append(labels, fd.label)
		if fd.numeric {
			numeric = append(numeric, fd.label)
		}
	}
	var rows []ds.EditLine
	for _, l := range f.Lines {
		rows = append(rows, movementFormLine(l, f.Picks))
	}
	return ds.EditLines{ID: "movement-lines", Title: ds.M(i18n.MovementLinesTitle), Help: ds.M(i18n.MovementLinesHint), Error: keyMsg(f.LinesError),
		Columns: columns(append(labels, i18n.EntryLineRemove), numeric...), Lines: rows}
}

// movementFormLine is one line of the form.
func movementFormLine(l MovementFormLine, picks MovementPicks) ds.EditLine {
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for i, fd := range movementLineFields {
		attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
		switch {
		case fd.list == "":
			attrs["inputmode"] = "decimal"
		case picks.On: // a pick list's own attributes say what it offers
			attrs = templ.Attributes{"translate": "no"}
		default:
			attrs["list"] = fd.list
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, fd.name), Name: fd.name, Value: l.Values[fd.name], Numeric: fd.numeric,
			Code: !fd.numeric, Error: keyMsg(l.Errors[fd.name]), Attrs: attrs, Pick: movementLinePick(picks, fd.name, l.Values[fd.name])})
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true})
	return line
}

// movementFormButtons are the form's buttons: the post, its one primary
// button, which leads to the document posted; the line's add while the
// form takes another; and the way back.
func movementFormButtons(f MovementForm) templ.Component {
	buttons := []templ.Component{ds.Button{Label: ds.M(i18n.MovementPost), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "movement-post"}}}
	if f.CanAdd() {
		buttons = append(buttons, addLineButton("movement-add"))
	}
	return ds.Region{Row: true, Body: ds.Group(append(buttons, ds.Button{Label: ds.M(i18n.MovementCancel), Kind: ds.Subtle, Href: MovementsPath})...)}
}
