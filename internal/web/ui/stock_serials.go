package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The serial numbers and a serial number's page with its history
// (ADR-0082 As built S2g): read only, as the API gives them.

// SerialFilters are the serial numbers' filters: the shared ones, the
// serial number as typed with what is wrong with it, and where it is
// (StockInStock, StockInTransit, StockInNone; "" anywhere).
type SerialFilters struct {
	StockWhere
	Serial      string
	SerialError i18n.Key
	Where       string
}

// SerialList is a page of serial numbers: the filters, the rows, the
// next page's path, and a filter that is not valid or the API's refusal
// in the rows' place.
type SerialList struct {
	Filters SerialFilters
	Rows    []SerialRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// SerialRow is a serial number: its page, its material with its page
// ("" for a person who may not read materials), where it is
// (StockInStock, StockInTransit or StockInNone) and at which location
// when in stock, the company that last moved it, and when.
type SerialRow struct {
	Number, Path                 string
	Material, Description, Owner string
	Where                        string
	Plant, Location              StockPlace
	Company                      string
	Moved                        time.Time
}

// SerialPage is a serial number's page: what the API says of it, and
// its goods movements in the person's companies in the order they were
// posted.
type SerialPage struct {
	SerialRow
	Created time.Time
	History []SerialMove
}

// SerialMove is a goods movement of a serial number: its material
// document (its page, "" for a person who may not read it), the line,
// the movement type with its name, the posting date, whether it
// received or issued the unit, whether in transit, where, and who posted
// it.
type SerialMove struct {
	Document, Path, Type, TypeName string
	Year, Line                     int32
	Posted                         time.Time
	Direction                      Label
	Transit                        bool
	Plant, Location, By            string
}

// SerialNumbers is the serial numbers' list, filtered by material,
// number, plant, location and where they are.
func SerialNumbers(s Shell, l SerialList) templ.Component {
	return Screen(s, serialListPage(l))
}

// serialListPage fills the list.
func serialListPage(l SerialList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.StockSerialTitle), Sub: ds.M(i18n.StockSerialLead), Tabs: stockViews(SerialNumbersPath)},
		Filters: serialFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = stockInvalid()
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.Filters.MaterialError != "" || l.Filters.SerialError != "":
	default:
		p.Table = serialTable(l)
	}
	return p
}

// serialWheres are where a serial number is, as the filter and the
// tags name it.
var serialWheres = []EnumValue{{StockInStock, i18n.StockSerialInStock}, {StockInTransit, i18n.StockSerialInTransit},
	{StockInNone, i18n.StockSerialInNone}}

// serialFilters are the serial numbers' filters, a plain GET form.
func serialFilters(f SerialFilters) ds.FilterBar {
	fields := stockWhereFields("serials", f.StockWhere)
	serial := reportField("serials-number", FieldStockSerial, i18n.StockSerialNumber, i18n.StockSerialNumberHint, f.Serial, f.SerialError)
	serial.Code = true
	fields = append(fields, serial, ds.Field{Kind: ds.SelectField, ID: "serials-where", Name: FieldStockWhere, Label: ds.M(i18n.StockSerialWhere),
		Options: choices(i18n.StockSerialAnywhere, serialWheres, f.Where)})
	return ds.FilterBar{Action: SerialNumbersPath, Clear: SerialNumbersPath, Fields: fields}
}

// serialTag says where a serial number is, in words.
func serialTag(where string) ds.Tag {
	switch where {
	case StockInStock:
		return ds.Tag{Label: ds.M(i18n.StockSerialInStock), Tone: ds.Success}
	case StockInTransit:
		return ds.Tag{Label: ds.M(i18n.StockSerialInTransit), Tone: ds.Info}
	default:
		return ds.Tag{Label: ds.M(i18n.StockSerialInNone), Tone: ds.Neutral}
	}
}

// serialTable is a page of serial numbers, in the order they were first
// received; a row leads to its serial number.
func serialTable(l SerialList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.StockSerialTitle),
		Columns: columns([]i18n.Key{i18n.StockSerialNumber, i18n.StockMaterial, i18n.StockDescription, i18n.StockSerialWhere, i18n.StockPlant,
			i18n.StockLocation, i18n.StockCompany, i18n.StockSerialMoved}),
		Empty:      ds.Empty{Icon: "barcode-scanner", Title: ds.M(i18n.StockSerialEmpty), Body: ds.M(i18n.StockSerialEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), codeLink(r.Material, r.Owner), ds.Data(r.Description),
			serialTag(r.Where), stockPlace(r.Plant), stockPlace(r.Location), code(r.Company), ds.Date(r.Moved)}})
	}
	return t
}

// SerialNumber is a serial number's page: its material, where it is
// now, and every goods movement that moved it.
func SerialNumber(s Shell, sp SerialPage) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.StockSerialTitle), Href: SerialNumbersPath}, {Label: ds.M(i18n.StockSerialPageTitle)}},
			Title:      ds.M(i18n.StockSerialPageTitle), Code: sp.Number, Status: serialTag(sp.Where), Sub: ds.Raw(sp.Description),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.StockMaterial), Value: codeLink(sp.Material, sp.Owner)},
				{Label: ds.M(i18n.StockPlant), Value: stockPlace(sp.Plant)}, {Label: ds.M(i18n.StockLocation), Value: stockPlace(sp.Location)},
				{Label: ds.M(i18n.StockCompany), Value: code(sp.Company)}, {Label: ds.M(i18n.StockSerialReceived), Value: ds.DateTime(sp.Created)},
				{Label: ds.M(i18n.StockSerialMoved), Value: ds.DateTime(sp.Moved)}}},
		},
		Body: ds.Card{Title: ds.M(i18n.StockSerialHistory), Body: serialHistory(sp.History)},
	})
}

// serialDirection is whether a movement received or issued the unit, in
// words; one the catalog does not name as the API writes it.
func serialDirection(l Label) ds.Tag {
	tones := map[i18n.Key]string{i18n.StockSerialDirReceived: ds.Success}
	if tone, known := tones[l.Key]; known {
		return labelTag(l, tone)
	}
	return labelTag(l, ds.Neutral)
}

// serialTransit marks a movement in transit, and nothing else.
func serialTransit(transit bool) templ.Component {
	if !transit {
		return none
	}
	return ds.Tag{Label: ds.M(i18n.StockSerialInTransit), Tone: ds.Info}
}

// serialHistory is the serial number's goods movements, a row each,
// each leading to its material document.
func serialHistory(moves []SerialMove) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.StockSerialHistory),
		Columns: columns([]i18n.Key{i18n.StockSerialDocument, i18n.StockSerialYear, i18n.StockSerialLine, i18n.StockSerialPosted, i18n.StockSerialType,
			i18n.StockSerialDirection, i18n.StockSerialTransit, i18n.StockPlant, i18n.StockLocation, i18n.StockSerialBy}, i18n.StockSerialLine),
		Empty:   ds.Empty{Icon: "history", Title: ds.M(i18n.StockSerialNoHistory), Body: ds.M(i18n.StockSerialNoHistoryBody)},
		Density: "compact",
	}
	for _, mv := range moves {
		t.Rows = append(t.Rows, ds.Row{Href: mv.Path, Cells: []templ.Component{ds.Code(mv.Document), number(mv.Year), number(mv.Line), ds.Date(mv.Posted),
			ds.Group(ds.Code(mv.Type), ds.Value(" "), ds.Data(mv.TypeName)), serialDirection(mv.Direction), serialTransit(mv.Transit), code(mv.Plant),
			code(mv.Location), party(mv.By)}})
	}
	return t
}
