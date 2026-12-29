package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Lease contracts and lease runs (batch 122, lane leases; ADR-0073,
// ADR-0085): the lane's views, each a Go function that fills a ds page
// template inside Screen (README.md). The texts are the i18n keys that
// begin with Lease. The contracts' list is in leases_list.go, a contract's
// page in leases_doc.go, its forms in leases_form.go, the runs in
// leases_runs.go and the liability's split in leases_split.go.

// LeasesPath is the lease contracts' list, LeaseRunsPath the lease runs'.
const (
	LeasesPath    = "/leases"
	LeaseRunsPath = "/lease-runs"
)

// LeasePath is a lease contract's page.
func LeasePath(id string) string { return LeasesPath + "/" + id }

// LeaseRunPath is a lease run's page.
func LeaseRunPath(id string) string { return LeaseRunsPath + "/" + id }

// NewLeasePath is the form of a new lease contract, NewLeaseRunPath the
// form that runs a period, LeaseSplitPath the lease liability's split
// into current and non-current at a key date.
const (
	NewLeasePath    = LeasesPath + "/new"
	NewLeaseRunPath = LeaseRunsPath + "/new"
	LeaseSplitPath  = "/lease-liability-split"
)

// The segments after a contract's id in the routes' patterns: its
// correction's form and its activation.
const (
	LeaseEdit     = "edit"
	LeaseActivate = "activate"
)

// LeasePart is the contract's page of the segment.
func LeasePart(id, segment string) string { return LeasePath(id) + "/" + segment }

// LeasesFor is the contracts' list with the query.
func LeasesFor(q url.Values) string { return listPath(LeasesPath, q) }

// LeaseRunsFor is the runs' list with the query.
func LeaseRunsFor(q url.Values) string { return listPath(LeaseRunsPath, q) }

// LeaseSplitFor is the split with the query.
func LeaseSplitFor(q url.Values) string { return listPath(LeaseSplitPath, q) }

// NewLeaseFor is the new contract's form with the query (its company).
func NewLeaseFor(q url.Values) string { return listPath(NewLeasePath, q) }

// NewLeaseRunFor is the new run's form with the query (its company).
func NewLeaseRunFor(q url.Values) string { return listPath(NewLeaseRunPath, q) }

// LeaseFor is a contract's page with the query.
func LeaseFor(id string, q url.Values) string { return listPath(LeasePath(id), q) }

// LeaseRunFor is a run's page with the query.
func LeaseRunFor(id string, q url.Values) string { return listPath(LeaseRunPath(id), q) }

// The fields of the lane's filters and forms besides the shared ones
// (FieldCompany, FieldStatus, FieldYear, FieldPeriod, FieldLedger): the
// lessor by its business partner number, the commencement date, the term
// in months, the payment, its frequency and timing, the annual discount
// rate as typed, the cost center by its code, the correction's reason,
// a contract page's tab, the first line a page of lines shows, and the
// split's key date.
const (
	FieldLeaseLessor    = "lessor"
	FieldLeaseStart     = "commencement_date"
	FieldLeaseTerm      = "term_months"
	FieldLeaseAmount    = "payment_amount"
	FieldLeaseFrequency = "payment_frequency"
	FieldLeaseTiming    = "payment_timing"
	FieldLeaseRate      = "annual_discount_rate_percent"
	FieldLeaseCenter    = "cost_center"
	FieldLeaseReason    = "reason"
	FieldLeaseTab       = "tab"
	FieldLeaseFrom      = "from"
	FieldLeaseKeyDate   = "key_date"
)

// LeaseTabSchedule is a contract page's tab of its schedule; the page
// without a tab shows its payments.
const LeaseTabSchedule = "schedule"

// LeaseStatusAll is the list's status that asks for every contract: the
// list without one opens on the active contracts.
const LeaseStatusAll = "all"

// The payments' frequencies and timings the form offers, the API's
// values.
var (
	LeaseFrequencies = []string{"monthly", "quarterly", "yearly"}
	LeaseTimings     = []string{"advance", "arrears"}
)

// LeaseRow is a lease contract in the list: its number, lessor, company,
// commencement and end, payment and frequency, and status by the API's
// value (Status names it, State tones it).
type LeaseRow struct {
	Path, Number      string
	Lessor            PartyName
	Company           string
	Start, End        time.Time
	Payment           Money
	Frequency, Status Label
	State             string
}

// LeaseList is the contracts' list (listLeaseContracts): its status
// tabs, the companies to filter by, the lessor typed and what is wrong
// with it, a page of contracts, the next page, the new contract's form
// for a person who may enter one, the runs and the split, and a filter
// that is not valid or the API's refusal.
type LeaseList struct {
	Lessors          Lookup // the suppliers the lessor's filter searches, the chosen company's
	Tabs             []StatusTab
	Companies        []Option
	Company, Status  string
	Lessor           string
	LessorError      i18n.Key
	Rows             []LeaseRow
	More, New, Split string
	Invalid          bool
	Refusal          *Refusal
}

// LeaseForm is the form of a new lease contract (createLeaseContract) or
// of a contract's correction (updateLeaseContract): for a correction the
// contract it corrects (its page and number) and its ETag; Active when
// the contract is active, so only the lessor and the cost center may be
// corrected and a reason is needed. The companies to choose (a new
// contract's), the currency of its payment when known, what the person
// typed by field and what is wrong with each, the form's idempotency key
// and the API's refusal. Barred: the person may not use the form, and
// gets none.
type LeaseForm struct {
	Lessors, Centers        Lookup // the company's suppliers and cost centers, each searched
	Company                 string // a correction's contract's company, by its id: its lists are searched in it
	Edit, Active            bool
	Number, Back            string
	Action, CSRF, ETag, Key string
	Companies               []Option
	Currency                string
	Values                  map[string]string
	Errors                  map[string]FormSaid
	Refusal                 *Refusal
	Barred                  bool
}

// LeaseAction is an action on the contract without fields of its own
// (its activation): the contract's ETag as If-Match and the form's own
// idempotency key.
type LeaseAction struct{ Action, CSRF, ETag, Key string }

// LeasePayment is one of a contract's payments.
type LeasePayment struct {
	No     int32
	Due    time.Time
	Amount Money
}

// LeaseLine is one interval of a contract's schedule, every figure as
// the API computed it.
type LeaseLine struct {
	No                                  int32
	Start, End, Paid                    time.Time
	Opening, Payment, Interest, Closing Money
	Depreciation, RightOfUse            Money
}

// LeaseSchedule is a contract's schedule (getLeaseSchedule): the lease
// liability at commencement, a payment due on the commencement date, the
// right-of-use asset the activation posts, the payments a year, a page of
// its lines and the totals the API added up.
type LeaseSchedule struct {
	Liability, StartPayment, RightOfUse Money
	PerYear                             int32
	Lines                               []LeaseLine
	Payments, Interest, Depreciation    Money
	Prev, More                          string
}

// LeaseEntry is a journal entry a lease posted, by its number and year,
// linked to its page for a person who may read entries.
type LeaseEntry struct {
	Number, Path string
	Year         int32
}

// LeasePage is a lease contract (getLeaseContract) with its payments or
// its schedule (by the tab the address names) and what its activation
// posted; the actions and forms the person may use in its status (nil
// or "" otherwise), and what was just done or refused.
type LeasePage struct {
	ID, Number, Path           string
	Company                    string
	Lessor                     PartyName
	Center, CenterPath         string
	Start, End                 time.Time
	Term, Count                int32
	Payment, Total             Money
	Frequency, Timing          Label
	Rate                       string
	Status                     Label
	State                      string
	Liability, RightOfUse      *Money
	Entry                      *LeaseEntry
	Tab                        string
	Tabs                       []StatusTab
	Payments                   []LeasePayment
	PaymentsPrev, PaymentsMore string
	Schedule                   *LeaseSchedule
	ScheduleError              *Refusal
	Activate                   *LeaseAction
	Edit, Runs, Split          string
	Modify, Modifications      string // an active contract's modification form and list (V093, V105)
	Done                       i18n.Key
	Refusal                    *Refusal
}

// LeaseRunRow is a lease run in the list: its company, period and
// posting date, the contracts it read and posted, the interest and
// depreciation it posted, who ran it and when.
type LeaseRunRow struct {
	Path, Company          string
	Year, Period           int32
	Posted                 time.Time
	Contracts, Postings    int32
	Interest, Depreciation Money
	By                     Name
	At                     time.Time
}

// LeaseRunList is the runs' list (listLeaseRuns): the companies to
// filter by, a page of runs, the next page, the new run's form for a
// person who may run one, and a filter that is not valid or the API's
// refusal.
type LeaseRunList struct {
	Companies []Option
	Company   string
	Rows      []LeaseRunRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// LeaseRunForm is the form that runs a company's period
// (createLeaseRun): the companies, the company, year and period typed and
// what is wrong with each, the form's idempotency key and the API's
// refusal. Barred: the person may not run, and gets no form.
type LeaseRunForm struct {
	Picks                   FiscalPicks // the years and the regular periods to choose from
	CSRF, Key               string
	Companies               []Option
	Company, Year, Period   string
	CompanyError, YearError i18n.Key
	PeriodError             i18n.Key
	Refusal                 *Refusal
	Barred                  bool
}

// LeasePosting is what a run posted for one contract: the contract, its
// lessor and cost center, the schedule lines posted, their interest and
// depreciation and the journal entry.
type LeasePosting struct {
	Number, Path           string
	Lessor                 PartyName
	Center                 string
	First, Last            int32
	Interest, Depreciation Money
	Entry                  LeaseEntry
}

// LeaseRunPage is a lease run (getLeaseRun) with a page of its postings,
// and what was just done.
type LeaseRunPage struct {
	ID, Company            string
	Year, Period           int32
	Posted                 time.Time
	Contracts, Postings    int32
	Interest, Depreciation Money
	By                     Name
	At                     time.Time
	Lines                  []LeasePosting
	Prev, More             string
	Done                   i18n.Key
	Payments               LeaseRunPayments // what it posted as the lessors' open items (V102)
}

// LeaseSplitItem is one contract's liability at the key date, split.
type LeaseSplitItem struct {
	Number, Path                   string
	Lessor                         PartyName
	Center                         string
	End                            time.Time
	Liability, Current, NonCurrent Money
	NotPosted                      Money
}

// LeaseSplitReport is the split as the API gave it: its company, ledger,
// key date and the day twelve months after it, a page of its contracts,
// the totals and the reconciliation to the lease liability account.
type LeaseSplitReport struct {
	Company, Ledger                           string
	KeyDate, Until                            time.Time
	Items                                     []LeaseSplitItem
	Liability, Current, NonCurrent, NotPosted Money
	Account                                   string
	Balance, Posted, Difference               Money
	Prev, More                                string
}

// LeaseSplit is the split's page (getLeaseLiabilitySplit): the companies
// and ledgers to choose, the company, key date and ledger asked and what
// is wrong with each, the split once asked, and the API's refusal.
type LeaseSplit struct {
	Companies, Ledgers       []Option
	Company, KeyDate, Ledger string
	CompanyError, DateError  i18n.Key
	Report                   *LeaseSplitReport
	Refusal                  *Refusal
}
