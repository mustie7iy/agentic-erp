package ui

// Incoming payments: the list, the unapplied receipts, a payment with its
// applications, the form that applies one to open items, and its reset
// (batch 119, lane receipts; ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with ArReceipt: Receipt and Receipts
// are the goods receipts' on a supplier's invoice, GoodsReceipt… and GR
// Purchasing's, so the lane's file and names say whose receipts they are.

// ArReceiptsPath is the incoming payments' list, UnappliedArReceiptsPath
// the receipts not yet applied, NewArReceiptPath the form of a new
// payment.
const (
	ArReceiptsPath          = "/receipts"
	UnappliedArReceiptsPath = ArReceiptsPath + "/unapplied"
	NewArReceiptPath        = ArReceiptsPath + "/new"
)

// ArReceiptPath is an incoming payment's page: a customer invoice it
// cleared and a statement's line link to it.
func ArReceiptPath(id string) string { return ArReceiptsPath + "/" + id }
