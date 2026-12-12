package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// MaterialHeader is a material as the top of its page shows it: its
// number, description, type, group, base unit, the company that numbered
// it and whether it is managed in batches or by serial number; its
// pending change by number and page ("" when none waits); the form that
// changes it ("" for a person who may not); the part shown and the parts
// the person may read.
type MaterialHeader struct {
	ID, Number, Description, Group, Unit, UnitName, Company string
	Type, Status                                            Label
	Batch, Serial                                           bool
	Pending, PendingPath, Edit                              string
	Tab                                                     string
	Stock, Valuation, Planning                              bool
}

// MaterialPlantRow is a plant the material is extended to: the plant and
// its company by code, its storage locations, the material's status
// there with what it blocks, its planned delivery time, whether receipts
// go into quality inspection, and the ways to its stock, its movements
// and the form that values it there ("" for a person who may not).
type MaterialPlantRow struct {
	Plant, Company, Locations, Status string
	StatusFrom                        *time.Time
	Blocks                            []Label
	DeliveryDays                      *int32
	Inspection                        bool
	Stock, Movements, Value           string
}

// MaterialText is a material's description in a language.
type MaterialText struct{ Language, Text string }

// MaterialMeasures are a unit's dimensions, weights and GTIN as the API
// gives them, each "" when unknown, with the unit of each kind.
type MaterialMeasures struct {
	Gtin, Gross, Net, WeightUnit, Volume, VolumeUnit string
	Length, Width, Height, DimensionUnit             string
}

// MaterialUnitRow is a unit of measure of the material: the base unit
// (Base) or an alternative one with its conversion, and its measures.
type MaterialUnitRow struct {
	Unit, Name             string
	Numerator, Denominator int32
	Base                   bool
	Measures               MaterialMeasures
}

// MaterialQuantity is a quantity with its unit, as the API gives it.
type MaterialQuantity struct{ Value, Unit string }

// MaterialStockRow is the material's stock at a storage location, by
// stock type, with the way to its movements there.
type MaterialStockRow struct {
	Plant, Location, Company          string
	Unrestricted, Inspection, Blocked MaterialQuantity
	Movements                         string
}

// MaterialValuationRow is the material's valuation at a plant: its
// class, price control and price per price unit, the quantity valued and
// its value, linked to its page.
type MaterialValuationRow struct {
	Path, Plant, Company, Class string
	Control                     Label
	Price, Value                Money
	PriceUnit                   int32
	Quantity                    MaterialQuantity
}

// MaterialPlanRow is the material's planning data at a plant: its MRP
// type, reorder point and lot size, linked to its page.
type MaterialPlanRow struct {
	Path, Plant, Company, MrpType, LotSize string
	Reorder                                MaterialQuantity
}

// MaterialChangeRow is a change of a material: its number linked to its
// page, its kind and status, the material (in the changes' list), who
// asked for it, its reason, when it was asked for and applied, and
// whether its material still waits to be confirmed no duplicate.
type MaterialChangeRow struct {
	Path, Number, Reason string
	Material             PartyName
	MaterialPath         string
	Kind, Status         Label
	By                   Name
	Created              time.Time
	Applied              *time.Time
	Unconfirmed          bool
}

// MaterialPage is one material: its header, the part shown (its plants
// and descriptions, its units, or a page of its stock, valuations,
// planning data or changes with the next page's way), and the API's
// refusal of the part's read in its place.
type MaterialPage struct {
	Header     MaterialHeader
	Plants     []MaterialPlantRow
	Texts      []MaterialText
	Units      []MaterialUnitRow
	Stock      []MaterialStockRow
	Valuations []MaterialValuationRow
	Plans      []MaterialPlanRow
	Changes    []MaterialChangeRow
	More       string
	Done       i18n.Key
	Refusal    *Refusal
}

// MaterialDocument is one material on the document template (ADR-0085):
// its number, status and key facts in the header with its parts as tabs,
// its waiting change as a notice (else that it was just saved), and the
// part chosen.
func MaterialDocument(s Shell, mp MaterialPage) templ.Component {
	return Screen(s, materialDocument(mp))
}

