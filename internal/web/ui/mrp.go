package ui

// Planning: the material plans and their form, the planning runs, a run
// started and a run with the requisitions it proposed (batch 120, lane
// mrp; ADR-0084, ADR-0085): the lane's views, each a Go function that
// fills a ds page template inside Screen (README.md). The texts are the
// i18n keys that begin with Mrp.

// planningPath is where the planning's pages are: the material plans, the
// planning runs and S&OP (sop.go).
const planningPath = "/planning"

// MaterialPlansPath is the material plans' list, NewMaterialPlanPath the
// form of a new one; PlanningRunsPath the planning runs' list,
// NewPlanningRunPath the form that starts one.
const (
	MaterialPlansPath   = planningPath + "/plans"
	NewMaterialPlanPath = MaterialPlansPath + "/new"
	PlanningRunsPath    = planningPath + "/runs"
	NewPlanningRunPath  = PlanningRunsPath + "/new"
)

// MaterialPlanEdit is the segment after a plan's id of the form that
// changes it, in its routes' patterns.
const MaterialPlanEdit = "edit"

// MaterialPlanPath is a material plan's page.
func MaterialPlanPath(id string) string { return MaterialPlansPath + "/" + id }

// MaterialPlanEditPath is the form that changes a material plan.
func MaterialPlanEditPath(id string) string { return MaterialPlanPath(id) + "/" + MaterialPlanEdit }

// PlanningRunPath is a planning run's page.
func PlanningRunPath(id string) string { return PlanningRunsPath + "/" + id }
