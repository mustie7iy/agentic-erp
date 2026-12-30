package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// The close cockpit: the period closes with their tasks and sign-off, and the accrual proposals (batch 117, lane closing; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Closing.

// ClosingPath is the period closes' list (the close cockpit).
const ClosingPath = "/closing"

// AccrualsPath is the accrual proposals' list.
const AccrualsPath = "/accruals"

// The cockpit's other paths: a close's page is under ClosingPath, the
// start of a close is posted under the list and a close's decisions under
// its page, so a sign-in again comes back to the page (its path's
// parent); the person's tasks across the closes; a close's variances.
const (
	ClosingStartPath = ClosingPath + "/start"
	ClosingTasksPath = ClosingPath + "/tasks"
	VariancesSuffix  = "/variances"
)

// The decisions on a close and its tasks, and on an accrual proposal, by
// the verb of their route.
const (
	TaskComplete  = "complete"
	TaskCheck     = "check"
	TaskReopen    = "reopen"
	CloseSignOff  = "sign-off"
	AccrualReject = "reject"
	// TaskAssign assigns a task of a period's or a year's close.
	TaskAssign = "assign"
)

// The cockpit's fields besides those of the other screens: the period to
// close, whose tasks a worklist shows, the task of a close a page or a
// form is about, a variance report's basis and which of its rows, and
// the close an accruals' list is of.
const (
	FieldFiscalPeriod = "fiscal_period"
	FieldAssignee     = "assignee"
	FieldTask         = "task"
	FieldBasis        = "basis"
	FieldRows         = "rows"
	FieldClose        = "close_id"
	FieldAssigneeID   = "assignee_id"
)

// A variance report's rows: all (""), those that need a comment, those
// not explained.
const (
	RowsRequiring   = "requires_comment"
	RowsUnexplained = "unexplained"
)

// A worklist's choices that are no API value: everyone's tasks, and tasks
// in every status.
const (
	AssigneeAll = "all"
	StatusAll   = "all"
)

// TaskAnchor is the id of the part of a close's page that is about one
// task, where a task's link goes.
const TaskAnchor = "task"

// ClosingFor is the closes' list with the query, "" values left out.
func ClosingFor(q url.Values) string { return listPath(ClosingPath, q) }

// ClosingTasksFor is the tasks' list with the query.
func ClosingTasksFor(q url.Values) string { return listPath(ClosingTasksPath, q) }

// AccrualsFor is the accrual proposals' list with the query.
func AccrualsFor(q url.Values) string { return listPath(AccrualsPath, q) }

// CloseFilters are the closes' list's filters as chosen.
type CloseFilters struct {
	Status    string
	Companies []Option // nil: the companies could not be listed
	Year      string
	YearError i18n.Key
	Years     Lookup // the fiscal years of the company chosen, or of every company offered
}

// CloseRow is one period close of the list, with its tasks' counts as the
// API gives them.
type CloseRow struct {
	Path                 string
	Year, Period         int32
	Company              string
	PeriodEnd            time.Time
	Status               Label
	Total, Done, Overdue int32
	SignedOffBy          string
	SignedOffAt          *time.Time
}

// CloseStartForm starts a close (createPeriodClose): the company, the
// fiscal year and the period, with what is wrong with each.
type CloseStartForm struct {
	CSRF, Key                            string
	Companies                            []Option
	Year, Period                         string
	CompanyError, YearError, PeriodError i18n.Key
	Years, Periods                       Lookup // the fiscal years of the company shown, and the numbers of its periods
}

// CloseList is the period closes: by status, filtered, a page at a time,
// with the start of a close for a person who may manage closes.
type CloseList struct {
	Tabs         []StatusTab
	Filters      CloseFilters
	Rows         []CloseRow
	More         string
	Start        *CloseStartForm
	StartRefusal *Refusal
	Refusal      *Refusal
	Invalid      bool
}

// TaskFilters are a worklist's filters as chosen.
type TaskFilters struct {
	Assignee  string // "" the person's own, AssigneeAll everyone's
	Status    string // "" open, "done", StatusAll
	Companies []Option
}

