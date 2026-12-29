package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The suppliers' delivery performance for a material at a plant (lane
// spend; ADR-0082 As built S2l1): every figure is the API's, measured
// from posted orders and receipts at the read, its totals included.

// DeliveryHistories are what a supplier's history in the window is, in
// the catalog's words; another is shown as the API writes it.
var DeliveryHistories = map[string]i18n.Key{"measured": i18n.SpendHistoryMeasured, "thin": i18n.SpendHistoryThin}

// deliveryMaterials is the id of the list the material's field suggests
// from.
const deliveryMaterials = "delivery-materials"

// DeliveryFilters are the page's filters as chosen: the plant, the
// material by its number as typed, with the plant's first materials
// suggested, and the window of posting dates (the API's default when
// none is given).
type DeliveryFilters struct {
	Plants                            []Option // nil: the plants could not be listed
	Materials                         []Option // the plant's first materials by number: suggestions of a field that stays typed
	MaterialList                      Lookup   // the materials' pick list (ADR-0087), searched as the person types
	Material, From, To                string
	MaterialError, FromError, ToError i18n.Key
}

// DeliveryPage is the delivery performance's page: the filters, and the
// performance or why there is none: Hint says what to choose or what
// could not be listed, Invalid that the address names a plant that is
// none, Refusal what the API refused.
type DeliveryPage struct {
	Filters     DeliveryFilters
	Hint        i18n.Key
	Invalid     bool
	Refusal     *Refusal
	Performance *DeliveryPerformance
}

// DeliveryPerformance is how the suppliers delivered the material to the
// plant in the window, as the API measured it.
type DeliveryPerformance struct {
	PlantCode, PlantName          string
	Material, MaterialDescription string
	From, To                      time.Time
	MinReceipts                   int32
	Rows                          []DeliveryRow
	Totals                        DeliveryTotals
}

// DeliveryRow is one supplier's deliveries; a figure the API leaves out
// (no receipt's item has a delivery date) is nil. Path is the supplier's
// page, "" for a person who may not read suppliers.
type DeliveryRow struct {
	Path, Number, Name      string
	Receipts, Dated, OnTime int32
	Percent, Planned        *int32
	Observed                int32
	Last                    time.Time
	History                 Label
}

// DeliveryTotals are every row summed by the API.
type DeliveryTotals struct {
	Receipts, Dated, OnTime    int32
	Percent, Planned, Observed *int32
}

// Delivery is the suppliers' delivery performance for a
// material at a plant: a row per supplier that delivered it in the
// window, and the API's totals.
func Delivery(s Shell, dp DeliveryPage) templ.Component { return Screen(s, deliveryPage(dp)) }

// deliveryPage fills the list.
func deliveryPage(dp DeliveryPage) ds.ListPage {
	p := ds.ListPage{Header: ds.PageHeader{Title: ds.M(i18n.SpendDeliveryTitle), Sub: ds.M(i18n.SpendDeliveryLead)}, Notice: deliveryNotice(dp),
		Filters: deliveryFilters(dp.Filters)}
	if dp.Performance == nil {
		return p
	}
	perf := *dp.Performance
	p.Header.Facts = ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.SpendDeliveryPlant), Value: ds.Group(ds.Code(perf.PlantCode), ds.Value(" "), ds.Data(perf.PlantName))},
		{Label: ds.M(i18n.SpendDeliveryMaterial), Value: ds.Group(ds.Code(perf.Material), ds.Value(" "), ds.Data(perf.MaterialDescription))},
		{Label: ds.M(i18n.SpendDeliveryFrom), Value: ds.Date(perf.From)}, {Label: ds.M(i18n.SpendDeliveryTo), Value: ds.Date(perf.To)},
		{Label: ds.M(i18n.SpendDeliveryMinReceipts), Value: number(perf.MinReceipts)}}}
	p.Notice = ds.Group(p.Notice, deliveryLeadTimes(perf))
	p.Table = deliveryTable(perf)
	return p
}

// deliveryBullets is the most suppliers the lead times' chart draws: a
// hundred went over a page's 100 KB; every supplier stays in the table.
const deliveryBullets = 20

// deliveryLeadTimes are the suppliers' observed lead times against the
// planned ones as a bullet chart (PO 11 Dec 2026, the design system's
// complex charts): a bar per supplier in the API's order for the
// observed days, the first deliveryBullets of them as the sub-title then
// says, the planned days a mark across it, so a supplier slower than
// planned shows at a glance; one without a dated receipt has no planned
// lead time and its bar stands alone. Whole days, as the API gives them.
func deliveryLeadTimes(perf DeliveryPerformance) ds.Bullet {
	c := ds.Bullet{Title: ds.M(i18n.SpendDeliveryChart), Sub: ds.M(i18n.SpendDeliveryChartSub), Category: ds.M(i18n.SpendVendor),
		Series: ds.M(i18n.SpendDeliveryObserved), Target: ds.M(i18n.SpendDeliveryPlanned), Span: 12}
	rows := perf.Rows
	if len(rows) > deliveryBullets {
		rows, c.Sub = rows[:deliveryBullets], ds.M(i18n.SpendDeliveryChartCut, deliveryBullets)
	}
	for _, r := range rows {
		row := ds.BulletRow{Label: r.Number + " " + r.Name, Value: int64(r.Observed), NoTarget: r.Planned == nil}
		if r.Planned != nil {
			row.Target = int64(*r.Planned)
		}
		c.Rows = append(c.Rows, row)
	}
	return c
}

