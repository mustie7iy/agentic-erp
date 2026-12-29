package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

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

// MaterialPlansFor is the material plans' list with the query.
func MaterialPlansFor(q url.Values) string { return listPath(MaterialPlansPath, q) }

// PlanningRunsFor is the planning runs' list with the query.
func PlanningRunsFor(q url.Values) string { return listPath(PlanningRunsPath, q) }

// NewPlanningRunFor is the form that starts a planning run of the plant.
func NewPlanningRunFor(plant string) string {
	return NewPlanningRunPath + "?" + url.Values{FieldPlant: {plant}}.Encode()
}

// MrpPart names, in a run's address, the part of its page asked for
// alone: MrpPartStatus, its status while it is queued, which the page
// asks for again until the run has ended.
const (
	MrpPart       = "part"
	MrpPartStatus = "status"
)

// MrpRunStatusPath is the address a queued run's page asks its status at.
func MrpRunStatusPath(id string) string {
	return PlanningRunPath(id) + "?" + url.Values{MrpPart: {MrpPartStatus}}.Encode()
}

// The plan form's fields, by the names it posts them under (the plant and
// the material are FieldPlant and FieldMaterial), and the run form's
// box that counts the S&OP plan as demand.
const (
	FieldMrpType      = "mrp_type"
	FieldMrpReorder   = "reorder_point"
	FieldMrpLotSize   = "lot_size"
	FieldMrpFixedLot  = "fixed_lot_size"
	FieldMrpMaxStock  = "maximum_stock_level"
	FieldMrpMinLot    = "minimum_lot_size"
	FieldMrpMaxLot    = "maximum_lot_size"
	FieldMrpRounding  = "rounding_value"
	FieldMrpLotDate   = "period_lot_date"
	FieldMrpAccount   = "account"
	FieldMrpLeadTime  = "replenishment_lead_time_days"
	FieldMrpPushOut   = "push_out_tolerance_days"
	FieldMrpSopDemand = "sop_plan_demand"
)

// MrpQuantity is a quantity as the API gives it: its decimal string and
// its unit ("" for none).
type MrpQuantity struct{ Value, Unit string }

// MrpPlanRow is a material plan in the list: its material by number and
// description, its plant and company, how runs plan it, its reorder point
// and lot sizing, and its replenishment lead time in days (nil: none).
type MrpPlanRow struct {
	Path                  string
	Material, Description string
	Plant, Company        string
	Type, LotSize         Label
	Reorder               MrpQuantity
	LeadTime              *int32
}

// MrpPlanList is the material plans' list (listMaterialPlans): the plants
// to filter by (nil: they could not be listed), the material typed with
// what is wrong with it and the materials suggested, a page of plans, the
// next page's path, the way to a new one for a person who may plan, and
// the API's refusal. Invalid: the plant in the address is no id.
type MrpPlanList struct {
	Plants        []Option
	Material      string
	MaterialError i18n.Key
	Materials     []Option
	MaterialList  Lookup // the materials' pick list, which the material is searched in
	Rows          []MrpPlanRow
	More, New     string
	Refusal       *Refusal
	Invalid       bool
}

// MrpStockRow is the plan's material's stock at one storage location of
// the plant: unrestricted, in quality inspection and blocked.
type MrpStockRow struct {
	Location                  string
	Unrestricted, QI, Blocked MrpQuantity
}

// MrpRunRow is a planning run in a list: its plant and company, its
// status, the day it planned on (nil until it completed), what it planned
// and proposed (nil until it completed), when it was started and by whom.
type MrpRunRow struct {
	Path              string
	Plant, Company    string
	Status            Label
	RunDate           *time.Time
	Planned, Proposed *int32
	Started           time.Time
	By                Name
}

