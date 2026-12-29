package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Consolidation: the group's runs, a run with its balances and entries, the intercompany differences and the consolidated statements (batch 117, lane consolidation; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Consol.

// ConsolidationPath is the consolidation runs' list.
const ConsolidationPath = "/consolidation"

// ConsolStartPath is where a new run is posted: under the list, so a
// sign-in again comes back to it.
const ConsolStartPath = ConsolidationPath + "/new"

// The decisions on a run, by the verb of their route.
const (
	ConsolFinalize = "finalize"
	ConsolDiscard  = "discard"
)

// The parts of a run's own page (TabParam), and its pages besides.
const (
	TabParam          = "tab"
	ConsolCompanies   = ""
	ConsolBalances    = "balances"
	ConsolEntries     = "entries"
	ConsolDifferences = "differences"
	BalanceSheet      = "balance_sheet"
	ProfitAndLoss     = "profit_and_loss"
)

// The fields of the lane's forms and filters besides the shared ones.
const (
	FieldGroup        = "group_code"
	FieldBalanceKind  = "kind"
	FieldGroupAccount = "group_account"
	FieldDifference   = "difference"
	// AcceptParam names the difference whose acceptance the page offers.
	AcceptParam = "accept"
)

// ConsolRunsPath is the runs' list with the query, "" values left out.
func ConsolRunsPath(q url.Values) string { return listPath(ConsolidationPath, q) }

// ConsolRunPath is a run's page.
func ConsolRunPath(id string) string { return ConsolidationPath + "/" + id }

// ConsolDifferencesPath is a run's intercompany differences.
func ConsolDifferencesPath(id string) string { return ConsolRunPath(id) + "/differences" }

// ConsolDifferencesList is a run's intercompany differences with the
// query, "" values left out.
func ConsolDifferencesList(id string, q url.Values) string {
	return listPath(ConsolDifferencesPath(id), q)
}

// ConsolAcceptPath is where a difference's acceptance is posted.
func ConsolAcceptPath(id string) string { return ConsolDifferencesPath(id) + "/accept" }

// ConsolStatementPath is a statement of a run.
func ConsolStatementPath(id, statement string) string {
	return ConsolRunPath(id) + "/statements/" + url.PathEscape(statement)
}

// ConsolRunRow is one run of the list: its group, period and status,
// whether its figures may be out of date, and how many of its
// intercompany differences the API counts as open (nil: it counts none).
type ConsolRunRow struct {
	Path      string
	Group     string
	GroupName string
	Year      int32
	Period    int32
	End       time.Time
	Status    Label
	Stale     bool
	Open      *int32
	Started   time.Time
}

// ConsolFilters are the list's filters as chosen.
type ConsolFilters struct {
	Status      string
	Groups      []Option // nil: the groups could not be listed, so no choice is offered
	Year        string
	Period      string
	YearError   i18n.Key
	PeriodError i18n.Key
	Picks       GroupPicks // the years and periods of the group chosen, or of every group offered
}

// ConsolStartForm starts a run (createConsolidationRun): a group, a
// fiscal year and a regular period, a fresh idempotency key, and what is
// wrong with what was sent.
type ConsolStartForm struct {
	CSRF        string
	Key         string
	Groups      []Option
	Year        string
	Period      string
	GroupError  i18n.Key
	YearError   i18n.Key
	PeriodError i18n.Key
	Picks       GroupPicks // the years and periods of the group the form shows
}

// ConsolList is the runs' list: the status tabs, the filters, a page of
// runs with the next page's path, the form that starts one for a person
// who may, and the API's refusals.
type ConsolList struct {
	Tabs         []StatusTab
	Filters      ConsolFilters
	Rows         []ConsolRunRow
	More         string
	Start        *ConsolStartForm
	Refusal      *Refusal
	StartRefusal *Refusal
	Invalid      bool
	AssetSheet   bool // the group's asset history sheet is linked: the person may read it
}

// ConsolCount is how many of a run's intercompany differences have a
// status, as the API counts them.
type ConsolCount struct {
	Status Label
	Count  int32
}

