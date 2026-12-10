package ui

// The sales order's form: a new order and an order's change, its lines
// edited with their lookups, and the sales prices with the form of a new
// one (batch 119, lane orderentry; ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with OrderEntry.

// The form's paths are salesorders.go's (NewSalesOrderPath,
// SalesOrderEditPath), where the orders' list and an order's page link to
// them.

// SalesPricesPath is the sales prices' list, NewSalesPricePath the form of
// a new one.
const (
	SalesPricesPath   = "/sales-prices"
	NewSalesPricePath = SalesPricesPath + "/new"
)
