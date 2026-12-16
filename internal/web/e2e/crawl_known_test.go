package e2e

// knownFindings are the crawl's findings in the screens as they were when
// it was built (2026-12-16): a route, the person shown it, the kind
// (crawl_test.go) and a line on it; none is about security, tenancy,
// money or wrong data shown. Fixing one removes its line: TestCrawl fails
// on a line that no longer occurs and on a finding that has none, so the
// list only shrinks. Each group is a tracker leaf under the web workspace
// (src po:2026-12-16).
var knownFindings = []finding{
	// A navigation row shown by a permission the screen's own read does
	// not take: the person follows it to a refusal.
	{"GET /center-balances", "configuration_architect", "nav-nowhere", "row shown by ledger.cost_center.read; the page refuses the role"},
	{"GET /purchasing/spend", "finance_director", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "financial_analyst", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "inventory_accountant", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "pricing_analyst", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "process_analyst", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "purchasing_manager", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},
	{"GET /purchasing/spend", "treasurer", "nav-nowhere", "row shown by analytics.query.run; the page refuses the role"},

	// A link on a page that fails for the person it is shown to.
	{"GET /revenue-contracts/new", "finance_director", "refused-link", "a sales order's link to a new revenue contract, refused to the role"},
	{"GET /stock", "finance_director", "4xx", "422 from a valuation's link by material: the role holds no materials.material.read"},
	{"GET /stock-movements", "finance_director", "4xx", "422 from the stock's link by material: the role holds no materials.material.read"},

	// A list with no rows whose frame says nothing.
	{"GET /cash/forecast", "administrator", "empty-list", "a company's forecast: an empty table frame, no empty-state text"},
	{"GET /cash/forecast", "finance_director", "empty-list", "a company's forecast: an empty table frame, no empty-state text"},
	{"GET /cash/forecast", "treasurer", "empty-list", "a company's forecast: an empty table frame, no empty-state text"},
	{"GET /cash/forecast", "treasury_manager", "empty-list", "a company's forecast: an empty table frame, no empty-state text"},

	// A screen without parameters that no person reaches by a link in the
	// crawl's data: a page with no link to it, or one linked only from
	// rows the crawl's tenant does not have.
	{"GET /analytics/documents", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /analytics/forecast", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /asset-acquisitions/new", "everyone", "orphan", "no link reaches it in the crawl's data (no asset class)"},
	{"GET /asset-history-sheet.csv", "everyone", "orphan", "no link reaches it in the crawl's data (no asset class)"},
	{"GET /asset-impairments/new", "everyone", "orphan", "no link reaches it in the crawl's data (no asset class)"},
	{"GET /asset-order-expenses", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /receipts/new", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /receivables/aging.csv", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/gr-ir.csv", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/ledger-reconciliation.csv", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/ledger-reconciliation/entries", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/open-items.csv", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/trial-balance.csv", "everyone", "orphan", "no link reaches it in the crawl's data"},
	{"GET /reports/trial-balance/entries", "everyone", "orphan", "no link reaches it in the crawl's data"},
}
