package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Movements is the material documents' list on the list template
// (ADR-0085): every goods movement of the companies the person may act
// in, the latest first, filtered by material, plant, movement type and
// reason, each linked to its page; the form of a movement is the page's
// primary action for a person who may post one.
func Movements(s Shell, l MovementList) templ.Component {
	return Screen(s, movementsPage(l))
}

// movementsPage fills the list.
func movementsPage(l MovementList) ds.ListPage {
	header := ds.PageHeader{Title: ds.M(i18n.MovementNav), Sub: ds.M(i18n.MovementLead)}
	if l.New != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MovementNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	p := ds.ListPage{Header: header, Filters: movementFilters(l.Filters)}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.MovementRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = movementsTable(l)
	}
	return p
}

// movementFilters are the list's filters, a plain GET form: the plant
// (not offered when the plants could not be listed), the material by its
// number, the movement type and the reason's code.
func movementFilters(f MovementFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: MovementsPath, Clear: MovementsPath}
	if f.Plants != nil {
		plants := append([]ds.Option{{Label: ds.M(i18n.MovementPlantAll)}}, options(f.Plants)...)
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "movement-plant", Name: FieldPlant, Label: ds.M(i18n.MovementPlant),
			Options: plants})
	}
	material := ds.Field{ID: "movement-material", Name: FieldMaterial, Label: ds.M(i18n.MovementMaterial), Help: ds.M(i18n.MovementMaterialHint),
		Value: f.Material, Code: true, Error: keyMsg(f.MaterialError), Attrs: templ.Attributes{"autocomplete": "off"}}
	bar.Fields = append(bar.Fields, materialFilter(material, f.Materials),
		ds.Field{Kind: ds.SelectField, ID: "movement-type", Name: MovementType, Label: ds.M(i18n.MovementType),
			Options: labelOptions(i18n.MovementTypeAll, f.Types)},
		filtered(ds.Field{ID: "movement-reason", Name: FieldMovementReason, Label: ds.M(i18n.MovementReason), Value: f.Reason, Code: true,
			Attrs: templ.Attributes{"autocomplete": "off"}}, f.Reasons.Filter(f.Reason, i18n.InvoicesStatusAll)))
	return bar
}

// movementsTable is a page of material documents. A document's text is
// a colleague's words: data.
func movementsTable(l MovementList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MovementListLabel),
		Columns: columns([]i18n.Key{i18n.MovementNumber, i18n.MovementType, i18n.MovementPosting, i18n.MovementCompany, i18n.MovementMaterial,
			i18n.MovementWhere, i18n.MovementQuantity, i18n.MovementStatus, i18n.MovementText}, i18n.MovementQuantity),
		Empty:      ds.Empty{Icon: "arrow-swap", Title: ds.M(i18n.MovementEmpty), Body: ds.M(i18n.MovementEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), movementKind(r.Movement, r.Reversal), ds.Date(r.Posting), code(r.Company), movementMaterial(r),
			code(r.Where), movementQuantity(r.Quantity), reversalTag(r.Reversed, false), movementText(r.Text),
		}})
	}
	return t
}

// movementKind is a document's movement type in words: a reversal
// stands out from the movement it undoes.
func movementKind(l Label, reversal bool) ds.Tag {
	if reversal {
		return labelTag(l, ds.Warning)
	}
	return labelTag(l, ds.Info)
}

// movementMaterial is a document's material by its number, or how many
// it moves.
func movementMaterial(r MovementRow) templ.Component {
	if r.Materials > 1 {
		return ds.M(i18n.MovementMaterials, r.Materials)
	}
	return code(r.Material)
}

// movementQuantity is a quantity with its unit, or the dash where the
// list shows none.
func movementQuantity(q *MovementQuantity) templ.Component {
	if q == nil {
		return none
	}
	return ds.Money(q.Value, q.Unit)
}

// movementText is a document's text, cut to two lines, or the dash.
func movementText(text string) templ.Component {
	if text == "" {
		return none
	}
	return ds.Excerpt(text)
}
