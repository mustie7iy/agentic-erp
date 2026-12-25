package e2e

// knownFindings are the crawl's findings in the screens as they were when
// it was built (2026-12-16): a route, the person shown it, the kind
// (crawl_test.go) and a line on it; none is about security, tenancy,
// money or wrong data shown. Fixing one removes its line: TestCrawl fails
// on a line that no longer occurs and on a finding that has none, so the
// list only shrinks. Each group is a tracker leaf under the web workspace
// (src po:2026-12-16). Batch 128's crawlfix fixed the navigation rows,
// the refused link, the 4xx answers and the empty lists, and two orphans
// (29 lines to 12); what is left are screens offered only with data the
// crawl's tenant does not have, or behind a query the crawl does not send
// (it follows links alone), each line saying which.
var knownFindings = []finding{
	// A screen without parameters that no person reaches by a link in the
	// crawl's data: linked only from rows, or from a report or a query
	// whose answer the crawl's tenant does not give.
	{"GET /analytics/documents", "everyone", "orphan", "linked from a row of the explorer's answer; the crawl asks no query"},
	{"GET /asset-acquisitions/new", "everyone", "orphan", "linked from a fixed asset's page; the crawl's tenant has no asset (no asset class)"},
	{"GET /asset-impairments/new", "everyone", "orphan", "linked from a fixed asset's page; the crawl's tenant has no asset (no asset class)"},
	{"GET /credit-loss-matrix/new", "everyone", "orphan", "offered for a company without a provision matrix; each of the crawl's tenant's companies has one"},
	{"GET /receipts/new", "everyone", "orphan", "linked from an unapplied receipt's row; the crawl's tenant has none"},
	{"GET /receivables/aging.csv", "everyone", "orphan", "offered with an aging that has items; the crawl's tenant has no open receivable"},
	{"GET /reports/gr-ir.csv", "everyone", "orphan", "offered with a report that has rows; the crawl's tenant's is empty"},
	{"GET /reports/ledger-reconciliation.csv", "everyone", "orphan", "offered for a company that keeps two ledgers; the crawl's tenant's keeps one"},
	{"GET /reports/ledger-reconciliation/entries", "everyone", "orphan", "linked from a difference's row; the crawl's tenant's company keeps one ledger"},
	{"GET /reports/open-items.csv", "everyone", "orphan", "offered with a report that has rows; the crawl's tenant's is empty"},
	{"GET /reports/trial-balance.csv", "everyone", "orphan", "offered with a report that has rows; the crawl's tenant's is empty"},
	{"GET /reports/trial-balance/entries", "everyone", "orphan", "linked from a balance's row; the crawl's tenant's trial balance is empty"},
}
