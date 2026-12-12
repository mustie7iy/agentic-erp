package ui

import "net/url"

// Outbound deliveries: the list, a delivery with its picking, goods issue
// (whole or partial), reversal, short close, cancellation, trade
// compliance release and proof of delivery, and the form that delivers a
// sales order from stock (batch 120, lane outbound; ADR-0083, ADR-0085):
// the lane's views, each a Go function that fills a ds page template
// inside Screen (README.md). The texts are the i18n keys that begin with
// Outbound. Delivery… is the suppliers' delivery performance (Purchasing)
// and SalesOrderDelivery a delivery confirmed on a sales order.

// OutboundDeliveriesPath is the outbound deliveries' list,
// NewOutboundDeliveryPath the form that delivers a sales order from
// stock, which it takes in OutboundOrder (the order's id).
const (
	OutboundDeliveriesPath  = "/outbound-deliveries"
	NewOutboundDeliveryPath = OutboundDeliveriesPath + "/new"
	OutboundOrder           = "order"
)

// OutboundPartial is the segment after a delivery's id of the form that
// posts a partial goods issue, in its routes' patterns.
const OutboundPartial = "partial"

// OutboundDeliveryPath is an outbound delivery's page: a sales order's
// deliveries link a goods issue's delivery to it.
func OutboundDeliveryPath(id string) string { return OutboundDeliveriesPath + "/" + id }

// NewOutboundDeliveryFor is the form that delivers a sales order from
// stock: the order's page links to it.
func NewOutboundDeliveryFor(order string) string {
	return NewOutboundDeliveryPath + "?" + url.Values{OutboundOrder: {order}}.Encode()
}
