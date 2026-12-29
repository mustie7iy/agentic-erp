package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Internal orders' settlement (batch 121, lane settlements; ADR-0064,
// ADR-0085): an order's settlements, the form that settles one order and
// the settlement runs, the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with Settle.
//
// The runs are at the top level, not under /internal-orders:
// /internal-orders/runs/{id} beside /internal-orders/{id}/settle would
// both match /internal-orders/runs/settle, which the mux refuses (batch
// 120).

// SettlementRunsPath is the settlement runs' list, NewSettlementRunPath
// the form that previews and starts one.
const (
	SettlementRunsPath   = "/settlement-runs"
	NewSettlementRunPath = SettlementRunsPath + "/new"
)

// SettlementRunPath is a settlement run's page with its orders.
func SettlementRunPath(id string) string { return SettlementRunsPath + "/" + id }

// IntOrderSettlePath is the form that settles an internal order for a
// period.
func IntOrderSettlePath(id string) string { return InternalOrderPath(id) + "/settle" }

// IntOrderSettlementsPath is an internal order's settlements.
func IntOrderSettlementsPath(id string) string { return InternalOrderPath(id) + "/settlements" }

// SettleReverse is the last segment of the addresses that reverse a
// settlement or a run; FieldSettleOutcome names, in a run's address, the
// outcome its orders are shown by.
const (
	SettleReverse      = "reverse"
	FieldSettleOutcome = "outcome"
)

// SettlementReversePath reverses one of an order's settlements.
func SettlementReversePath(order, settlement string) string {
	return IntOrderSettlementsPath(order) + "/" + settlement + "/" + SettleReverse
}

// SettlementRunReversePath reverses a settlement run.
func SettlementRunReversePath(id string) string { return SettlementRunPath(id) + "/" + SettleReverse }

// IntOrderSettlementsFor is an order's settlements with the query: the
// page.
func IntOrderSettlementsFor(id string, q url.Values) string {
	return listPath(IntOrderSettlementsPath(id), q)
}

// SettlementRunsFor is the runs' list with the query.
func SettlementRunsFor(q url.Values) string { return listPath(SettlementRunsPath, q) }

// SettlementRunFor is a run's page with the query: its orders' outcome
// and page.
func SettlementRunFor(id string, q url.Values) string { return listPath(SettlementRunPath(id), q) }

// NewSettlementRunFor is the new run's form with the query: the company
// and the period it previews, and the preview's page.
func NewSettlementRunFor(q url.Values) string { return listPath(NewSettlementRunPath, q) }

// SettlePart names, in a run's address, the part of its page asked for
// alone: SettlePartStatus, its status while it or its reversal runs,
// which the page asks for again until it has ended.
const (
	SettlePart       = "part"
	SettlePartStatus = "status"
)

// SettlementRunStatusPath is a run's status, as its waiting page asks
// for it.
func SettlementRunStatusPath(id string) string {
	return SettlementRunPath(id) + "?" + url.Values{SettlePart: {SettlePartStatus}}.Encode()
}

// SettleOrder is the internal order a settlement page is about: its code
// and name, its responsible cost center's code and its status, and its
// own page.
type SettleOrder struct {
	ID, Code, Name, Center, Path string
	Status                       Label
}

// SettleReason is why an order's settlement, or its reversal, was or
// would be refused: the code in the person's words where the catalog
// holds it, else the API's detail, as data.
type SettleReason struct {
	Message      i18n.Key
	Detail, Code string
}

// SettleEntry is a journal entry a settlement posted or reversed by, its
// number linked to its page where the person may open it.
type SettleEntry struct{ Number, Path string }

// SettleRow is one of an order's settlements: the period it settled up
// to, the day posted, the receiver, the amount moved on how many
// accounts, its entry, who settled it, and its reversal's entry and day
// once reversed.
type SettleRow struct {
	Year, Period, Accounts int32
	Posted, At             time.Time
	Receiver               string
	Amount                 Money
	Entry                  SettleEntry
	By                     Name
	Reversal               *SettleEntry
	ReversedAt             *time.Time
}

// SettleAction is a form that posts on a document: its address, the
// person's CSRF token, the document's ETag as If-Match and the form's own
// idempotency key; Entry names the entry a settlement's reversal
// reverses.
type SettleAction struct {
	Action, CSRF, ETag, Key, Entry string
}