// TaskRow is one task of a close: in a worklist, with its close, and in
// its close's checklist.
type TaskRow struct {
	Path         string // its close's page, the task chosen
	Code, Name   string
	Company      string
	Year, Period int32
	Kind         Label
	Due          time.Time
	Status       Label
	Overdue      bool
	Blocked      bool
	Assignee     string
	Selected     bool
}

// TaskList is the tasks across the closes: the person's own or
// everyone's, a page at a time.
type TaskList struct {
	Views   []StatusTab
	Filters TaskFilters
	Rows    []TaskRow
	More    string
	Refusal *Refusal
	Invalid bool
}

// CloseLedger is a ledger a close covers, with its period's posting
// status now and the period's page.
type CloseLedger struct {
	Name    string
	Leading bool
	Status  Label
	Path    string // "" for a person who may not read periods
}

// Finding is one thing a check found: what, a note on it, its amount and
// its page, each where the check gives one.
type Finding struct {
	Name   string
	Note   Label
	Amount *Money
	Path   string
}

// CheckResult is a check task's latest result, as the API recorded it.
type CheckResult struct {
	Passed   bool
	At       time.Time
	By       string
	Summary  string // the API's sentence: data
	Count    *int32 // how many it found, where it says; Found holds the first of them
	Found    []Finding
	Warnings []string
}

// TaskForm is one decision on a task (ADR-0052 §7): the close's ETag as
// If-Match, a fresh idempotency key, the task's code, and the note or
// reason the person typed with its error.
type TaskForm struct {
	Verb, Action, CSRF, ETag, Key, Task string
	Text                                string
	TextError                           i18n.Key
	Primary                             bool
}

// TaskDetail is the task of a close the page is about: what it is, who
// did it, its check's result, and the person's decisions on it or why
// there are none.
type TaskDetail struct {
	Code, Name  string
	Kind        Label
	Check       *Label // the check a check task runs
	Due         time.Time
	Status      Label
	Overdue     bool
	DependsOn   []string
	BlockedBy   []string
	Assignee    string
	CompletedBy string
	CompletedAt *time.Time
	Note        string
	Result      *CheckResult
	Forms       []TaskForm
	Why         i18n.Key
	Assign      *AssignForm // nil: not offered
}

// AssignForm assigns a close's task to a person, or to no one
// (updateCloseTask, updateYearCloseTask): the close's ETag as If-Match, a
// fresh idempotency key, the task (Task, or one of Tasks to choose) and
// the people to choose from, with what is wrong with the choice.
type AssignForm struct {
	Action, CSRF, ETag, Key string
	Task                    string   // the task's code, when the form is about one
	Tasks                   []Option // the tasks to choose from, when it is not
	People                  []Option
	Unassigned              bool // "no one" is the choice
	Error                   i18n.Key
}

// SignOffForm signs a close off, with an optional note.
type SignOffForm struct {
	Action, CSRF, ETag, Key string
	Text                    string
	TextError               i18n.Key
	Primary                 bool
}

// SignOffView is a sign-off as recorded: who, when, the note and the
// ledgers whose periods it locked.
type SignOffView struct {
	By     string
	At     time.Time
	Note   string
	Locked []string
}

// CloseHeader is a close's summary, on its page and its variances'.
type CloseHeader struct {
	Year, Period         int32
	Company              string
	Status               Label
	PeriodEnd            time.Time
	ReadDate             time.Time
	TimeZone             string
	Total, Done, Overdue int32
	Tabs                 []StatusTab
}

// ClosePage is one period close: its summary, the task the page is about,
// its checklist, its sign-off and sign-offs, the ledgers it covers, a
// notice of what was just done and the API's refusal of what was asked.
type ClosePage struct {
	Header   CloseHeader
	Task     *TaskDetail
	Tasks    []TaskRow
	SignOff  *SignOffForm
	Why      i18n.Key // why no sign-off is offered
	SignOffs []SignOffView
	Ledgers  []CloseLedger
	Accruals string // the close's accrual proposals
	Audit    string
	Done     i18n.Key
	Failed   bool // what was done is a check that did not pass
	Refusal  *Refusal
}

