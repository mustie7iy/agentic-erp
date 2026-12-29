package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// StockOverview is the stock by material, plant and storage location
// (ADR-0082 §7, SAP MMBE): each location's unrestricted stock beside
// its stock in quality inspection and blocked, in the material's base
// unit as the API counts it, filtered by plant, location, material,
// stock type and day. Nothing is summed across materials.
func StockOverview(s Shell, l StockList) templ.Component {
	return Screen(s, stockListPage(l))
}

// stockViews are the stock's three lists as tabs: by location, by
// batch and the serial numbers; current is the one shown.
func stockViews(current string) ds.Tabs {
	tabs := ds.Tabs{Label: ds.M(i18n.StockViews)}
	for _, v := range []struct {
		label i18n.Key
		path  string
	}{{i18n.StockViewLocations, StockPath}, {i18n.StockViewBatches, BatchStockPath}, {i18n.StockViewSerials, SerialNumbersPath}} {
		tabs.Items = append(tabs.Items, ds.Tab{Label: ds.M(v.label), Href: v.path, Current: v.path == current})
	}
	return tabs
}

// stockListPage fills the list.
func stockListPage(l StockList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.StockTitle), Sub: ds.M(i18n.StockLead), Tabs: stockViews(StockPath)},
		Filters: stockFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = stockInvalid()
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.Filters.MaterialError != "" || l.Filters.AsOfError != "":
	default:
		p.Table = stockTable(l)
	}
	return p
}

// stockInvalid says that a filter of the address is not valid.
func stockInvalid() ds.Message {
	return ds.Message{Tone: ds.Danger, ID: "stock-invalid", Title: ds.M(i18n.StockRefusedTitle), Body: ds.M(i18n.FilterInvalid)}
}

// stockWhereFields are the filters the three lists share: the plant,
// its storage locations once a plant is chosen, and the material's
// number; prefix names their ids.
func stockWhereFields(prefix string, f StockWhere) []ds.Field {
	var out []ds.Field
	if f.Plants != nil {
		out = append(out, ds.Field{Kind: ds.SelectField, ID: prefix + "-plant", Name: FieldPlant, Label: ds.M(i18n.StockPlant),
			Options: append([]ds.Option{{Label: ds.M(i18n.StockPlantAll)}}, options(f.Plants)...)})
	}
	if f.Locations != nil {
		out = append(out, ds.Field{Kind: ds.SelectField, ID: prefix + "-location", Name: FieldStockLocation, Label: ds.M(i18n.StockLocation),
			Options: append([]ds.Option{{Label: ds.M(i18n.StockLocationAll)}}, options(f.Locations)...)})
	}
	material := reportField(prefix+"-material", FieldMaterial, i18n.StockMaterial, i18n.StockMaterialHint, f.Material, f.MaterialError)
	material.Code = true
	return append(out, materialFilter(material, f.Materials))
}

// stockFilters are the overview's filters, a plain GET form.
func stockFilters(f StockFilters) ds.FilterBar {
	fields := stockWhereFields("stock", f.StockWhere)
	fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "stock-type", Name: FieldStockType, Label: ds.M(i18n.StockType),
		Options: labelOptions(i18n.StockTypeAll, f.Types)},
		reportDate("stock-as-of", FieldStockAsOf, i18n.StockAsOf, i18n.StockAsOfHint, f.AsOf, f.AsOfError))
	return ds.FilterBar{Action: StockPath, Clear: StockPath, Fields: fields}
}

// stockQuantityColumns are the three stock types' columns, numeric.
var stockQuantityColumns = []i18n.Key{i18n.GRStockUnrestricted, i18n.GRStockQuality, i18n.GRStockBlocked}

// stockQuantityCells are a location's stock by type, each with its unit.
func stockQuantityCells(q StockQuantities) []templ.Component {
	return []templ.Component{quantity(q.Unrestricted, q.Unit), quantity(q.Quality, q.Unit), quantity(q.Blocked, q.Unit)}
}

// stockPlace is a plant or a storage location: its name over its code.
func stockPlace(p StockPlace) ds.Party { return ds.Party{Name: p.Name, Number: p.Code} }

// stockTable is a page of the stock, in the order each location's stock
// was first moved; a row leads to its material and to its material
// documents at the plant.
func stockTable(l StockList) ds.Table {
	labels := append([]i18n.Key{i18n.StockMaterial, i18n.StockDescription, i18n.StockPlant, i18n.StockLocation, i18n.StockCompany}, stockQuantityColumns...)
	t := ds.Table{
		Caption:    ds.M(i18n.StockTitle),
		Columns:    append(columns(labels, stockQuantityColumns...), ds.Column{Label: ds.M(i18n.StockMovements), Hidden: true}),
		Empty:      ds.Empty{Icon: "box-multiple", Title: ds.M(i18n.StockEmpty), Body: ds.M(i18n.StockEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		cells := []templ.Component{ds.Code(r.Material), ds.Data(r.Description), stockPlace(r.Plant), stockPlace(r.Location), code(r.Company)}
		cells = append(cells, stockQuantityCells(r.Stock)...)
		var actions ds.Actions // none for a person the movements' list would refuse the material to
		if r.Movements != "" {
			actions = ds.Actions{{Label: ds.M(i18n.StockMovements), Href: r.Movements}}
		}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, actions)})
	}
	return t
}
