package ui

// Sales orders: the list, an order with its changes, deliveries, credit
// exposure and billing documents, its confirmation, cancellation and
// delivery, the release and rejection of its credit block, and the credit
// block worklist (batch 119, lane salesorders; ADR-0085): the lane's views,
// each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with SalesOrder.

// SalesOrdersPath is the sales orders' list, NewSalesOrderPath the form of
// a new one (the lane orderentry's, orderentry.go).
const (
	SalesOrdersPath   = "/sales-orders"
	NewSalesOrderPath = SalesOrdersPath + "/new"
)

// CreditBlocksPath is the worklist of the orders blocked for credit.
const CreditBlocksPath = "/credit-blocks"

// SalesOrderEdit is the segment after an order's id of the form that
// changes it (orderentry.go), in its routes' patterns.
const SalesOrderEdit = "edit"

// SalesOrderPath is a sales order's page: a quotation, a billing document
// and a customer's page link an order to it.
func SalesOrderPath(id string) string { return SalesOrdersPath + "/" + id }

// SalesOrderEditPath is the form that changes a sales order.
func SalesOrderEditPath(id string) string { return SalesOrderPath(id) + "/" + SalesOrderEdit }