// materialDocument fills the document.
func materialDocument(mp MaterialPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: materialHeader(mp.Header)}
	switch h := mp.Header; {
	case h.Pending != "": // a change waiting outweighs a save's notice
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.MaterialPendingTitle, h.Pending), Body: ds.M(i18n.MaterialPendingBody),
			Actions: ds.Link{Label: ds.M(i18n.MaterialPendingOpen), Href: h.PendingPath}}
	case mp.Done != "":
		p.Notice = ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(mp.Done)}
	}
	if mp.Refusal != nil {
		p.Body = RefusalMessage(*mp.Refusal)
		return p
	}
	switch mp.Header.Tab {
	case MaterialTabUnits:
		p.Body = ds.Card{Title: ds.M(i18n.MaterialUnitsTitle), Body: materialUnits(mp.Units)}
	case MaterialTabStock:
		p.Body = ds.Card{Title: ds.M(i18n.MaterialStockTitle), Body: materialStock(mp)}
	case MaterialTabValuation:
		p.Body = ds.Card{Title: ds.M(i18n.MaterialValuationTitle), Body: materialValuations(mp)}
	case MaterialTabPlanning:
		p.Body = ds.Card{Title: ds.M(i18n.MaterialPlanningTitle), Body: materialPlans(mp)}
	case MaterialTabChanges:
		p.Body = ds.Card{Title: ds.M(i18n.MaterialChangesTitle), Body: materialChanges(mp.Changes, mp.More, false)}
	default:
		p.Body = ds.Group(ds.Card{Title: ds.M(i18n.MaterialPlantsTitle), Body: materialPlants(mp.Plants)},
			ds.Card{Title: ds.M(i18n.MaterialTextsTitle), Body: materialTexts(mp.Texts)})
	}
	return p
}

// materialCrumbs is where a material's pages are: under the list.
func materialCrumbs(page ds.Msg) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.MaterialTitle), Href: MaterialsPath}, {Label: page}}
}

// materialHeader is the material's header: its number and status, its
// key facts, the form that changes it and its parts as tabs.
func materialHeader(h MaterialHeader) ds.PageHeader {
	unit := templ.Component(ds.Code(h.Unit))
	if h.UnitName != "" {
		unit = ds.Group(ds.Code(h.Unit), ds.Value(" "), ds.Data(h.UnitName))
	}
	header := ds.PageHeader{Breadcrumb: materialCrumbs(ds.Raw(h.Number)), Title: ds.M(i18n.MaterialOne), Code: h.Number,
		Status: labelTag(h.Status, materialTones[h.Status.Key]), Tabs: materialTabs(h),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.MaterialDescription), Value: ds.Data(h.Description)},
			{Label: ds.M(i18n.MaterialType), Value: labelMsg(h.Type)}, {Label: ds.M(i18n.MaterialGroup), Value: code(h.Group)},
			{Label: ds.M(i18n.MaterialBaseUnit), Value: unit}, {Label: ds.M(i18n.MaterialCompany), Value: code(h.Company)},
			{Label: ds.M(i18n.MaterialBatch), Value: yesNo(h.Batch)}, {Label: ds.M(i18n.MaterialSerial), Value: yesNo(h.Serial)}}}}
	if h.Edit != "" {
		header.Actions = ds.Button{Label: ds.M(i18n.MaterialFormEdit), Href: h.Edit, Icon: "edit"}
	}
	return header
}

// materialTabs are the material's parts, each a link: those whose read
// the person may not make are not offered.
func materialTabs(h MaterialHeader) ds.Tabs {
	tabs := ds.Tabs{Label: ds.M(i18n.MaterialTabsLabel)}
	for _, t := range []struct {
		tab   string
		label i18n.Key
		shown bool
	}{{"", i18n.MaterialTabPlants, true}, {MaterialTabUnits, i18n.MaterialTabUnits, true}, {MaterialTabStock, i18n.MaterialTabStock, h.Stock},
		{MaterialTabValuation, i18n.MaterialTabValuation, h.Valuation}, {MaterialTabPlanning, i18n.MaterialTabPlanning, h.Planning},
		{MaterialTabChanges, i18n.MaterialTabChanges, true}} {
		if t.shown {
			tabs.Items = append(tabs.Items, ds.Tab{Label: ds.M(t.label), Href: MaterialTabPath(h.ID, t.tab), Current: h.Tab == t.tab})
		}
	}
	return tabs
}

