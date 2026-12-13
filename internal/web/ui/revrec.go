package ui

import "net/url"

// Revenue contracts and revenue recognition runs (batch 122, lane revrec;
// ADR-0068, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with RevRec. A confirmed sales order's page links to its new
// contract's form (NewRevenueContractFor).

// RevenueContractsPath is the revenue contracts' list,
// NewRevenueContractPath the form that creates a sales order's contract,
// which it takes in RevRecOrder (the order's id), RevenueRunsPath the
// recognition runs' list.
const (
	RevenueContractsPath   = "/revenue-contracts"
	NewRevenueContractPath = RevenueContractsPath + "/new"
	RevRecOrder            = "order"
	RevenueRunsPath        = "/revenue-runs"
)

// RevenueContractPath is a revenue contract's page.
func RevenueContractPath(id string) string { return RevenueContractsPath + "/" + id }

// NewRevenueContractFor is the form that creates a confirmed sales
// order's revenue contract: the order's page links to it.
func NewRevenueContractFor(order string) string {
	return NewRevenueContractPath + "?" + url.Values{RevRecOrder: {order}}.Encode()
}
