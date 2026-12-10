package ui

// Quotations: the list, a quotation with its revisions, its form, its
// acceptance, decline and revision (batch 119, lane quotations; ADR-0085):
// the lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// Quotation.

// QuotationsPath is the quotations' list, NewQuotationPath the form of a
// new one.
const (
	QuotationsPath   = "/quotations"
	NewQuotationPath = QuotationsPath + "/new"
)

// QuotationPath is a quotation's page: the sales order made from one links
// to it.
func QuotationPath(id string) string { return QuotationsPath + "/" + id }
