package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Cost centers (batch 121, lane centers; ADR-0050, ADR-0085): the lane's
// views, each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with Center. Every
// request but a change of the texts is a center change that waits in
// Approvals: the page links to it by CenterChangePath (lane hierarchies').

// CostCentersPath is the cost centers' list, NewCostCenterPath the form of
// a new one.
const (
	CostCentersPath   = "/cost-centers"
	NewCostCenterPath = CostCentersPath + "/new"
)

// CostCenterPath is a cost center's page.
func CostCenterPath(id string) string { return CostCentersPath + "/" + id }

// CostCenterEditPath is the form that changes a cost center's texts.
func CostCenterEditPath(id string) string { return CostCenterRequestPath(id, CenterEdit) }

// The forms of a cost center, each a segment after its path: its texts
// (updateCostCenter, which needs no approval), and the requests that wait
// for a controller's approval: a new validity (redateCostCenter), its
// locks (lockCostCenter) and another profit center or category
// (moveCostCenter).
const (
	CenterEdit   = "edit"
	CenterRedate = "redate"
	CenterLock   = "lock"
	CenterMove   = "move"
)

// CostCenterRequestPath is the form verb of a cost center.
func CostCenterRequestPath(id, verb string) string { return CostCenterPath(id) + "/" + verb }

// CostCentersFor is the cost centers' list as the query filters it.
func CostCentersFor(q url.Values) string { return listPath(CostCentersPath, q) }

// NewCostCenterFor is the form of a new cost center in the company (its
// id; "" asks for one first).
func NewCostCenterFor(company string) string {
	return listPath(NewCostCenterPath, url.Values{FieldCompany: {company}})
}

// The cost center forms' fields, by the names they are posted under; the
// company is FieldCompany, the profit center FieldProfitCenter. The list
// filters by FieldCenterCode and FieldStatus.
const (
	FieldCenterCode        = "code"
	FieldCenterName        = "name"
	FieldCenterDescription = "description"
	FieldCenterResponsible = "responsible"
	FieldCenterCategory    = "category"
	FieldCenterFrom        = "valid_from"
	FieldCenterTo          = "valid_to"
	FieldCenterOpenEnd     = "open_ended"
	FieldCenterNode        = "standard_node_id"
	FieldCenterReason      = "reason"
	FieldCenterLockCost    = "lock_actual_cost"
	FieldCenterLockRevenue = "lock_actual_revenue"
	FieldCenterLockPlan    = "lock_plan"
)

// The choices of a lock's flag (left as it is, set, cleared) and of a
// move's profit center besides one of the company's (left as it is, or
// none).
const (
	CenterKeep     = ""
	CenterSet      = "lock"
	CenterClear    = "unlock"
	CenterNoProfit = "none"
)

// CenterStatusAll is the list's view of every status; it opens on the
// active cost centers (status "").
const CenterStatusAll = "all"

// CenterRow is a cost center as the list shows it: its page, code, name,
// company and person responsible, its status in words and as the API
// wrote it (its tone), its validity (zero: none yet, or open-ended) and
// whether a change of it waits for approval.
type CenterRow struct {
	Path, Code, Name, Company, Responsible string
	Status                                 Label
	State                                  string
	From, To                               time.Time
	Pending                                bool
}

// CenterList is the cost centers' list: its status tabs, the companies
// to choose from (nil: none offered), the code typed, a page of rows and
// the next page's address, the way to a new one ("" for a person who may
// not request one), and what takes the table's place: a filter that is
// not valid, or the API's refusal.
type CenterList struct {
	Tabs      []StatusTab
	Companies []Option
	Status    string
	Code      string
	Rows      []CenterRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// CenterPeriod is one of a cost center's periods: from and to (zero:
// open-ended), its category, its profit center by code ("" none) and its
// three locks.
type CenterPeriod struct {
	From, To                        time.Time
	Category, Profit                string
	LockCost, LockRevenue, LockPlan bool
}

// CenterHierarchyPath is where the cost center sits in one hierarchy:
// the hierarchy's code and page, whether it is the standard one, and the
// nodes from the root to the center's by code.
type CenterHierarchyPath struct {
	Hierarchy, Path string
	Standard        bool
	Nodes           []string
}

// CenterChange is a change of the cost center as its page lists it: the
// change's page, its approval request's ("" none, or not for the
// person), its kind and status in words and as the API wrote it, when it
// was asked for, why, and when it was applied (zero: not yet).
type CenterChange struct {
	Path, Approval string
	Kind, Status   Label
	State          string
	At, Applied    time.Time
	Reason         string
}

// CenterRequests are the ways to the cost center's forms, each "" where
// the person may not use it or the center's state does not take it, and
// why the requests are not offered.
type CenterRequests struct {
	Edit, Redate, Lock, Move string
	Why                      i18n.Key
}

// CenterPage is a cost center's page: what the API says of it, its
// company's name, its periods, the change that waits for approval
// (Pending, nil when none: only its page and its approval request's),
// its hierarchy paths and its changes a page at a time
// (each with the API's refusal in its place), its requests, its audit
// history's page, what was just done and the API's refusal.
type CenterPage struct {
	Code, Name, Description, Responsible, Company string
	Status                                        Label
	State                                         string
	From, To                                      time.Time
	Periods                                       []CenterPeriod
	Pending                                       *CenterChange
	Paths                                         []CenterHierarchyPath
	PathsMore                                     string
	PathsError                                    *Refusal
	Changes                                       []CenterChange
	ChangesMore                                   string
	ChangesError                                  *Refusal
	Requests                                      CenterRequests
	Audit                                         string
	Done                                          i18n.Key
	Refusal                                       *Refusal
}

// CenterForm is the form of a new cost center. Without a company it asks
// for one first (Companies, a GET form), so that its profit centers and
// its date are the company's; with one it names the company. It holds the
// profit centers and the standard hierarchy's nodes to choose from (nil:
// none could be listed), what was typed by field, what is wrong with
// each, and the API's refusal. Barred: the person may not request cost
// centers; NoCompany: there is no company to choose.
type CenterForm struct {
	CSRF, Key            string
	Company, CompanyName string
	Companies            []Option
	Profits, Nodes       []Option
	Categories           Lookup
	Values               map[string]string
	Errors               map[string]i18n.Key
	Refusal              *Refusal
	Barred, NoCompany    bool
}

// CenterRequestForm is one of a cost center's forms (Verb: CenterEdit,
// CenterRedate, CenterLock or CenterMove): the center by its id, code and
// name, a real form with the center's ETag as If-Match and its own
// idempotency key, the profit centers a move chooses from (nil: none
// could be listed), what was typed by field, what is wrong with each and
// the API's refusal. Barred: the person may not change cost centers.
type CenterRequestForm struct {
	Verb, ID, Code, Name string
	CSRF, ETag, Key      string
	Profits              []Option
	Categories           Lookup
	Values               map[string]string
	Errors               map[string]i18n.Key
	Refusal              *Refusal
	Barred               bool
}
