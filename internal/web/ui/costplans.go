package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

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

// NewPlanCategoryPath is the form of a new plan version,
// UploadPlanLinesPath the form that loads plan lines from a CSV file.
const (
	NewPlanCategoryPath = PlanCategoriesPath + "/new"
	UploadPlanLinesPath = PlanLinesPath + "/upload"
)

// The actions on a plan version, each a segment after its path: lock and
// unlock it (lockPlanCategory, unlockPlanCategory), and the form that
// copies its plan into another version (copyPlanCategory).
const (
	CostPlanLock   = "lock"
	CostPlanUnlock = "unlock"
	CostPlanCopy   = "copy"
)

// CostPlanCopyPath is the form that copies a plan version's plan.
func CostPlanCopyPath(id string) string { return PlanCategoryPath(id) + "/" + CostPlanCopy }

// PlanLinesFor is the plan lines' list as the query filters it; the
// version's page and the forms' answers lead to it.
func PlanLinesFor(q url.Values) string { return listPath(PlanLinesPath, q) }

// NewPlanLinesFor and UploadPlanLinesFor are the two ways of planning
// lines, for the version (FieldPlanVersion) and the company
// (FieldCompany) the query names.
func NewPlanLinesFor(q url.Values) string { return listPath(NewPlanLinesPath, q) }

func UploadPlanLinesFor(q url.Values) string { return listPath(UploadPlanLinesPath, q) }

// PlanCategoriesFor is the versions' list as the query filters it.
func PlanCategoriesFor(q url.Values) string { return listPath(PlanCategoriesPath, q) }

// The lane's fields, by the names its forms and filters send them under;
// the company, the year and the version are FieldCompany, FieldYear and
// FieldPlanVersion. A center is typed by its code and an account by its
// number, as in SAP; a batch is named by its id.
const (
	FieldCostPlanCode         = "code"
	FieldCostPlanName         = "name"
	FieldCostPlanBatch        = "plan_batch_id"
	FieldCostPlanBatchKey     = "batch_key"
	FieldCostPlanCostCenter   = "cost_center"
	FieldCostPlanProfitCenter = "profit_center"
	FieldCostPlanAccount      = "account"
	FieldCostPlanTarget       = "target_plan_category_id"
	FieldCostPlanPercentage   = "percentage"
	FieldCostPlanReplace      = "replace"
)

// The fields of a line of the batch form, each sent once a line.
const (
	FieldCostPlanLineCost    = "line_cost_center"
	FieldCostPlanLineProfit  = "line_profit_center"
	FieldCostPlanLineAccount = "line_account"
	FieldCostPlanLinePeriod  = "line_period"
	FieldCostPlanLineAmount  = "line_amount"
	FieldCostPlanLineRemove  = "line_remove"
)

// CostPlanLineFields are a line's fields in the form's order.
var CostPlanLineFields = []string{FieldCostPlanLineCost, FieldCostPlanLineProfit, FieldCostPlanLineAccount, FieldCostPlanLinePeriod,
	FieldCostPlanLineAmount}

// CostPlanRow is a plan version as the list shows it: its code and name,
// whether it is locked, and when it was last changed.
type CostPlanRow struct {
	Path, Code, Name string
	Locked           bool
	Updated          time.Time
}

// CostPlanList is the plan versions' list: the code typed and what is
// wrong with it, a page of versions and the next page's address, the
// way to a new version ("" for a person who may not create one), and
// the API's refusal in the table's place.
type CostPlanList struct {
	Code      string
	CodeError i18n.Key
	Rows      []CostPlanRow
	More, New string
	Refusal   *Refusal
}

// CostPlanLineRow is a plan line as a table shows it: its period, its
// version's code, its cost or profit center and account by code (or
// number) and name, each "" where it has none, its amount and quantity
// as the API wrote them.
type CostPlanLineRow struct {
	Period                   int32
	Version                  string
	CostCenter, ProfitCenter string
	Account                  string
	Amount                   Money
	Quantity, Unit           string
}

// CostPlanFilters are the plan lines' filters as chosen: the companies to
// choose from (nil: none could be listed), the year, the versions (nil:
// none could be listed), the codes typed, the batch (an id, kept and
// shown as a notice), and what is wrong with each field by its name.
type CostPlanFilters struct {
	Companies, Versions            []Option
	Year, CostCenter, ProfitCenter string
	Account, Batch                 string
	Errors                         map[string]i18n.Key
	Picks                          CostPlanPicks
}

