package ui

// Customer invoices: the list, an invoice, credit memo or debit memo with
// its e-invoices, its form, its posting and reversal, and its e-invoice's
// rendering and sending (batch 119, lane arinvoices; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with ArInvoice.
// InvoicesPath (/invoices) is the suppliers' invoices in payables.

// ArInvoicesPath is the customer invoices' list, NewArInvoicePath the form
// of a new one.
const (
	ArInvoicesPath   = "/customer-invoices"
	NewArInvoicePath = ArInvoicesPath + "/new"
)

// ArInvoicePath is a customer invoice's page: a billing document, an
// incoming payment, a statement's line, a dunning notice and a dispute
// link an invoice to it.
func ArInvoicePath(id string) string { return ArInvoicesPath + "/" + id }