// deliveryNotice is the material's suggestions, which show nothing by
// themselves, then what stands in the performance's place, if anything
// does.
func deliveryNotice(dp DeliveryPage) templ.Component {
	list := ds.Suggestions{ID: deliveryMaterials}
	for _, m := range dp.Filters.Materials {
		list.Options = append(list.Options, ds.Option{Value: m.Value, Label: ds.Raw(m.Text)})
	}
	switch {
	case dp.Invalid:
		return ds.Group(list, reportInvalid())
	case dp.Refusal != nil:
		return ds.Group(list, RefusalMessage(*dp.Refusal))
	case dp.Hint != "":
		return ds.Group(list, ds.Message{ID: "delivery-hint", Title: ds.M(dp.Hint)})
	}
	return list
}

// deliveryFilters are the filters, a plain GET form. The plant is not
// offered when the plants could not be listed.
func deliveryFilters(f DeliveryFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: DeliveryPerformancePath, Clear: DeliveryPerformancePath}
	if f.Plants != nil {
		bar.Fields = append(bar.Fields, reportSelect("delivery-plant", FieldPlant, i18n.SpendDeliveryPlant, f.Plants, ""))
	}
	material := reportField("delivery-material", FieldMaterial, i18n.SpendDeliveryMaterial, i18n.SpendDeliveryMaterialHint, f.Material, f.MaterialError)
	material.Code, material.Attrs = true, templ.Attributes{"list": deliveryMaterials, "autocomplete": "off"}
	if pick := inBar(f.MaterialList.Search("")); pick != nil {
		// The search has its own list: the plant's first materials are
		// the suggestions of the typed field alone.
		material.Attrs = templ.Attributes{"autocomplete": "off"}
		material = picked(material, pick)
	}
	bar.Fields = append(bar.Fields, material,
		reportDate("delivery-from", FieldFrom, i18n.SpendDeliveryFrom, i18n.SpendDeliveryFromHint, f.From, f.FromError),
		reportDate("delivery-to", FieldTo, i18n.SpendDeliveryTo, i18n.SpendDeliveryToHint, f.To, f.ToError))
	return bar
}

// optionalCount is a figure the API may leave out, or the dash.
func optionalCount(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return number(*n)
}

// deliveryPercent is the on-time share in percent as the API rounded it,
// or the dash where no receipt is dated.
func deliveryPercent(n *int32) templ.Component {
	if n == nil {
		return none
	}
	return ds.M(i18n.SpendDeliveryPercent, *n)
}

// deliverySupplier is a supplier's name, which is data: a link to its
// page for a person who may read suppliers.
func deliverySupplier(r DeliveryRow) templ.Component {
	if r.Path == "" {
		return party(r.Name)
	}
	return ds.DataLink{Text: r.Name, Href: r.Path}
}

// deliveryHistory says whether the supplier's history is enough to
// measure by, in words.
func deliveryHistory(h Label) ds.Tag {
	tones := map[i18n.Key]string{i18n.SpendHistoryMeasured: ds.Success, i18n.SpendHistoryThin: ds.Warning}
	if tone, known := tones[h.Key]; known {
		return labelTag(h, tone)
	}
	return labelTag(h, ds.Neutral)
}

// deliveryTable is a row per supplier in the API's order, and its totals.
func deliveryTable(perf DeliveryPerformance) ds.Table {
	numeric := []i18n.Key{i18n.SpendDeliveryReceipts, i18n.SpendDeliveryDated, i18n.SpendDeliveryOnTime, i18n.SpendDeliveryShare, i18n.SpendDeliveryPlanned,
		i18n.SpendDeliveryObserved}
	t := ds.Table{Caption: ds.M(i18n.SpendDeliveryTitle), Empty: ds.Empty{Icon: "vehicle-truck-profile", Title: ds.M(i18n.SpendDeliveryEmpty),
		Body: ds.M(i18n.SpendDeliveryEmptyBody)},
		Columns: columns(append([]i18n.Key{i18n.SpendVendorNumber, i18n.SpendVendor}, append(numeric, i18n.SpendDeliveryLast, i18n.SpendDeliveryHistory)...),
			numeric...)}
	for _, r := range perf.Rows {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{code(r.Number), deliverySupplier(r), number(r.Receipts), number(r.Dated), number(r.OnTime),
			deliveryPercent(r.Percent), optionalCount(r.Planned), number(r.Observed), ds.Date(r.Last), deliveryHistory(r.History)}})
	}
	if len(perf.Rows) > 0 {
		tot := perf.Totals
		t.Foot = []templ.Component{ds.M(i18n.SpendDeliveryTotals), nil, number(tot.Receipts), number(tot.Dated), number(tot.OnTime),
			deliveryPercent(tot.Percent), optionalCount(tot.Planned), optionalCount(tot.Observed), nil, nil}
	}
	return t
}