// MrpPlanDoc is one material plan (getMaterialPlan): its plant, company
// and material, how runs plan it, its lot sizing with the quantities it
// uses, the account its proposals name, its lead time and the days a
// receipt may be due early before a run proposes pushing it out (PushOut,
// nil: none; V462); the material's
// stock at the plant (StockRefusal in its place when it could not be
// read, StockHidden for a person who may not read stock) with the way to
// the stock's page; the plant's latest runs (RunsRefusal likewise) with
// the way to all of them; the ways on (its change, a run of the plant);
// what was just done.
type MrpPlanDoc struct {
	Material, Description string
	Plant, Company        string
	Type, LotSize         Label
	Reorder               MrpQuantity
	FixedLot, MaxStock    MrpQuantity
	MinLot, MaxLot        MrpQuantity
	Rounding              MrpQuantity
	LotDate               Label
	Period                bool
	Account               string
	LeadTime, PushOut     *int32
	Created, Updated      time.Time
	Stock                 []MrpStockRow
	StockPath             string
	StockHidden           bool
	StockRefusal          *Refusal
	Runs                  []MrpRunRow
	RunsPath              string
	RunsRefusal           *Refusal
	Edit, Run             string
	Done                  i18n.Key
}

// MrpPlanForm is the form of a new material plan or of a plan's change:
// the values typed by field with what is wrong with each, the plants to
// choose from and the materials to suggest (a new plan's), the accounts
// to suggest (a change's: the plan's company's), the plan it changes by
// material and plant (a change's), its ETag and the form's own
// idempotency key, and the API's refusal. Barred: the person may not
// plan, and no form is drawn; Unchanged: a change sent as the plan is.
type MrpPlanForm struct {
	Barred          bool
	Unchanged       bool
	Edit            bool
	Action, Back    string
	CSRF, Key, ETag string
	Material, Plant string
	Values          map[string]string
	Errors          map[string]i18n.Key
	Plants          []Option
	Materials       []Option
	Accounts        []Option
	Refusal         *Refusal
	// The pick lists the material and the account are searched in, and
	// the company whose accounts they are: the plan's, a new plan's
	// plant's once it is known ("" before).
	MaterialList, AccountList Lookup
	Company                   string
}

// MrpRunList is the planning runs' list (listMrpRuns): its statuses as
// tabs, the plants to filter by (nil: they could not be listed), a page
// of runs, the next page's path, the way to start one for a person who
// may, and the API's refusal. Invalid: the plant in the address is no
// id.
type MrpRunList struct {
	Tabs      []StatusTab
	Status    string
	Plants    []Option
	Rows      []MrpRunRow
	More, New string
	Refusal   *Refusal
	Invalid   bool
}

// MrpRunLine is what a run counted and proposed of one material, in its
// base unit (Unit): the proposed requisition by number, linked to its
// page for a person who may read requisitions; OrderBy the day it must be
// ordered by (nil: no planned delivery time); PushOut the plan's push-out
// tolerance in days the run proposed by (nil: none).
type MrpRunLine struct {
	Material, Description string
	Unit                  string
	Reorder, Demand       string
	Stock, Receipts       string
	Shortage, Proposed    string
	LotSize               Label
	Lots                  *int32
	OrderBy               *time.Time
	PushOut               *int32
	Requisition           string
	RequisitionPath       string
}

// MrpReplaced is a requisition an earlier run proposed that this run
// cancelled, linked to its page for a person who may read requisitions.
type MrpReplaced struct {
	Requisition, Path, Material string
}

// MrpRunDoc is one planning run (getMrpRun): its plant and company, its
// status and what it planned, the S&OP plan it counted, the problem that
// failed it, its lines, its rescheduling proposals for open receipts
// (mrp_resched.go) and the requisitions it replaced; Queued while it
// waits to be carried out (its page asks for its status again); what was
// just done.
type MrpRunDoc struct {
	ID                string
	Plant, Company    string
	Status            Label
	Queued            bool
	RunDate           *time.Time
	Planned, Proposed *int32
	Replacements      *int32
	SopDemand         bool
	SopPlan           *int32
	Started           time.Time
	By                Name
	Error             *Refusal
	Lines             []MrpRunLine
	Reschedules       []MrpReschedule
	Replaced          []MrpReplaced
	Done              i18n.Key
}

// MrpRunForm is the form that starts a planning run: the plants to
// choose from (the address's chosen; nil: they could not be listed),
// whether the S&OP plan counts as demand, what is wrong with the plant,
// the form's idempotency key and the API's refusal. Barred: the person
// may not start runs.
type MrpRunForm struct {
	Barred     bool
	CSRF, Key  string
	Plants     []Option
	SopDemand  bool
	PlantError i18n.Key
	Refusal    *Refusal
}