// CostPlanLines is the plan lines' list: its filters, a page of lines and
// the next page's address, the two ways of planning lines ("" for a
// person who may not), the address of every line when a batch's alone
// are shown, what was just done, and what takes the table's place: no
// company to plan in, a filter that is wrong, or the API's refusal.
type CostPlanLines struct {
	Filters     CostPlanFilters
	Rows        []CostPlanLineRow
	More        string
	New, Upload string
	AllLines    string
	Done        i18n.Key
	NoCompany   bool
	Wrong       bool
	Refusal     *Refusal
}

// CostPlanAction is a plan version's lock or unlock: a real form with
// the version's ETag as If-Match and its own idempotency key.
type CostPlanAction struct {
	Action, CSRF, ETag, Key string
}

// CostPlanLinks are the pages a plan version leads to, each "" where the
// person may not use it: its lines in the full list, the two ways of
// planning lines in it, the copy of its plan, and its audit history.
type CostPlanLinks struct {
	Lines, New, Upload, Copy, Audit string
}

// CostPlanPage is a plan version's page: what the API says of it, the
// first page of its lines in the company and year chosen (with the
// API's refusal in their place), its lock or unlock or why there is
// none, the pages it leads to, what was just done and the API's refusal
// of what was asked.
type CostPlanPage struct {
	ID, Code, Name string
	Locked         bool
	Updated        time.Time
	Filters        CostPlanFilters
	Lines          []CostPlanLineRow
	LinesMore      string
	LinesError     *Refusal
	NoCompany      bool
	Lock, Unlock   *CostPlanAction
	Why            i18n.Key
	Links          CostPlanLinks
	Done           i18n.Key
	Refusal        *Refusal
}

// CostPlanForm is the form of a new plan version: what was typed by
// field, what is wrong with each and the API's refusal. Barred: the
// person may not create plan versions.
type CostPlanForm struct {
	CSRF, Key string
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
	Barred    bool
}

// CostPlanCopyForm is the form that copies a plan version's plan of a
// company and year into another version, scaled by a percentage: the
// version copied and its ETag, the versions it may go to and the
// companies, what was typed and what is wrong with it, and the API's
// refusal. Replace: the target has a plan of the company and year, so
// the form asks to replace it, the dangerous kind. Barred: the person
// may not copy plans; NoTarget: there is no other version to copy to.
type CostPlanCopyForm struct {
	ID, Code, Name     string
	CSRF, Key, ETag    string
	Targets, Companies []Option
	Values             map[string]string
	Errors             map[string]FormSaid
	Years              Lookup
	Refusal            *Refusal
	Replace            bool
	Barred, NoTarget   bool
}

// CostPlanBatchLine is a line of the batch form: its number, what was
// typed by field and what is wrong with each.
type CostPlanBatchLine struct {
	No     int
	Values map[string]string
	Errors map[string]FormSaid
}

// CostPlanBatchForm is the form that plans lines by batch. Without a
// company it asks for one first (Companies, a GET form), so that the
// amounts are typed knowing its currency; with one it names the company
// and its currency, and holds the version and year chosen, the lines
// typed, what is wrong with them, the accounts and cost centers it
// suggests and the API's refusal. Its batch key is made once for the
// form and kept while it is drawn again. Barred: the person may not plan;
// NoCompany: there is no company to plan in.
type CostPlanBatchForm struct {
	Companies                      []Option
	Company, CompanyName, Currency string
	CSRF, Key, BatchKey            string
	Versions                       []Option
	Year                           string
	Errors                         map[string]FormSaid
	Lines                          []CostPlanBatchLine
	LinesError                     i18n.Key
	CanAdd                         bool
	Accounts, Centers              []Option
	Picks                          CostPlanPicks
	Refusal                        *Refusal
	Barred, NoCompany              bool
}

// CostPlanUploadRow is a row of a file the API refused: the file's line
// number, its column and the API's reason.
type CostPlanUploadRow struct {
	Row, Column, Reason string
}

// CostPlanUploadForm is the form that loads plan lines from a CSV file:
// the companies and versions to choose from, the year, the batch key made
// once for the form, what is wrong with each field, whether a file was
// sent (a browser keeps none across a page), the API's refusal and the
// rows it names. Barred: the person may not plan.
type CostPlanUploadForm struct {
	CSRF, Key, BatchKey string
	Companies, Versions []Option
	Year                string
	Years               Lookup
	Errors              map[string]FormSaid
	Again               bool
	Refusal             *Refusal
	Rows                []CostPlanUploadRow
	Barred              bool
}
