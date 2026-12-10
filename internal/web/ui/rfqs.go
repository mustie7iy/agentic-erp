package ui

// Requests for quotation: the list, a request with its quotations and their comparison, its form, its publication, closing, cancellation and award (batch 118, lane rfqs; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Rfq.

// RfqsPath is the requests for quotation's list, NewRfqPath the form of a
// new one.
const (
	RfqsPath   = purchasingPath + "/rfqs"
	NewRfqPath = RfqsPath + "/new"
)

// RfqPath is a request for quotation's page.
func RfqPath(id string) string { return RfqsPath + "/" + id }
