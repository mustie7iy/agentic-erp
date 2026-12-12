package ui

import "net/url"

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