// materialPlants are the plants the material is extended to in the
// companies the person may act in, each with its ways on set apart.
func materialPlants(rows []MaterialPlantRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialPlantsTitle),
		Columns: append(columns([]i18n.Key{i18n.MaterialPlant, i18n.MaterialCompany, i18n.MaterialLocations, i18n.MaterialPlantStatus,
			i18n.MaterialDeliveryDays, i18n.MaterialInspection}, i18n.MaterialDeliveryDays), ds.Column{Label: ds.M(i18n.DSActions), Hidden: true}),
		Empty:   ds.Empty{Icon: "building-factory", Title: ds.M(i18n.MaterialPlantsNone), Body: ds.M(i18n.MaterialPlantsNoneHint)},
		Density: "compact",
	}
	for _, r := range rows {
		days := templ.Component(none)
		if r.DeliveryDays != nil {
			days = number(*r.DeliveryDays)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(r.Plant), code(r.Company), dataOrNone(r.Locations), plantStatus(r), days,
			yesNo(r.Inspection), plantActions(r)}})
	}
	return t
}

// plantStatus is the material's status at a plant: its code and
// description, the day it is in force from, and what it blocks; the dash
// for none.
func plantStatus(r MaterialPlantRow) templ.Component {
	if r.Status == "" {
		return none
	}
	parts := []templ.Component{ds.Data(r.Status)}
	if r.StatusFrom != nil {
		parts = append(parts, ds.Value(" "), ds.M(i18n.MaterialStatusFrom), ds.Value(" "), ds.Date(*r.StatusFrom))
	}
	for _, b := range r.Blocks {
		parts = append(parts, ds.Value(" "), ds.Tag{Label: labelMsg(b), Tone: ds.Warning, Small: true})
	}
	return ds.Group(parts...)
}

// plantActions are a plant's ways on: the material's stock there, its
// movements and the form that values it; the dash for none.
func plantActions(r MaterialPlantRow) templ.Component {
	var links ds.Actions
	for _, l := range []struct {
		path string
		text i18n.Key
	}{{r.Stock, i18n.MaterialStockOpen}, {r.Movements, i18n.MaterialMovementsOpen}, {r.Value, i18n.ValuationNew}} {
		if l.path != "" {
			links = append(links, ds.Link{Label: ds.M(l.text), Href: l.path})
		}
	}
	if links == nil {
		return none
	}
	return links
}

// materialTexts are the material's descriptions, its default one first.
func materialTexts(texts []MaterialText) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.MaterialTextsTitle), Columns: columns([]i18n.Key{i18n.MaterialLanguage, i18n.MaterialDescription}),
		Density: "compact"}
	for _, x := range texts {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(x.Language), ds.Data(x.Text)}})
	}
	return t
}

// materialUnits are the material's base unit and its alternative units,
// each with its conversion and measures. A column empty on every row is
// left out by the table.
func materialUnits(rows []MaterialUnitRow) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialUnitsTitle),
		Columns: columns([]i18n.Key{i18n.MaterialUnit, i18n.MaterialConversion, i18n.MaterialGtin, i18n.MaterialGross, i18n.MaterialNet,
			i18n.MaterialVolume, i18n.MaterialDimensions}, i18n.MaterialGross, i18n.MaterialNet, i18n.MaterialVolume),
		Density: "compact",
	}
	for _, u := range rows {
		unit := templ.Component(ds.Code(u.Unit))
		if u.Name != "" {
			unit = ds.Group(ds.Code(u.Unit), ds.Value(" "), ds.Data(u.Name))
		}
		conversion := templ.Component(ds.Tag{Label: ds.M(i18n.MaterialBaseUnit), Small: true})
		if !u.Base {
			conversion = ds.M(i18n.MaterialConversionOf, u.Numerator, u.Denominator)
		}
		m := u.Measures
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{unit, conversion, code(m.Gtin), quantity(m.Gross, m.WeightUnit),
			quantity(m.Net, m.WeightUnit), quantity(m.Volume, m.VolumeUnit), dimensions(m)}})
	}
	return t
}

