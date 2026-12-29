package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Allocation cycles, their runs and statistical key figures (batch 121,
// lane allocations; ADR-0064, ADR-0085): the lane's views, each a Go
// function that fills a ds page template inside Screen (README.md). The
// texts are the i18n keys that begin with Alloc. This file holds the
// paths, the fields and the views' types; the views are in
// allocations_cycles.go, allocations_runs.go and allocations_keys.go.

// AllocationCyclesPath is the allocation cycles' list, AllocationRunsPath
// the runs', KeyFiguresPath the statistical key figures'.
const (
	AllocationCyclesPath = "/allocation-cycles"
	AllocationRunsPath   = "/allocation-runs"
	KeyFiguresPath       = "/key-figures"
)

// NewAllocationCyclePath is the form of a new cycle, NewKeyFigurePath of a
// new key figure.
const (
	NewAllocationCyclePath = AllocationCyclesPath + "/new"
	NewKeyFigurePath       = KeyFiguresPath + "/new"
)

// The pages after a document's path: a cycle's run for a period, a run's
// reversal, a key figure's posting of values.
const (
	AllocCycleRun   = "run"
	AllocRunReverse = "reverse"
	AllocKeyPost    = "post"
)

// AllocationCyclePath is an allocation cycle's page with its runs.
func AllocationCyclePath(id string) string { return AllocationCyclesPath + "/" + id }

// AllocationRunPath is an allocation run's page.
func AllocationRunPath(id string) string { return AllocationRunsPath + "/" + id }

// KeyFigurePath is a statistical key figure's page with its values.
func KeyFigurePath(id string) string { return KeyFiguresPath + "/" + id }

// AllocationCycleRunPath is the form that runs a cycle for a period.
func AllocationCycleRunPath(id string) string { return AllocationCyclePath(id) + "/" + AllocCycleRun }

// KeyFigurePostPath is the form that posts a key figure's values.
func KeyFigurePostPath(id string) string { return KeyFigurePath(id) + "/" + AllocKeyPost }

// AllocationCyclesFor, AllocationRunsFor and KeyFiguresFor are the lists as
// the query filters them; KeyFigureFor is a key figure's page so.
func AllocationCyclesFor(q url.Values) string { return listPath(AllocationCyclesPath, q) }

func AllocationRunsFor(q url.Values) string { return listPath(AllocationRunsPath, q) }

func KeyFiguresFor(q url.Values) string { return listPath(KeyFiguresPath, q) }

func KeyFigureFor(id string, q url.Values) string { return listPath(KeyFigurePath(id), q) }

// The lane's query and form fields; the company, fiscal year and period are
// FieldCompany, FieldYear and FieldPeriod.
const (
	FieldAllocCode          = "code"
	FieldAllocName          = "name"
	FieldAllocKind          = "kind"
	FieldAllocSenderID      = "sender_cost_center_id"
	FieldAllocCycle         = "allocation_cycle_id"
	FieldAllocReversed      = "reversed"
	FieldAllocAccount       = "assessment_account"
	FieldAllocBasis         = "share_basis"
	FieldAllocKeyFigure     = "statistical_key_figure_id"
	FieldAllocBasisAccounts = "basis_accounts"
	FieldAllocSender        = "sender"
	FieldAllocReceiver      = "receiver"
	FieldAllocPercentage    = "percentage"
	FieldAllocAmount        = "amount"
	FieldAllocUnit          = "unit"
	FieldAllocCenter        = "cost_center"
	FieldAllocValue         = "value"
)

// AllocCycleRow is a cycle as the list shows it.
type AllocCycleRow struct {
	Path, Code, Name, Company string
	Kind, Basis               Label
	Sender                    string
	Receivers                 int
}

// AllocCycleList is the cycles' list: its filters (the companies offered,
// nil when none could be read; the cost centers of the company chosen, nil
// without one), a page of rows and the next page's address, the way to a
// new cycle ("" for a person who may not create one), and what takes the
// table's place: a filter that is not valid or the API's refusal.
type AllocCycleList struct {
	Companies, Senders []Option
	Code, Kind         string
	Rows               []AllocCycleRow
	More, New          string
	Invalid            bool
	Refusal            *Refusal
}

// AllocReceiverView is a receiver of a cycle's segment with its share: a
// percentage or an amount where the basis has one; Path is its cost
// center's page ("" where the person may not open it).
type AllocReceiverView struct {
	Center, Path, Percentage string
	Amount                   *Money
}

// AllocSegmentView is a segment of a cycle: its place (1 the cycle's own),
// its senders, its share basis with its key figure (and the key figure's
// page, "" where the person may not open it) or its basis accounts, and its
// receivers.
type AllocSegmentView struct {
	No                 int32
	Senders            []string
	Basis              Label
	KeyFigure, KeyPath string
	BasisAccounts      []string
	Receivers          []AllocReceiverView
}

// AllocRunRow is a run as a list shows it.
type AllocRunRow struct {
	Path, Cycle, CycleName string
	Kind                   Label
	Year, Period           int32
	Posting                time.Time
	Sender                 string
	Amount                 Money
	Entry, EntryPath       string
	Reversed               bool
}

// AllocCyclePage is a cycle's page: what the API says of it, its segments,
// a page of its runs (the API's refusal in their place), the way to run it
// ("" for a person who may not), what was just done and the audit trail.
// Nothing is the period a run found nothing to post in.
type AllocCyclePage struct {
	Code, Name, Company string
	Kind                Label
	Account             string
	Segments            []AllocSegmentView
	Runs                []AllocRunRow
	RunsMore, RunsAll   string
	RunsError           *Refusal
	Run, Audit          string
	Done                i18n.Key
	Nothing             string
}

// AllocRunList is the runs' list: its filters, its views by whether a run
// is in force, a page of rows, and what takes the table's place.
type AllocRunList struct {
	Companies    []Option
	Year, Period string
	Picks        PeriodPicks
	Cycle        string
	Reversed     string
	Tabs         []StatusTab
	Rows         []AllocRunRow
	More         string
	Invalid      bool
	Refusal      *Refusal
}

// AllocAction is a document's action as a real form: its address, the
// document's ETag as If-Match and its own idempotency key.
type AllocAction struct {
	Action, CSRF, ETag, Key string
}

// AllocRunPage is a run's page: what the API says of it and of its
// reversal, the cycle's receivers (nil when the cycle could not be read),
// its reversal's form or why there is none, what was just done and the
// API's refusal of what was asked.
type AllocRunPage struct {
	Cycle, CycleName, CyclePath string
	Kind                        Label
	Year, Period                int32
	Posting                     time.Time
	Sender, SenderPath          string
	Amount                      Money
	Accounts                    int32
	Entry, EntryPath            string
	By                          Name
	At                          time.Time
	Reversal, ReversalPath      string
	ReversedAt                  *time.Time
	ReversedBy                  Name
	Receivers                   []AllocReceiverView
	Reverse                     *AllocAction
	Why                         i18n.Key
	Done                        i18n.Key
	Refusal                     *Refusal
}

// AllocRunForm is the form that runs a cycle for a period: the cycle it
// runs, the period typed, what is wrong with it and the API's refusal.
// Barred: the person may not run cycles, and gets no form.
type AllocRunForm struct {
	Barred                  bool
	Action, CSRF, ETag, Key string
	Cycle, CyclePath, Name  string
	Kind                    Label
	Sender                  string
	Values                  map[string]string
	Errors                  map[string]FormSaid
	Period                  PeriodPicks
	Refusal                 *Refusal
}

// AllocFormLine is a line of a form with lines as typed: its number, its
// fields by name, what is wrong with each, and whether it takes the focus.
type AllocFormLine struct {
	No     int
	Values map[string]string
	Errors map[string]FormSaid
	Focus  bool
}

// AllocCycleForm is the form of a new cycle. Without a company it asks for
// one first (Companies, a GET form), so that the cost centers, accounts
// and key figures it suggests and an amount's currency are the company's.
// It holds what was typed by field and by line, the basis accounts a
// line an account (Basis), what is wrong with each, the suggestions and
// the API's refusal. Barred: the person may not create
// cycles; NoCompany: there is no company to choose.
type AllocCycleForm struct {
	Barred, NoCompany              bool
	Companies                      []Option
	Company, CompanyName, Currency string
	CSRF, Key                      string
	Values                         map[string]string
	Errors                         map[string]FormSaid
	Lines                          []AllocFormLine
	LinesError                     i18n.Key
	Basis                          []Picked
	Centers, Accounts, KeyFigures  []Option
	Picks                          AllocPicks
	Refusal                        *Refusal
}

// AllocPicks are the pick lists of a form of the lane (ADR-0087): the
// company's cost centers and accounts, each searched in the company
// (Company, its id: the form has no field that chooses it).
type AllocPicks struct {
	Company           string
	Centers, Accounts Lookup
}

// CanAdd reports whether the form takes another line.
func (f AllocCycleForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }

// AllocKeyRow is a key figure as the list shows it.
type AllocKeyRow struct {
	Path, Code, Name, Unit, Company string
}

// AllocKeyList is the key figures' list: its filters, a page of rows, the
// way to a new one, and what takes the table's place.
type AllocKeyList struct {
	Companies []Option
	Code      string
	Rows      []AllocKeyRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// AllocKeyValue is a cost center's value of a key figure in a period.
type AllocKeyValue struct {
	Center, Value string
}

// AllocKeyPage is a key figure's page: what the API says of it, the period
// asked for and what is wrong with it, the period's values a page at a
// time with their total (the API's refusal in their place; none before a
// period is asked for), the way to post values ("" for a person who may
// not), what was just done and the audit trail.
type AllocKeyPage struct {
	ID, Code, Name, Unit, Company string
	Year, Period                  string
	YearError, PeriodError        i18n.Key
	Picks                         PeriodPicks
	Asked                         bool
	Values                        []AllocKeyValue
	Total                         string
	More                          string
	ValuesError                   *Refusal
	Post, Audit                   string
	Done                          i18n.Key
}

// AllocKeyForm is the form of a new key figure: the companies to choose
// from, what was typed, what is wrong with it and the API's refusal.
// Barred: the person may not create key figures.
type AllocKeyForm struct {
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	Units     Lookup
	Refusal   *Refusal
}

// AllocPostForm is the form that posts a key figure's values for a period:
// the key figure, the period and the lines typed (a cost center and its
// value each), what is wrong with them, the cost centers it suggests and
// the API's refusal. Barred: the person may not post values.
type AllocPostForm struct {
	Barred             bool
	Action, CSRF, Key  string
	KeyFigure, KeyPath string
	Name, Unit         string
	Values             map[string]string
	Errors             map[string]FormSaid
	Lines              []AllocFormLine
	LinesError         i18n.Key
	Centers            []Option
	Picks              AllocPicks
	Period             PeriodPicks
	Refusal            *Refusal
}

// CanAdd reports whether the form takes another line.
func (f AllocPostForm) CanAdd() bool { return len(f.Lines) < MaxFormLines }
