package ui

// Purchase orders: the list, an order with its receipts, down payment requests and changes, its release, closing and cancellation, its match of ordered, received and invoiced, and its document's download (batch 118, lane orders; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with PO.

// purchasingPath is the address every screen of Purchasing begins with;
// no page is served at it.
const purchasingPath = "/purchasing"

// PurchaseOrdersPath is the purchase orders' list, NewPurchaseOrderPath
// the form of a new one (the lane orderform's, orderform.go).
const (
	PurchaseOrdersPath   = purchasingPath + "/orders"
	NewPurchaseOrderPath = PurchaseOrdersPath + "/new"
)

// The pages under a purchase order, the segment after its id in their
// routes' patterns: the draft's form (orderform.go), the match of
// ordered, received and invoiced, the document's download, and its
// changes (orderchanges.go) with the form of a new one.
const (
	PurchaseOrderEdit      = "edit"
	PurchaseOrderMatch     = "match"
	PurchaseOrderDocument  = "document"
	PurchaseOrderChanges   = "changes"
	PurchaseOrderNewChange = PurchaseOrderChanges + "/new"
)

// PurchaseOrderPath is a purchase order's page.
func PurchaseOrderPath(id string) string { return PurchaseOrdersPath + "/" + id }

// PurchaseOrderEditPath is the form that changes a draft order.
func PurchaseOrderEditPath(id string) string { return PurchaseOrderPath(id) + "/" + PurchaseOrderEdit }

// PurchaseOrderMatchPath is an order's match: each item's ordered,
// received and invoiced.
func PurchaseOrderMatchPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderMatch
}

// PurchaseOrderDocumentPath is the download of an order's document.
func PurchaseOrderDocumentPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderDocument
}

// PurchaseOrderChangesPath is the list of an order's changes.
func PurchaseOrderChangesPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderChanges
}

// NewPurchaseOrderChangePath is the form of a new change to an order.
func NewPurchaseOrderChangePath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderNewChange
}

// PurchaseOrderChangePath is the page of one change to an order.
func PurchaseOrderChangePath(id, change string) string {
	return PurchaseOrderChangesPath(id) + "/" + change
}