// dimensions are a unit's length, width and height in their unit as the
// API gives them; the dash where it gives none.
func dimensions(m MaterialMeasures) templ.Component {
	if m.Length == "" && m.Width == "" && m.Height == "" {
		return none
	}
	return ds.M(i18n.MaterialDimensionsOf, orDash(m.Length), orDash(m.Width), orDash(m.Height), m.DimensionUnit)
}

// orDash is a value, or the dash where the API gives none.
func orDash(v string) string {
	if v == "" {
		return "–"
	}
	return v
}

// materialStock is a page of the material's stock by storage location
// and stock type, each in the base unit; the API's refusal in its place.
func materialStock(mp MaterialPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialStockTitle),
		Columns: append(columns([]i18n.Key{i18n.MaterialPlant, i18n.MaterialLocation, i18n.MaterialCompany, i18n.MaterialUnrestricted,
			i18n.MaterialQualityInspection, i18n.MaterialBlocked}, i18n.MaterialUnrestricted, i18n.MaterialQualityInspection, i18n.MaterialBlocked),
			ds.Column{Label: ds.M(i18n.DSActions), Hidden: true}),
		Empty:      ds.Empty{Icon: "box", Title: ds.M(i18n.MaterialStockNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: mp.More},
	}
	for _, r := range mp.Stock {
		moves := templ.Component(none)
		if r.Movements != "" {
			moves = ds.Actions{{Label: ds.M(i18n.MaterialMovementsOpen), Href: r.Movements}}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Data(r.Plant), ds.Data(r.Location), code(r.Company),
			quantity(r.Unrestricted.Value, r.Unrestricted.Unit), quantity(r.Inspection.Value, r.Inspection.Unit), quantity(r.Blocked.Value, r.Blocked.Unit),
			moves}})
	}
	return t
}

// materialValuations are a page of the material's valuations, one a
// plant, each linked to its page.
func materialValuations(mp MaterialPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialValuationTitle),
		Columns: columns([]i18n.Key{i18n.MaterialPlant, i18n.MaterialCompany, i18n.MaterialClass, i18n.MaterialControl, i18n.MaterialPrice,
			i18n.MaterialPriceUnit, i18n.MaterialValued, i18n.MaterialValue}, i18n.MaterialPrice, i18n.MaterialPriceUnit, i18n.MaterialValued,
			i18n.MaterialValue),
		Empty:      ds.Empty{Icon: "money", Title: ds.M(i18n.MaterialValuationNone), Body: ds.M(i18n.MaterialValuationNoneHint)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: mp.More},
	}
	for _, v := range mp.Valuations {
		t.Rows = append(t.Rows, ds.Row{Href: v.Path, Cells: []templ.Component{ds.Data(v.Plant), code(v.Company), code(v.Class), labelMsg(v.Control),
			money(v.Price), number(v.PriceUnit), quantity(v.Quantity.Value, v.Quantity.Unit), money(v.Value)}})
	}
	return t
}

// materialPlans are a page of the material's planning data, one a plant,
// each linked to its page.
func materialPlans(mp MaterialPage) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.MaterialPlanningTitle),
		Columns: columns([]i18n.Key{i18n.MaterialPlant, i18n.MaterialCompany, i18n.MaterialMrpType, i18n.MaterialReorder, i18n.MaterialLotSize},
			i18n.MaterialReorder),
		Empty:      ds.Empty{Icon: "data-line", Title: ds.M(i18n.MaterialPlanningNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: mp.More},
	}
	for _, v := range mp.Plans {
		t.Rows = append(t.Rows, ds.Row{Href: v.Path, Cells: []templ.Component{ds.Data(v.Plant), code(v.Company), code(v.MrpType),
			quantity(v.Reorder.Value, v.Reorder.Unit), code(v.LotSize)}})
	}
	return t
}
