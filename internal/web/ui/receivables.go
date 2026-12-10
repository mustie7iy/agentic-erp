package ui

import "net/url"

// Receivables: the aging of the customers' open items and a customer's
// account statement (batch 119, lane receivables; ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Receivable; the
// keys that begin with Aging are the open items report's.

// ReceivablesAgingPath is the aging of the customers' open items,
// ReceivablesStatementPath a customer's account statement, which takes the
// customer in ReceivablesCustomer.
const (
	ReceivablesAgingPath     = "/receivables/aging"
	ReceivablesStatementPath = "/receivables/statement"
	ReceivablesCustomer      = "customer"
)

// ReceivablesStatementFor is the account statement of a customer: the
// customer's page, the aging's row and the collection worklist link to it.
// The company and the dates are the page's own filters.
func ReceivablesStatementFor(customer string) string {
	return ReceivablesStatementPath + "?" + url.Values{ReceivablesCustomer: {customer}}.Encode()
}
