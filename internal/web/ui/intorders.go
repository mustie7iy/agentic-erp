package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Internal orders (batch 121, lane intorders; ADR-0064, ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// IntOrder, its names too: Order… are Purchasing's and Sales'. An order's
// page links to its settlement by IntOrderSettlePath and
// IntOrderSettlementsPath (lane settlements' pages).

// InternalOrdersPath is the internal orders' list, NewInternalOrderPath
// the form of a new one.
const (
	InternalOrdersPath   = "/internal-orders"
	NewInternalOrderPath = InternalOrdersPath + "/new"
)

// InternalOrderPath is an internal order's page.
func InternalOrderPath(id string) string { return InternalOrdersPath + "/" + id }

// The segments after an order's id in the routes' patterns: its release
// and its close (actions of its page), and the forms that set its budget,
// supplement or return it, transfer some of it to another order, and set
// its settlement rule.
const (
	IntOrderRelease      = "release"
	IntOrderClose        = "close"
	IntOrderBudget       = "budget"
	IntOrderBudgetChange = "budget-change"
	IntOrderTransfer     = "budget-transfer"
	IntOrderRule         = "settlement-rule"
)

// IntOrderPart is the order's page of the segment.
func IntOrderPart(id, segment string) string { return InternalOrderPath(id) + "/" + segment }

// IntOrdersFor is the internal orders' list with the query.
func IntOrdersFor(q url.Values) string { return listPath(InternalOrdersPath, q) }

// IntOrderStatusAll is the list's status that asks for every order: the
// list without one opens on the released orders.
const IntOrderStatusAll = "all"

// The fields of the lane's filters and forms besides the shared ones
// (FieldCompany, FieldStatus, FieldCostCenter, FieldYear): an order's
// code, type and name, a cost center or an order typed by its code, an
// amount, the availability control's limits, a budget change's kind and
// fiscal year, its text, an annual budget's year and amount on a line
// (IntOrderLineField), and the pages of an order's actual costs and
// budget changes.
const (
	FieldIntOrderCode     = "code"
	FieldIntOrderType     = "order_type"
	FieldIntOrderName     = "name"
	FieldIntOrderCenter   = "cost_center"
	FieldIntOrderAmount   = "amount"
	FieldIntOrderWarn     = "warn_percent"
	FieldIntOrderRefuse   = "refuse_percent"
	FieldIntOrderKind     = "kind"
	FieldIntOrderYear     = "budget_year"
	FieldIntOrderText     = "text"
	FieldIntOrderTarget   = "receiving_order"
	FieldIntOrderLineYear = "year_"
	FieldIntOrderLineSum  = "budget_"
	FieldIntOrderBalances = "balances_page"
	FieldIntOrderChanges  = "changes_page"
)

// IntOrderLineField is a line's field on the budget's form: the prefix
// and the line's place from 1.
func IntOrderLineField(prefix string, line int) string { return prefix + strconv.Itoa(line) }

// The kinds of a budget change the form offers
// (createInternalOrderBudgetChange).
const (
	IntOrderSupplement = "supplement"
	IntOrderReturn     = "return"
)

// IntOrderRow is an internal order in the list: its code, name, company,
// type and responsible cost center, and its status by the API's value
// (Status names it, State tones it).
type IntOrderRow struct {
	Path, Code, Name, Company, Type, Center string
	Status                                  Label
	State                                   string
}

// IntOrderFilters are the list's filters as the address names them: the
// company's and the responsible cost center's ids, a code, a type, and
// the status tab ("" the released orders, IntOrderStatusAll every one).
type IntOrderFilters struct {
	Company, Center, Code, Type, Status string
}

// IntOrderList is the internal orders' list (listInternalOrders): its
// status tabs, the companies and the chosen company's cost centers to
// filter by, a page of orders, the next page's path, the new order's form
// for a person who may create one, and a filter that is not valid or the
// API's refusal.
type IntOrderList struct {
	Tabs      []StatusTab
	Companies []Option
	Centers   []Option
	Types     Lookup
	Filters   IntOrderFilters
	Rows      []IntOrderRow
	More, New string
	Invalid   bool
	Refusal   *Refusal
}

// IntOrderAction is an action on the order without fields of its own (its
// release, its close): the order's ETag as If-Match and the form's own
// idempotency key.
type IntOrderAction struct{ Action, CSRF, ETag, Key string }

// IntOrderYear is an order's budget in one fiscal year, as the API gives
// it: the year's budget, its actual costs, what remains, and where the
// actual stands against the availability control (Availability names
// it, State tones it).
type IntOrderYear struct {
	Year                      int32
	Budget, Actual, Remaining Money
	Consumed                  string
	Exceeded                  bool
	Availability              *Label
	State                     string
}

// IntOrderFigures are an order's budget against its actual costs
// (getInternalOrderBudget), every figure as the API wrote it: the budget
// (nil: never set) with its original and its supplements, returns and
// transfers, the actual costs, what remains, how much is consumed, the
// availability control's limits and where the actual stands, and its
// annual budgets.
type IntOrderFigures struct {
	Budget, Original, Supplements, Returns *Money
	TransfersIn, TransfersOut, Remaining   *Money
	Actual                                 Money
	Consumed                               string
	Exceeded                               bool
	Warn, Refuse                           string
	Availability                           *Label
	State                                  string
	Years                                  []IntOrderYear
}

// IntOrderBalance is one account's actual costs in one fiscal period
// (listInternalOrderBalances), as the API added them up.
type IntOrderBalance struct {
	Account, Name          string
	Period                 int32
	Debit, Credit, Balance Money
}

// IntOrderChange is a version of the order's budget
// (listInternalOrderBudgetChanges): its kind, the fiscal year of a
// year's change (0: the overall budget), the change and the budget before
// and after it, the other order of a transfer (its page), its text and
// when it was made.
type IntOrderChange struct {
	Version                      int32
	Kind                         Label
	Year                         int32
	Change, Budget               Money
	Before                       *Money
	Counterpart, CounterpartPath string
	Text                         string
	At                           time.Time
}

// IntOrderPage is an internal order (getInternalOrder) with its budget,
// settlement rule, actual costs in a fiscal year and budget changes, each
// read by itself and refused in its own place; the actions and forms the
// person may use in its status (nil or "" otherwise), and what was just
// done or refused.
type IntOrderPage struct {
	Code, Name, Center, Type          string
	CenterPath, ReceiverPath          string
	Status                            Label
	State                             string
	Created                           time.Time
	Release, Close                    *IntOrderAction
	Settle, Settlements               string
	SetBudget, ChangeBudget, Transfer string
	SetRule                           string
	Budget                            *IntOrderFigures
	BudgetError                       *Refusal
	Receiver                          string
	RuleError                         *Refusal
	Path, Year                        string
	Years                             Lookup
	YearError                         i18n.Key
	Balances                          []IntOrderBalance
	Totals                            []Money
	BalancesMore                      string
	BalancesError                     *Refusal
	Changes                           []IntOrderChange
	ChangesMore                       string
	ChangesError                      *Refusal
	Done                              i18n.Key
	Refusal                           *Refusal
}

// IntOrderYearLine is an annual budget's line on the budget's form, as
// typed, with what is wrong with it.
type IntOrderYearLine struct {
	Year, Amount           string
	YearError, AmountError i18n.Key
}

// IntOrderForm is one of an order's forms (its budget, a supplement or
// return, a transfer, its settlement rule): the order it changes (its
// page, code and name), a real form with the ETag it was opened at and
// its own idempotency key, the currency its amounts are in, what the
// person typed by field and what is wrong with each, the budget's annual
// lines, and the API's refusal. Barred: the person may not use the form,
// and gets none.
type IntOrderForm struct {
	Order, Code, Name       string
	Action, CSRF, ETag, Key string
	Currency                string
	Values                  map[string]string
	Errors                  map[string]i18n.Key
	Lines                   []IntOrderYearLine
	Picks                   IntOrderPicks
	Refusal                 *Refusal
	Barred                  bool
}

// IntOrderNew is the form of a new internal order (createInternalOrder):
// the companies to choose, what the person typed by field and what is
// wrong with each, the form's idempotency key and the API's refusal.
// Barred: the person may not create orders, and gets no form.
type IntOrderNew struct {
	CSRF, Key string
	Companies []Option
	Picks     IntOrderPicks
	Values    map[string]string
	Errors    map[string]i18n.Key
	Refusal   *Refusal
	Barred    bool
}
