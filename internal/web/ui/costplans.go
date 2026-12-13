package ui

// Plan versions (plan categories) and plan lines (batch 121, lane
// costplans; ADR-0050, ADR-0064, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with CostPlan, and so do its views'
// names (Plan… fields are the closing's and planning's).

// PlanCategoriesPath is the plan versions' list, PlanLinesPath the plan
// lines', NewPlanLinesPath the form that plans lines by batch.
const (
	PlanCategoriesPath = "/plan-categories"
	PlanLinesPath      = "/plan-lines"
	NewPlanLinesPath   = PlanLinesPath + "/new"
)

// PlanCategoryPath is a plan version's page with its first lines.
func PlanCategoryPath(id string) string { return PlanCategoriesPath + "/" + id }
