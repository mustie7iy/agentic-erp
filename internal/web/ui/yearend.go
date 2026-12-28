package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Year-end: the year closes with their tasks and sign-off, and the balance carry-forwards (batch 117, lane yearend; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with YearEnd. The year closes'
// list is yearend_list.go, a year close's page yearend_close.go, the
// carry-forwards yearend_carry.go.

// YearEndPath is the year closes' list.
const YearEndPath = "/year-end"

// CarryForwardsPath is the balance carry-forward runs' list, reached from
// the year closes' list: it has no row of its own in the navigation.
const CarryForwardsPath = "/carry-forwards"

// The lists' forms are posted under their list, and a year close's under
// its page, so a sign-in again comes back to the page the form is on.
const (
	YearEndStartPath = YearEndPath + "/start"
	CarryRunPath     = CarryForwardsPath + "/run"
)

// YearEndSignOff is the route of a year close's sign-off, under its page.
const YearEndSignOff = CloseSignOff

// FieldYearTask names the task a year close's form acts on, by its code.
const FieldYearTask = FieldTask

// The actions on a year close's task, by the verb of their route.
const (
	YearTaskComplete = TaskComplete
	YearTaskCheck    = TaskCheck
	YearTaskReopen   = TaskReopen
)

// YearClosesPath is the year closes' list with the query, "" values left
// out.
func YearClosesPath(q url.Values) string { return listPath(YearEndPath, q) }

// CarryForwardsFor is the carry-forward runs' list with the query, ""
// values left out.
func CarryForwardsFor(q url.Values) string { return listPath(CarryForwardsPath, q) }

// YearEndFilters are a year-end list's filters as chosen: the status (the
// tabs'), the company and the fiscal year.
type YearEndFilters struct {
	Status    string
	Companies []Option // nil: the companies could not be listed, so no choice is offered
	Year      string
	YearError i18n.Key
	Years     Lookup // the fiscal years of the company chosen, or of every company offered
}

// YearEndStart is a year-end list's form: the start of a year close
// (createYearClose), or the run of a carry-forward
// (runBalanceCarryForward). Both take a company and a fiscal year and a
// fresh idempotency key, and hold what was sent and what is wrong.
type YearEndStart struct {
	CSRF         string
	Key          string
	Companies    []Option
	Year         string
	CompanyError i18n.Key
	YearError    i18n.Key
	Years        Lookup // the fiscal years of the company shown
}

// YearCloseRow is one year close of the list: its company as the API
// names it, its tasks' counts as the API counts them.
type YearCloseRow struct {
	Path        string
	CompanyCode string
	Company     string
	Year        int32
	YearEnd     time.Time
	Status      Label
	Done, Total int32
	Overdue     int32
	SignedOffBy string // "" while it is open
	SignedOffAt *time.Time
}

// YearCloseList is the year closes: the status tabs, the filters, the
// start of a year close for a person who may manage closes, a page of
// closes with the next page's path, and the API's refusals.
type YearCloseList struct {
	Tabs          []StatusTab
	Filters       YearEndFilters
	Start         *YearEndStart
	StartRefusal  *Refusal
	Rows          []YearCloseRow
	More          string
	Refusal       *Refusal
	Invalid       bool
	CarryForwards string // the carry-forward runs' list; "" when the person may not read entries
}

// YearEndPeriod is one posting period of a ledger a year close covers,
// with its posting status now.
type YearEndPeriod struct {
	Path    string // the period's page; "" when the person may not read periods
	Period  int32
	Special bool
	Status  Label
}

// YearEndLedger is a ledger a year close covers, by code and name, with
// its periods of the year.
type YearEndLedger struct {
	Ledger  string
	Leading bool
	Periods []YearEndPeriod
}

// YearEndCheck is what a check task's check found when it last ran: the
// summary is the API's sentence.
type YearEndCheck struct {
	Passed  bool
	At      time.Time
	By      string
	Summary string
}

// YearEndForm is one action on a year close (ADR-0052 §7): a task's
// completion, check or reopening, or the close's sign-off, with the
// close's ETag as If-Match, a fresh idempotency key, and the note or
// reason the person typed with its error.
type YearEndForm struct {
	ID        string // the form's field and button are named after it
	Verb      string
	Action    string
	Task      string // the task's code; "" for the sign-off
	CSRF      string
	ETag      string
	Key       string
	Text      string
	TextError i18n.Key
}

// YearEndTask is one task of a year close's checklist: its name is the
// template's, its people as the API names them.
type YearEndTask struct {
	Code        string
	Seq         int32
	Name        string
	Kind        Label
	DueOn       time.Time
	Status      Label
	Overdue     bool
	BlockedBy   []string // the codes of the tasks it waits for
	Assignee    string
	CompletedBy string
	CompletedAt *time.Time
	Note        string
	Result      *YearEndCheck
	Actions     []YearEndForm
}

// YearEndSignOffRow is one sign-off of a year close.
type YearEndSignOffRow struct {
	By   string
	At   time.Time
	Note string
}

// YearClosePage is one year close: its summary, its checklist with the
// person's actions on each task, the ledgers it covers, its sign-offs and
// the sign-off's form, a notice of what was just done and the API's
// refusal of what was asked.
type YearClosePage struct {
	CompanyCode   string
	Company       string
	Year          int32
	YearEnd       time.Time
	Status        Label
	Done, Total   int32
	Overdue       int32
	ReadDate      time.Time
	TimeZone      string
	SignedOffBy   string
	SignedOffAt   *time.Time
	Tasks         []YearEndTask
	Ledgers       []YearEndLedger
	SignOffs      []YearEndSignOffRow
	SignOff       *YearEndForm // nil: not offered
	Assign        *AssignForm  // nil: not offered
	Why           i18n.Key     // why nothing is offered; "" when something is
	DoneNotice    i18n.Key
	Refusal       *Refusal
	CarryForwards string // the carry-forward runs of its company and year; "" when the person may not read entries
	Audit         string // its audit history; "" when the person may not read the audit trail
}

// yearEndSpecs are what the actions on a year close ask, as a period
// close's (taskSpec); the sign-off is the page's primary action.
var yearEndSpecs = map[string]taskSpec{
	YearTaskComplete: {Button: i18n.YearEndCompleteButton, Hint: i18n.YearEndCompleteHint, Text: i18n.YearEndNote, TextHint: i18n.YearEndNoteHint},
	YearTaskCheck:    {Button: i18n.YearEndCheckButton, Hint: i18n.YearEndCheckHint},
	YearTaskReopen: {Button: i18n.YearEndReopenButton, Hint: i18n.YearEndReopenHint, Text: i18n.YearEndReopenReason, TextHint: i18n.ActionReasonHint,
		Required: true},
	YearEndSignOff: {Button: i18n.YearEndSignOffButton, Hint: i18n.YearEndSignOffHint, Text: i18n.YearEndNote, TextHint: i18n.YearEndNoteHint, Primary: true},
}

// YearEndRequires reports whether the action needs a reason: a task's
// reopening alone (ReasonInput).
func YearEndRequires(verb string) bool { return yearEndSpecs[verb].Required }

// CarryRow is one carry-forward run of the list.
type CarryRow struct {
	Path        string
	CompanyCode string
	Company     string
	Ledger      string
	From, To    int32
	Status      Label
	Stale       bool
	Basis       Label
	Result      Money // the year's result in local currency, debit positive
	Rows        int32
	RunBy       string
	RunAt       time.Time
}

// CarryList is the carry-forward runs: the status tabs, the filters, the
// run of a year for a person who may run it, a page of runs with the next
// page's path, a notice of the run just made and the API's refusals.
type CarryList struct {
	Tabs       []StatusTab
	Filters    YearEndFilters
	Run        *YearEndStart
	RunRefusal *Refusal
	Rows       []CarryRow
	More       string
	DoneNotice i18n.Key
	Refusal    *Refusal
	Invalid    bool
}

// CarryOpened is a period opened since a run read it, which makes the
// run stale.
type CarryOpened struct {
	Ledger string
	Year   int32
	Period int32
}

// CarryTotal is a run's figures of one transaction currency, as the API
// totals them: the year's result and the rows' debits and credits, in
// transaction and in local currency.
type CarryTotal struct {
	Currency                    string
	Result, Debit, Credit       Money
	ResultLC, DebitLC, CreditLC Money
}

// CarryBalance is one row of a run: an opening balance of the next year.
type CarryBalance struct {
	Number, Name string
	Type         Label
	Kind         Label
	Amount       Money
	AmountLC     Money
	AmountGC     Money
}

// CarryPage is one carry-forward run: its summary, the periods that make
// it stale, its totals, and a page of its rows or the API's refusal to
// list them.
type CarryPage struct {
	CompanyCode   string
	Company       string
	Ledger        string
	From, To      int32
	Status        Label
	Stale         bool
	Opened        []CarryOpened
	Basis         Label
	ChainedFrom   string // the previous year's run's page; "" for none
	Retained      string // the retained earnings account's number and name
	SupersededBy  string // the later run's page; "" while current
	SupersededAt  *time.Time
	Rows          int32
	RunBy         string
	RunAt         time.Time
	ResultLC      Money
	ResultGC      Money
	DebitLC       Money
	CreditLC      Money
	DebitGC       Money
	CreditGC      Money
	Totals        []CarryTotal
	Balances      []CarryBalance
	BalancesMore  string
	BalancesError *Refusal
	Back          string // the runs of its company and year
	Audit         string // its audit history; "" when the person may not read the audit trail
}
