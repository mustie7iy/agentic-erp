package ui

// Management reporting (batch 121, lane coreports; ADR-0050, ADR-0075,
// ADR-0085): plan/actual, plan comparison, center balances, the margin
// and the profitability reports, the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with CoReport.

// The reports' pages, at the top level.
const (
	PlanActualPath     = "/plan-actual"
	PlanComparisonPath = "/plan-comparison"
	CenterBalancesPath = "/center-balances"
	MarginReportPath   = "/margin-report"
	ProfitabilityPath  = "/profitability"
)

// Controlling's query fields besides FieldCompany, FieldYear, FieldLedger,
// FieldCostCenter and FieldProfitCenter: a range of periods, a plan
// version (plan category) and a hierarchy's node. Declared here once for
// every Controlling lane.
const (
	FieldPeriodFrom    = "period_from"
	FieldPeriodTo      = "period_to"
	FieldPlanVersion   = "plan_category_id"
	FieldHierarchyNode = "hierarchy_node_id"
)
