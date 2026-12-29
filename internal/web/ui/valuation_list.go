package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Valuations is the materials' valuations (listMaterialValuations, SAP
// MBEW): a material's in every plant, or a plant's, each with its price
// control, its price per price unit, and the quantity and value of its
// stock as the API wrote them. Values are per company currency and never
// summed.
func Valuations(s Shell, l ValuationList) templ.Component { return Screen(s, valuationsPage(l)) }

// valuationsPage fills the list: the form of a new valuation is its
// primary action; a filter that is not valid, a material no number names
// or the API's refusal takes the table's place.
func valuationsPage(l ValuationList) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.ValuationTitle), Sub: ds.M(i18n.ValuationLead)}, Filters: valuationFilters(l)}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.ValuationNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.ValuationRefused), Body: ds.M(i18n.FilterInvalid)}
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.Unknown:
		p.Notice = ds.Message{Tone: ds.Warning, ID: "valuation-unknown", Title: ds.M(i18n.ValuationUnknownTitle),
			Body: ds.M(i18n.ValuationUnknown, l.Material)}
	case l.MaterialError == "":
		p.Table = valuationTable(l)
	}
	return p
}

// valuationFilters are the list's material, typed by its number, and its
// plant; the plants are offered only when they could be listed.
func valuationFilters(l ValuationList) ds.FilterBar {
	material := ds.Field{ID: "valuations-material", Name: FieldMaterial, Label: ds.M(i18n.ValuationMaterial), Help: ds.M(i18n.ValuationMaterialHint),
		Value: l.Material, Code: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}
	bar := ds.FilterBar{Action: ValuationsPath, Clear: ValuationsPath, Fields: []ds.Field{materialFilter(msgError(material, l.MaterialError), l.Materials)}}
	if l.Plants != nil {
		bar.Fields = append(bar.Fields, ds.Field{Kind: ds.SelectField, ID: "valuations-plant", Name: FieldPlant, Label: ds.M(i18n.ValuationPlant),
			Options: append([]ds.Option{{Label: ds.M(i18n.ValuationPlantAll)}}, options(l.Plants)...)})
	}
	return bar
}

// valuationTable is a page of valuations, each leading to its page.
func valuationTable(l ValuationList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ValuationCaption),
		Columns: columns([]i18n.Key{i18n.ValuationMaterial, i18n.ValuationDescription, i18n.ValuationPlant, i18n.ValuationCompany, i18n.ValuationClassLabel,
			i18n.ValuationControl, i18n.ValuationPriceLabel, i18n.ValuationPer, i18n.ValuationQuantity, i18n.ValuationValue},
			i18n.ValuationPriceLabel, i18n.ValuationPer, i18n.ValuationQuantity, i18n.ValuationValue),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.ValuationEmpty), Body: ds.M(i18n.ValuationEmptyHint)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{code(r.Material), ds.Data(r.Description), ds.Data(r.Plant), code(r.Company),
			code(r.Class), labelMsg(r.Control), money(r.Price), number(r.PriceUnit), ds.Money(r.Quantity, r.Unit), money(r.Value)}})
	}
	return t
}
