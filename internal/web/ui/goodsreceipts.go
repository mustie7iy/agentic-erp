package ui

import "net/url"

// Goods receipts: the list, a receipt and its reversal, the receipt and the return against a purchase order (batch 118, lane receipts; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with GR.

// GoodsReceiptsPath is the goods receipts' list.
const GoodsReceiptsPath = purchasingPath + "/receipts"

// NewGoodsReceiptPath is the form that posts a receipt against an order,
// ReturnGoodsReceiptPath the one that returns goods received on it; each
// takes the order in GoodsReceiptOrder.
const (
	NewGoodsReceiptPath    = GoodsReceiptsPath + "/new"
	ReturnGoodsReceiptPath = GoodsReceiptsPath + "/return"
	GoodsReceiptOrder      = "order"
)

// GoodsReceiptPath is a goods receipt's page.
func GoodsReceiptPath(id string) string { return GoodsReceiptsPath + "/" + id }

// NewGoodsReceiptFor is the receipt's form for an order, ReturnGoodsReceiptFor
// the return's: an order's page links to both.
func NewGoodsReceiptFor(order string) string {
	return NewGoodsReceiptPath + "?" + url.Values{GoodsReceiptOrder: {order}}.Encode()
}

// ReturnGoodsReceiptFor is the return's form for an order.
func ReturnGoodsReceiptFor(order string) string {
	return ReturnGoodsReceiptPath + "?" + url.Values{GoodsReceiptOrder: {order}}.Encode()
}