// SettleOrderPage is an internal order's settlements: the order, a page
// of its settlements, the latest first, the way to settle it, the
// reversal of its latest settlement in force, what was just done, and
// the API's refusal of the reversal or of the list.
type SettleOrderPage struct {
	Order                SettleOrder
	Rows                 []SettleRow
	More, Settle         string
	Reverse              *SettleAction
	Done                 i18n.Key
	Refusal, ListRefusal *Refusal
}

// SettleForm is the form that settles an order up to a period: the year
// and period typed and what is wrong with them, the API's refusal, and
// Barred for a person who may not settle (no form).
type SettleForm struct {
	Order                  SettleOrder
	CSRF, ETag, Key        string
	Year, Period           string
	YearError, PeriodError i18n.Key
	Picks                  PeriodPicks
	Refusal                *Refusal
	Barred                 bool
}

// SettleRunRow is a run in the list: the company, the period, its
// status, what it settled and refused, its reversal's outcome, when and
// by whom it was started.
type SettleRunRow struct {
	Path, Company    string
	Year, Period     int32
	Status, Reversal Label
	Settled, Refused *int32
	Amount           *Money
	Started          time.Time
	By               Name
}

// SettleRunList is the runs' list: by status, a company's or every one,
// the way to a new run for a person who may start one.
type SettleRunList struct {
	Tabs        []StatusTab
	Status, New string
	Companies   []Option
	Rows        []SettleRunRow
	More        string
	Invalid     bool
	Refusal     *Refusal
}

// SettleRunOrder is what became of one order of a run: its outcome, its
// settlement's receiver, amount and entry, why it was refused, and the
// run's reversal's outcome for it.
type SettleRunOrder struct {
	Code, Name, Path         string
	Outcome, ReversalOutcome Label
	Receiver                 string
	Amount                   *Money
	Entry, Reversal          *SettleEntry
	Refusal, ReversalRefusal *SettleReason
}

// SettleRunReversal is a run's reversal: its status and outcome, who
// asked for it and when, its counts, what it reversed, and the problem
// that failed it.
type SettleRunReversal struct {
	Status, Outcome                       Label
	Requested                             time.Time
	By                                    Name
	ToReverse, Reversed, Refused, Pending int32
	Amount                                Money
	Error                                 *Refusal
}

// SettleRunDoc is a settlement run's page: the run, its counts and what
// it settled once started, the problem that failed it, its reversal, a
// page of its orders by outcome, the reversal's form, what was just done
// and the API's refusals. Waiting while it or its reversal runs.
type SettleRunDoc struct {
	ID, Company                                  string
	Year, Period, Named                          int32
	Posted, Started                              time.Time
	By                                           Name
	Status                                       Label
	Waiting                                      bool
	Selected, Settled, Nothing, Refused, Pending *int32
	Amount                                       *Money
	Error                                        *Refusal
	Reversal                                     *SettleRunReversal
	Orders                                       []SettleRunOrder
	Tabs                                         []StatusTab
	More                                         string
	Reverse                                      *SettleAction
	Done                                         i18n.Key
	Refusal, OrdersRefusal                       *Refusal
}

// SettlePreviewOrder is what a run would do with one order: settle its
// unsettled balance on so many accounts to its receiver, nothing, or be
// refused, and why.
type SettlePreviewOrder struct {
	Code, Name, Path, Receiver string
	Outcome                    Label
	Amount                     *Money
	Accounts                   *int32
	Refusal                    *SettleReason
}

// SettleStart is the form that starts the previewed run: the company and
// period previewed, with the CSRF token and the form's idempotency key.
type SettleStart struct {
	CSRF, Key, Company, Year, Period string
}

// SettlePreview is what a run of the company up to the period would
// settle: the day it would post on, its counts and total, a page of its
// orders, and the form that starts it.
type SettlePreview struct {
	Company                     string
	Year, Period                int32
	Posted                      time.Time
	Selected, ToSettle, Refused int32
	Amount                      Money
	Orders                      []SettlePreviewOrder
	More                        string
	Start                       SettleStart
}

// SettleRunForm is the new run's page: the company and the period asked
// for (a GET form, which previews), what is wrong with them, the preview
// once asked for, the API's refusal of the preview or of the start, and
// Barred for a person who may not start runs (no form).
type SettleRunForm struct {
	Companies                            []Option
	Company, Year, Period                string
	CompanyError, YearError, PeriodError i18n.Key
	Picks                                PeriodPicks
	Preview                              *SettlePreview
	Refusal                              *Refusal
	Barred                               bool
}
