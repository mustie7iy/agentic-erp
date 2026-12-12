package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Sales and operations planning: the plans, one with its lines, its form,
// fixing and submission for approval (batch 120, lane sop; ADR-0084,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Sop.

// SopPlansPath is the S&OP plans' list, NewSopPlanPath the form of a new
// one.
const (
	SopPlansPath   = planningPath + "/sop"
	NewSopPlanPath = SopPlansPath + "/new"
)

// SopPlanPath is an S&OP plan's page.
func SopPlanPath(id string) string { return SopPlansPath + "/" + id }

// The page and decisions under a plan's page, as its routes name them:
// the form that changes its consensus, fixing it and submitting it for
// approval.
const (
	SopEdit   = "edit"
	SopFix    = "fix"
	SopSubmit = "submit"
)

// The fields of the lane's forms: a new review's months, and a line's
// consensus, whose name is FieldSopConsensus followed by the line's key.
const (
	FieldSopMonths    = "months"
	FieldSopConsensus = "consensus:"
)

// SopPlanEditPath is the form that changes a plan's consensus.
func SopPlanEditPath(id string) string { return SopPlanPath(id) + "/" + SopEdit }

// SopPlanActionPath is where a plan's decision posts to.
func SopPlanActionPath(id, verb string) string { return SopPlanPath(id) + "/" + verb }

// SopPlansFor is the list with the query.
func SopPlansFor(q url.Values) string { return listPath(SopPlansPath, q) }

// SopRow is a plan version in the list: its company, its number in the
// company, the day it reviewed on, its horizon and how many lines it has.
type SopRow struct {
	Path        string
	Company     string
	Number      int32
	AsOf        time.Time
	First, Last time.Time
	Lines       int
	Status      Label
}

// SopList is the list (listSopPlans): the statuses as tabs, the companies
// to filter by, a page of versions, the next page's path, the way to a
// new review for a person who may start one, and the API's refusal.
type SopList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []SopRow
	More      string
	New       string
	Refusal   *Refusal
	Invalid   bool
}

// SopLine is a line of a plan: one material group's demand and supply in
// one unit and month, each quantity the API's decimal string in that
// unit.
type SopLine struct {
	Group, Unit, Month string
	Materials          int32
	Forecast, Orders   string
	Opening, Purchases string
	Transports         string
	Proposals          string
	Consensus          string
	Projected          string
}

// SopAction is a decision on a plan, a form of its own: the plan's ETag
// as If-Match and the form's idempotency key.
type SopAction struct {
	Action, CSRF, ETag, Key string
}

// SopPlanPage is one plan version (getSopPlan): its company, number and
// status and where that leaves it, its day and horizon, who fixed it and
// when, its approval request (linked where the person may read it), its
// lines, the person's decisions on it (nil when not offered; Why says why
// none is), what was just done, the API's refusal and its audit trail.
type SopPlanPage struct {
	Company     string
	Number      int32
	Status      Label
	Next        i18n.Key // where a version in its status stands; "" for a status not known
	AsOf        time.Time
	First, Last time.Time
	Months      int32
	FixedAt     *time.Time
	FixedBy     *Name
	Approval    string
	Lines       []SopLine
	Edit        string
	Fix, Submit *SopAction
	Why         i18n.Key
	Done        i18n.Key
	Refusal     *Refusal
	Audit       string
}

// SopForm is a new review's form (createSopPlan): the companies to choose
// from, the months of the horizon as typed, what is wrong with each field
// by its name, and the API's refusal. Barred: the person may not start a
// review, and gets no form.
type SopForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	Months    string
	Errors    map[string]i18n.Key
	Refusal   *Refusal
}

// SopEditLine is a line of the consensus form: its key, what names it
// (group, unit and month), its forecast as the locale writes it, and the
// consensus as typed, with what is wrong with it.
type SopEditLine struct {
	Key, Group, Unit, Month string
	Forecast                string
	Value                   string
	Error                   i18n.Key
}

// SopEditForm changes a draft version's consensus (updateSopPlan): the
// version's company, number and status, its page, the version's ETag as
// If-Match, the form's idempotency key, its lines as typed, what is wrong
// with them as a whole and the API's refusal. Barred: the person may not
// change plans; Closed: the version is not a draft and changes no more,
// so no form.
type SopEditForm struct {
	Barred, Closed bool
	Back           string
	Company        string
	Number         int32
	Status         Label
	CSRF, ETag     string
	Key            string
	Lines          []SopEditLine
	Error          i18n.Key
	Refusal        *Refusal
}
