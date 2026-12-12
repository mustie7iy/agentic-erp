package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The stock of batches and a batch's page (ADR-0082 As built S2f; SAP
// MCHB, MSC3N): read only, as the API gives them.

// BatchStockFilters are the stock of batches' filters: the shared ones,
// the batch's number as typed with what is wrong with it, and whether
// the batches in transit to a location are listed instead of those held
// there.
type BatchStockFilters struct {
	StockWhere
	Batch      string
	BatchError i18n.Key
	Transit    bool
}

// BatchStockList is a page of the stock of batches: the filters, the
// rows, the next page's path, and a filter that is not valid or the
// API's refusal in the rows' place.
type BatchStockList struct {
	Filters BatchStockFilters
	Rows    []BatchStockRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// BatchStockRow is the stock of a batch at a storage location: the
// batch by number with its page, its material with its page ("" for a
// person who may not read materials), when it was made and is to be
// used by (nil: it does not expire), where it is, its company and its
// quantities.
type BatchStockRow struct {
	Batch, Path                  string
	Material, Description, Owner string
	Made                         time.Time
	Expires                      *time.Time
	Plant, Location              StockPlace
	Company                      string
	Stock                        StockQuantities
}

// BatchPage is a batch's page: what the API says of it, its material's
// page ("" for a person who may not read materials), who created it, and
// its stock by location, or the API's refusal of that stock.
type BatchPage struct {
	Number, Material, Description, MaterialPath string
	Made                                        time.Time
	Expires                                     *time.Time
	Created                                     time.Time
	CreatedBy                                   Name
	Rows                                        []BatchStockRow
	More                                        bool
	Refusal                                     *Refusal
}

// BatchStock is the stock of batches by plant and storage location, held
// there or in transit to it, filtered by plant, location, material and
// batch.
func BatchStock(s Shell, l BatchStockList) templ.Component {
	return Screen(s, batchStockPage(l))
}

// batchStockPage fills the list.
func batchStockPage(l BatchStockList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.StockBatchTitle), Sub: ds.M(i18n.StockBatchLead), Tabs: stockViews(BatchStockPath)},
		Filters: batchStockFilters(l.Filters),
	}
	switch {
	case l.Invalid:
		p.Notice = stockInvalid()
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	case l.Filters.MaterialError != "" || l.Filters.BatchError != "":
	default:
		p.Table = batchStockTable(l)
	}
	return p
}

// batchStockFilters are the stock of batches' filters, a plain GET form.
func batchStockFilters(f BatchStockFilters) ds.FilterBar {
	fields := stockWhereFields("batches", f.StockWhere)
	batch := reportField("batches-batch", FieldStockBatch, i18n.StockBatchNumber, i18n.StockBatchNumberHint, f.Batch, f.BatchError)
	batch.Code = true
	fields = append(fields, batch, ds.Field{Kind: ds.SelectField, ID: "batches-transit", Name: FieldStockTransit, Label: ds.M(i18n.StockBatchWhere),
		Options: []ds.Option{{Label: ds.M(i18n.StockBatchHeld)}, {Value: "true", Label: ds.M(i18n.StockBatchInTransit), Selected: f.Transit}}})
	return ds.FilterBar{Action: BatchStockPath, Clear: BatchStockPath, Fields: fields}
}

// expiry is the day a batch is to be used by, or the words for none.
func expiry(t *time.Time) templ.Component {
	if t == nil {
		return ds.M(i18n.StockBatchNoExpiry)
	}
	return ds.Date(*t)
}

// batchStockTable is a page of the stock of batches, in the order each
// batch's stock was first moved; a row leads to its batch.
func batchStockTable(l BatchStockList) ds.Table {
	empty := ds.Empty{Icon: "box-multiple", Title: ds.M(i18n.StockBatchEmpty), Body: ds.M(i18n.StockBatchEmptyBody)}
	if l.Filters.Transit {
		empty = ds.Empty{Icon: "vehicle-truck-profile", Title: ds.M(i18n.StockBatchTransitEmpty), Body: ds.M(i18n.StockBatchTransitEmptyBody)}
	}
	labels := append([]i18n.Key{i18n.StockBatchNumber, i18n.StockMaterial, i18n.StockDescription, i18n.StockBatchMade, i18n.StockBatchExpires,
		i18n.StockPlant, i18n.StockLocation, i18n.StockCompany}, stockQuantityColumns...)
	t := ds.Table{Caption: ds.M(i18n.StockBatchTitle), Columns: columns(labels, stockQuantityColumns...), Empty: empty,
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		cells := []templ.Component{ds.Code(r.Batch), codeLink(r.Material, r.Owner), ds.Data(r.Description), ds.Date(r.Made), expiry(r.Expires),
			stockPlace(r.Plant), stockPlace(r.Location), code(r.Company)}
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: append(cells, stockQuantityCells(r.Stock)...)})
	}
	return t
}

// Batch is a batch's page: its material, when it was made and is to be
// used by, who created it, and where it is in stock.
func Batch(s Shell, b BatchPage) templ.Component {
	return Screen(s, ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.StockBatchTitle), Href: BatchStockPath}, {Label: ds.M(i18n.StockBatchPageTitle)}},
			Title:      ds.M(i18n.StockBatchPageTitle), Code: b.Number, Sub: ds.Raw(b.Description),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.StockMaterial), Value: codeLink(b.Material, b.MaterialPath)},
				{Label: ds.M(i18n.StockBatchMade), Value: ds.Date(b.Made)}, {Label: ds.M(i18n.StockBatchExpires), Value: expiry(b.Expires)},
				{Label: ds.M(i18n.StockBatchCreated), Value: ds.DateTime(b.Created)}, {Label: ds.M(i18n.StockBatchCreatedBy), Value: principal(b.CreatedBy)}}},
		},
		Body: ds.Card{Title: ds.M(i18n.StockBatchWhereTitle), Body: batchPlaces(b)},
	})
}

// batchPlaces is the batch's stock by location, or the API's refusal of
// it; More says there are more locations than the page shows.
func batchPlaces(b BatchPage) templ.Component {
	if b.Refusal != nil {
		return RefusalMessage(*b.Refusal)
	}
	labels := append([]i18n.Key{i18n.StockPlant, i18n.StockLocation, i18n.StockCompany}, stockQuantityColumns...)
	t := ds.Table{Caption: ds.M(i18n.StockBatchWhereTitle), Columns: columns(labels, stockQuantityColumns...),
		Empty: ds.Empty{Icon: "box-multiple", Title: ds.M(i18n.StockBatchNoStock), Body: ds.M(i18n.StockBatchNoStockBody)}}
	for _, r := range b.Rows {
		cells := []templ.Component{stockPlace(r.Plant), stockPlace(r.Location), code(r.Company)}
		t.Rows = append(t.Rows, ds.Row{Cells: append(cells, stockQuantityCells(r.Stock)...)})
	}
	if !b.More {
		return t
	}
	return ds.Group(t, ds.Note{Body: ds.M(i18n.StockBatchMore)})
}
