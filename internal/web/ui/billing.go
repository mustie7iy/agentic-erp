package ui

import "net/url"

// Billing documents: the list, a document, the form that bills a sales
// order, its posting and cancellation (batch 119, lane billing; ADR-0085):
// the lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with Billing.

// BillingPath is the billing documents' list, NewBillingPath the form that
// bills a sales order, which it takes in BillingOrder.
const (
	BillingPath    = "/billing"
	NewBillingPath = BillingPath + "/new"
	BillingOrder   = "order"
)

// BillingDocumentPath is a billing document's page: an order's page and
// the customer invoice posted from one link to it.
func BillingDocumentPath(id string) string { return BillingPath + "/" + id }

// NewBillingFor is the form that bills a sales order: the order's page
// links to it.
func NewBillingFor(order string) string {
	return NewBillingPath + "?" + url.Values{BillingOrder: {order}}.Encode()
}
