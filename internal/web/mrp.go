package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Planning: the material plans and their form, the planning runs, a run
// started and a run with the requisitions it proposed (batch 120, lane
// mrp; ADR-0052 §2, ADR-0084, ADR-0085). This file is the lane's: its
// routes, its permissions and its inventory. The plans' list and page
// are in mrp_plans.go, their form in mrp_form.go, the runs in
// mrp_runs.go. routes.go and operations.go already call both and need no
// further change.
//
// A run is a long-running operation (startMrpRun answers its Operation,
// whose resource is the run). The run's own status says all a planner
// waits for (queued, then completed or failed with its problem), so the
// run's page shows the run and, while it is queued, asks for its status
// again every two seconds until it has ended; the Operation's progress
// is not read (no platform.operation.read, one read less a poll).

// mrpRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) mrpRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MaterialPlansPath, s.signedIn(s.mrpPlanList))
	route("GET "+ui.NewMaterialPlanPath, s.signedIn(s.mrpPlanNew))
	route("POST "+ui.NewMaterialPlanPath, s.signedIn(s.csrf(s.mrpPlanCreate)))
	route("GET "+ui.MaterialPlansPath+"/{id}", s.signedIn(s.mrpPlanDoc))
	route("GET "+ui.MaterialPlansPath+"/{id}/"+ui.MaterialPlanEdit, s.signedIn(s.mrpPlanEdit))
	route("POST "+ui.MaterialPlansPath+"/{id}/"+ui.MaterialPlanEdit, s.signedIn(s.csrf(s.mrpPlanSave)))
	route("GET "+ui.PlanningRunsPath, s.signedIn(s.mrpRunList))
	route("GET "+ui.NewPlanningRunPath, s.signedIn(s.mrpRunNew))
	route("POST "+ui.NewPlanningRunPath, s.signedIn(s.csrf(s.mrpRunStart)))
	route("GET "+ui.PlanningRunsPath+"/{id}", s.signedIn(s.mrpRunDoc))
}

// The lane's permissions, each an operation's x-permission: the plans'
// and runs' read, the plans' write and the start of a run.
const (
	permMrpPlanRead  = "mrp.plan.read"
	permMrpPlanWrite = "mrp.plan.write"
	permMrpRunStart  = "mrp.run.start"
)

// The lane's reads, a page's at most six (ADR-0052 §10): the plans' list
// filters by the plants listed and a material typed by its number (one
// of the materials suggested, else found by it); a plan's page reads its
// material's stock at the plant and the plant's latest runs with who
// started them; the new plan's form lists the plants and suggests
// materials, a change's the plan's company's accounts; the runs' list
// filters by the plants and names who started each; a run's page names
// who started it. Sending the new plan's form looks its material, its
// plant's company and its account up: they are not a page's reads.
var (
	opMrpPlans     = Operation{ID: "listMaterialPlans", HiddenBy: permMrpPlanRead}
	opMrpPlan      = Operation{ID: "getMaterialPlan", HiddenBy: permMrpPlanRead}
	opMrpRuns      = Operation{ID: "listMrpRuns", HiddenBy: permMrpPlanRead}
	opMrpPlants    = Operation{ID: "listOrgUnits", HiddenBy: permReadCompanies}
	opMrpMaterials = Operation{ID: "listMaterials", HiddenBy: permReadMaterials}
	opMrpPlanList  = []Operation{opMe, opMrpPlans, opMrpPlants, opMrpMaterials, opPickList}
	opMrpPlanDoc   = []Operation{opMe, opMrpPlan, {ID: "listStock", HiddenBy: permReadStock}, opMrpRuns, opNames}
	opMrpPlanNew   = []Operation{opMe, opMrpPlants, opMrpMaterials, opPickList}
	opMrpPlanEdit  = []Operation{opMe, opMrpPlan, opAccounts, opPickList}
	opMrpAccount   = Operation{ID: "listAccounts", Lookup: true}
	opMrpLookups   = []Operation{{ID: "listMaterials", Lookup: true}, {ID: "getOrgUnit", Lookup: true}, opMrpAccount}
	opMrpRunList   = []Operation{opMe, opMrpRuns, opMrpPlants, opNames}
	opMrpRunNew    = []Operation{opMe, opMrpPlants}
	opMrpRunDoc    = []Operation{opMe, {ID: "getMrpRun", HiddenBy: permMrpPlanRead}, opNames}
)

// mrpScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. Every write
// is x-agent: false.
var mrpScreens = map[string][]Operation{
	"GET /planning/plans":     opMrpPlanList,
	"GET /planning/plans/new": opMrpPlanNew,
	"POST /planning/plans/new": append(append([]Operation{{ID: "createMaterialPlan", HiddenBy: permMrpPlanWrite, HumanOnly: true}}, opMrpPlanNew...),
		opMrpLookups...),
	"GET /planning/plans/{id}":      opMrpPlanDoc,
	"GET /planning/plans/{id}/edit": opMrpPlanEdit,
	"POST /planning/plans/{id}/edit": append(append([]Operation{{ID: "updateMaterialPlan", HiddenBy: permMrpPlanWrite, HumanOnly: true}},
		opMrpPlanEdit...), opMrpAccount),
	"GET /planning/runs":      opMrpRunList,
	"GET /planning/runs/new":  opMrpRunNew,
	"POST /planning/runs/new": append([]Operation{{ID: "startMrpRun", HiddenBy: permMrpRunStart, HumanOnly: true}}, opMrpRunNew...),
	"GET /planning/runs/{id}": opMrpRunDoc,
}

// mrpPageSize is how many plans or runs a list page shows; mrpLatestRuns
// how many of a plant's runs a plan's page shows.
const (
	mrpPageSize   = 25
	mrpLatestRuns = 5
)

// The open enumerations the catalog names: the MRP types, the lot sizing
// procedures (those by period apart), the days a period lot is needed
// by, and the runs' statuses; the runs' list's tabs (every status
// first); the notices of what was just done.
var (
	mrpTypes = map[string]i18n.Key{"reorder_point": i18n.MrpTypeReorder, "no_planning": i18n.MrpTypeNone}
	mrpLots  = map[string]i18n.Key{"lot_for_lot": i18n.MrpLotForLot, "fixed": i18n.MrpLotFixed, "replenish_to_maximum": i18n.MrpLotMaximum,
		"daily": i18n.MrpLotDaily, "weekly": i18n.MrpLotWeekly, "monthly": i18n.MrpLotMonthly}
	mrpPeriodLots = map[string]bool{"daily": true, "weekly": true, "monthly": true}
	mrpLotDates   = map[string]i18n.Key{"first_requirement": i18n.MrpLotDateFirst, "period_start": i18n.MrpLotDateStart}
	mrpStatuses   = map[string]i18n.Key{"queued": i18n.MrpStatusQueued, "completed": i18n.MrpStatusCompleted, "failed": i18n.MrpStatusFailed}
	mrpRunTabs    = []string{"", "queued", "completed", "failed"}
	mrpDone       = map[string]i18n.Key{"created": i18n.MrpDoneCreated, "changed": i18n.MrpDoneChanged, "started": i18n.MrpDoneStarted}
)

// mrpPlanPath is a material plan's page.
func mrpPlanPath(id uuid.UUID) string { return ui.MaterialPlanPath(id.String()) }

// mrpRunPath is a planning run's page.
func mrpRunPath(id uuid.UUID) string { return ui.PlanningRunPath(id.String()) }