// ConsolRunHeader is a run as the top of each of its pages shows it.
type ConsolRunHeader struct {
	ID            string
	Group         string
	GroupName     string
	Year          int32
	Period        int32
	Start         time.Time
	End           time.Time
	Status        Label
	Stale         bool
	Currency      string
	RateType      string
	ConfigVersion int32
	ComputedAt    *time.Time
	FinalizedBy   string
	FinalizedAt   *time.Time
	SupersededBy  string // the later final run's page; "" for none
	Supersedes    string // the run it superseded, its page; "" for none
	Tab           string // the page's part: ConsolCompanies, …, ProfitAndLoss
	// Statements is whether the run has statements to read: a computed,
	// final or superseded run's (getConsolidatedStatement answers 409 for
	// any other), so its tabs lead to them only then.
	Statements bool
}

// ConsolMember is a company of a run: the parent or a subsidiary, with
// the closing rate it was translated at and its period's status when the
// run read its figures.
type ConsolMember struct {
	Code        string
	Name        string
	Role        Label
	Currency    string
	Ownership   string // percent; "" for the parent
	FirstYear   int32  // 0 for the parent
	FirstPeriod int32
	Rate        string
	RateFrom    *time.Time
	Period      Label // its period's status; Raw "" before the run read it
}

// ConsolBalance is a translated balance of a run.
type ConsolBalance struct {
	Company      string
	CompanyName  string
	Kind         Label
	GroupAccount ConsolAccount
	Account      *ConsolAccount // nil: results of earlier years, a translation difference
	Partner      string         // the trading partner's code and name; "" for none
	Local        *Money
	Booked       *Money
	Group        Money
	Rate         string // "" where no closing rate applied
}

// ConsolAccount is an account by number and name.
type ConsolAccount struct{ Number, Name string }

// ConsolBalanceList is a page of a run's translated balances with the API's
// totals over the filter, the filters as chosen, and the API's refusal in
// their place.
type ConsolBalanceList struct {
	Rows         []ConsolBalance
	More         string
	Locals       []Money
	Booked       Money
	Group        Money
	Kind         string
	Companies    []Option
	GroupAccount string
	Accounts     Lookup // the group chart's accounts, searched
	Invalid      bool
	Error        *Refusal
}

// ConsolEntryLine is a line of an elimination entry.
type ConsolEntryLine struct {
	Line         int32
	GroupAccount ConsolAccount
	Company      string // "" for a line of no company (the pair's difference)
	Account      *ConsolAccount
	Partner      string
	Component    string
	Amount       Money
}

// ConsolEntry is an elimination entry of a run with its lines.
type ConsolEntry struct {
	Number      int32
	Kind        Label
	Elimination string // its code and name; "" for an entry of none
	Company     string
	Partner     string
	Debits      Money
	Lines       []ConsolEntryLine
}

// ConsolEntryTotal is the entries of a kind as the API totals them.
type ConsolEntryTotal struct {
	Kind   Label
	Count  int32
	Debits Money
}

// ConsolEntryList is a page of a run's elimination entries with the API's
// totals by kind, the kind chosen, and the API's refusal in their place.
type ConsolEntryList struct {
	Entries []ConsolEntry
	Totals  []ConsolEntryTotal
	More    string
	Kind    string
	Error   *Refusal
}

// ConsolAction is a decision on a run (ADR-0052 §7): the run's ETag as
// If-Match and a fresh idempotency key.
type ConsolAction struct {
	Verb   string
	Action string
	CSRF   string
	ETag   string
	Key    string
}

// ConsolRunProblem is why a run failed, as the API says it.
type ConsolRunProblem struct{ Code, Detail string }

// ConsolRunPage is a run's own page: its header, what was just done, the
// API's refusal of a decision, why it failed, the person's decisions or
// why there are none, and the part chosen: its companies with the counts
// of its differences, its translated balances or its elimination entries.
type ConsolRunPage struct {
	Header   ConsolRunHeader
	Done     i18n.Key
	Refusal  *Refusal
	Problem  *ConsolRunProblem
	Waiting  bool // queued or running: no figures yet
	Actions  []ConsolAction
	Why      i18n.Key
	Members  []ConsolMember
	Counts   []ConsolCount
	Balances *ConsolBalanceList
	Entries  *ConsolEntryList
}

