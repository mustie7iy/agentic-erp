package ui

import (
	"net/url"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Stock: what is on hand by material, plant, storage location and stock
// type, and the stock of batches and serial numbers (batch 120, lane
// stock; ADR-0082, ADR-0085): the lane's views, each a Go function that
// fills a ds page template inside Screen (README.md). The texts are the
// i18n keys that begin with Stock.
//
// The Stock and supply lanes' addresses that a list is filtered by name
// the material by its number (FieldMaterial, what a person types) and the
// plant by its id (FieldPlant, what a plant's choice sends), as the
// delivery performance's do (spend.go).

// StockPath is the stock overview, BatchStockPath the stock of batches and
// SerialNumbersPath the serial numbers.
const (
	StockPath         = "/stock"
	BatchStockPath    = StockPath + "/batches"
	SerialNumbersPath = StockPath + "/serial-numbers"
)

// StockFor is the stock of a material (by its number) at a plant (by its
// id), either "" for every one: a material's page links to it.
func StockFor(material, plant string) string {
	return listPath(StockPath, url.Values{FieldMaterial: {material}, FieldPlant: {plant}})
}

// BatchPath is a batch's page with its stock.
func BatchPath(id string) string { return BatchStockPath + "/" + id }

// SerialNumberPath is a serial number's page with its history.
func SerialNumberPath(id string) string { return SerialNumbersPath + "/" + id }

// The stock lists' own filters, besides the material (FieldMaterial) and
// the plant (FieldPlant): the storage location by its id, the stock type
// a location holds, the day the stock is as at the end of, the batch by
// its number, the batches in transit rather than held, and where a
// serial number is.
const (
	FieldStockLocation = "storage_location_id"
	FieldStockType     = "stock_type"
	FieldStockAsOf     = "as_of"
	FieldStockBatch    = "batch"
	FieldStockTransit  = "in_transit"
	FieldStockSerial   = "serial"
	FieldStockWhere    = "where"
)

// Where a serial number is, as its list's filter names it: in stock, in
// transit, or in none (issued, scrapped); "" anywhere.
const (
	StockInStock   = "in_stock"
	StockInTransit = "in_transit"
	StockInNone    = "none"
)

// StockListFor, BatchStockFor and SerialNumbersFor are the three lists
// with the query, "" values left out: a next page's address.
func StockListFor(q url.Values) string { return listPath(StockPath, q) }

// BatchStockFor is the stock of batches with the query.
func BatchStockFor(q url.Values) string { return listPath(BatchStockPath, q) }

// SerialNumbersFor is the serial numbers' list with the query.
func SerialNumbersFor(q url.Values) string { return listPath(SerialNumbersPath, q) }

// StockWhere are the filters the three lists share: the plants to
// choose from (nil when they could not be listed), the chosen plant's
// storage locations (nil when no plant is chosen or they could not be
// listed), and the material's number as typed with what is wrong with
// it.
type StockWhere struct {
	Plants, Locations []Option
	Material          string
	MaterialError     i18n.Key
	Materials         Lookup // the materials' pick list, which the material is searched in
}

// StockFilters are the stock overview's filters: the shared ones, the
// stock types to choose from, and the day typed with its error.
type StockFilters struct {
	StockWhere
	Types     []LabelOption
	AsOf      string
	AsOfError i18n.Key
}

// StockList is a page of the stock overview: the filters, the rows, the
// next page's path, and a filter that is not valid or the API's refusal
// in the rows' place.
type StockList struct {
	Filters StockFilters
	Rows    []StockRow
	More    string
	Invalid bool
	Refusal *Refusal
}

// StockQuantities are a location's stock by stock type, each in the
// material's base unit as the API gives it.
type StockQuantities struct {
	Unrestricted, Quality, Blocked string
	Unit                           string
}

// StockPlace is a plant or a storage location by its code and its name.
type StockPlace struct{ Code, Name string }

// StockRow is the stock of a material at a storage location: the
// material by number and description, its page ("" for a person who may
// not read materials), where it is, its company, its quantities, and its
// material documents at the plant.
type StockRow struct {
	Material, Description, Path string
	Plant, Location             StockPlace
	Company                     string
	Stock                       StockQuantities
	Movements                   string
}