// VarianceRow is a row of a variance report, its figures as the API
// gives them.
type VarianceRow struct {
	Number, Name                 string
	Actual, Comparison, Variance Money
	Percent                      string // "" when the comparison is zero
	Requires, Explained, Stale   bool
	Comment                      string
	CommentBy                    Name
	Proposed                     int32
	Comments                     string // the row's comments; "" for none
	Explain                      string // the report with the row chosen to explain; "" when the person may not
}

// VarianceReport is a page of a close's variance report against a basis,
// with what it compares and the whole report's totals.
type VarianceReport struct {
	Ledger                       string
	CompareYear, ComparePeriod   int32
	Plan                         string // the plan category, for the plan basis
	Threshold                    Money
	ThresholdPercent             string
	Actual, Comparison, Variance Money
	Count, Requiring, Explained  int32
	Rows                         []VarianceRow
	More                         string
}

// VariancePage is a close's variance report: the basis and rows chosen,
// the report or the API's refusal of it.
type VariancePage struct {
	Header  CloseHeader
	Action  string // the report's own path, which its filters are sent to
	Back    string // the close's page
	Basis   string // the basis asked for: one the API names, or as the address gives it
	Rows    string // "", RowsRequiring or RowsUnexplained
	Report  *VarianceReport
	Refusal *Refusal
	Invalid bool
	Comment *VarCommentForm // the comment on the row chosen; nil: none chosen
	Done    i18n.Key
}

// AccrualFilters are the accrual proposals' list's filters as chosen.
type AccrualFilters struct {
	Status    string
	Companies []Option
	Close     string // the close the list is of; "" for every close
}

// AccrualRow is one accrual proposal of the list.
type AccrualRow struct {
	Path, Description string
	Company           string
	Year, Period      int32
	Account           string
	Supplier          string
	Amount            Money
	Status            Label
	Agent             string
	Modified          bool
}

// AccrualTotal is the filtered proposals of one status and currency,
// summed by the API.
type AccrualTotal struct {
	Status   Label
	Count    int32
	Amount   Money
	Posted   *Money
	Modified int32
}

// AccrualList is the accrual proposals: by status, filtered, a page at a
// time, with the API's totals.
type AccrualList struct {
	Tabs    []StatusTab
	Filters AccrualFilters
	Rows    []AccrualRow
	Totals  []AccrualTotal
	More    string
	Close   string // the page of the close the list is of
	Refusal *Refusal
	Invalid bool
}

// Evidence is a document an accrual proposal rests on.
type Evidence struct {
	Kind     Label
	Number   string
	Supplier string
	Path     string // "" where the workspace has no page for it
}

// RejectForm rejects an accrual proposal, with the reason it needs.
type RejectForm struct {
	Action, CSRF, ETag, Key string
	Text                    string
	TextError               i18n.Key
}

// AccrualPage is one accrual proposal: what the agent proposed and why,
// what it rests on, where it stands and what happens next, as the API
// tells it, and its rejection for a person who may decide.
type AccrualPage struct {
	Description, Reason     string
	Status                  Label
	Company                 string
	Year, Period            int32
	Close                   string
	Agent                   string
	Account, AccrualAccount string
	CostCenter, Profit      string
	Supplier                string
	Amount                  Money
	Posting                 time.Time
	Evidence                []Evidence
	Next                    i18n.Key // what happens next in its status; "" for a status the workspace does not know
	Parked                  string   // its parked entry's page
	Entry, EntryNumber      string   // its journal entry, once posted
	Reversal, ReversalNo    string   // the entry that reversed it
	Posted                  *Money
	Modified                bool
	DecidedBy               string
	DecidedAt               *time.Time
	DecisionReason          string
	Reject                  *RejectForm
	Why                     i18n.Key
	Audit                   string
	Session                 string // the agent's session, for a person who may read it
	Done                    i18n.Key
	Refusal                 *Refusal
}