// ConsolDifference is an intercompany difference of a run: a pair of its
// companies on an elimination's accounts, both sides as the run
// translated them, and who accepted it and why.
type ConsolDifference struct {
	Elimination   string
	Company       string
	CompanyName   string
	Partner       string
	Status        Label
	Amount        Money
	PartnerAmount *Money
	Difference    *Money
	Tolerance     *Money
	AcceptedBy    string
	AcceptedAt    *time.Time
	Reason        string
	Accept        string // the page offering its acceptance; "" when it is not offered
}

// ConsolDifferenceTotal is the differences of a status as the API totals
// them over the filter.
type ConsolDifferenceTotal struct {
	Status        Label
	Count         int32
	Amount        Money
	PartnerAmount *Money
	Difference    *Money
}

// ConsolAcceptForm accepts an open difference
// (acceptIntercompanyDifference): the difference's ETag as If-Match, a
// fresh idempotency key, the reason typed and what is wrong with it.
type ConsolAcceptForm struct {
	Action     string
	ID         string // the difference
	CSRF       string
	ETag       string
	Key        string
	Difference ConsolDifference
	Text       string
	TextError  i18n.Key
	Cancel     string // the page without the form
}

// ConsolDifferencesPage is a run's intercompany differences: by status as
// tabs, a page of them with the API's totals, the acceptance of one, what
// was just done and the API's refusals.
type ConsolDifferencesPage struct {
	Header    ConsolRunHeader
	Done      i18n.Key
	Refusal   *Refusal
	Tabs      []StatusTab
	Rows      []ConsolDifference
	Totals    []ConsolDifferenceTotal
	More      string
	Accept    *ConsolAcceptForm
	ListError *Refusal
}

// ConsolFigures are a line's three figures as the API gives them: the
// companies' reported figures summed, the eliminations, and the
// consolidated figure.
type ConsolFigures struct{ Reported, Eliminations, Consolidated Money }

// ConsolAccountLine is a group account of a statement.
type ConsolAccountLine struct {
	Account  ConsolAccount
	Type     string
	Role     Label  // Raw "" for an account without a role
	Balances string // the run's translated balances on the account
	Figures  ConsolFigures
}

// ConsolTotals are a statement's totals over all of it, each as the API
// gives it and nil when it gives none (ConsolidatedStatementTotals).
type ConsolTotals struct {
	Assets, Liabilities, Equity           *ConsolFigures
	Revenue, Expenses                     *ConsolFigures
	Profit                                ConsolFigures
	NonControlling, Owners                *ConsolFigures
	OtherComprehensive                    *ConsolFigures
	RevaluationTranslation, NetInvestment *ConsolFigures
	TotalComprehensive                    *ConsolFigures
	ComprehensiveNonControlling           *ConsolFigures
	ComprehensiveOwners                   *ConsolFigures
}

// ConsolReserve is a company's translation reserve of the fiscal year.
type ConsolReserve struct {
	Code, Name                   string
	Role                         Label
	Ownership                    string
	Opening, Difference, Closing Money
	Revaluation, NetInvestment   Money
	NonControlling, Owners       Money
}

// ConsolStatementPage is a consolidated statement of a run: a page of its
// accounts, the totals of the whole statement and, for the profit and
// loss, the companies' translation reserve; or the API's refusal.
type ConsolStatementPage struct {
	Header     ConsolRunHeader
	Statement  string
	Currency   string
	Accounts   []ConsolAccountLine
	Totals     ConsolTotals
	More       string
	Paged      bool // not the whole statement: a later page, or one with a next page
	Reserve    []ConsolReserve
	OpeningRun string // the run the reserve opens from, its page; "" for none
	Refusal    *Refusal
	NotYet     bool // the run has no statements in its status (Header.Statements)
}
