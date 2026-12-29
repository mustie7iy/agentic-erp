package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Depreciation runs and the asset history sheet (batch 122, lane
// deprruns; ADR-0057, ADR-0085): the lane's views, each a Go function
// that fills a ds page template inside Screen (README.md). The texts are
// the i18n keys that begin with DeprRun.

// DepreciationRunsPath is the depreciation runs' list,
// AssetHistorySheetPath the asset history sheet.
const (
	DepreciationRunsPath  = "/depreciation-runs"
	AssetHistorySheetPath = "/asset-history-sheet"
)

// DepreciationRunPath is a depreciation run's page.
func DepreciationRunPath(id string) string { return DepreciationRunsPath + "/" + id }

// NewDepreciationRunPath is the form that previews and starts a run;
// AssetHistorySheetCSV the sheet's download; AssetOrderExpensesPath what
// invoices expensed on asset purchase order items, which the sheet links
// to (no row of its own in the navigation).
const (
	NewDepreciationRunPath = DepreciationRunsPath + "/new"
	AssetHistorySheetCSV   = AssetHistorySheetPath + CSVSuffix
	AssetOrderExpensesPath = "/asset-order-expenses"
)

// FieldDeprRunGroup names, in the sheet's address, what a row is (class
// or asset); FieldDeprRunClass the one class whose rows are shown.
const (
	FieldDeprRunGroup = "group_by"
	FieldDeprRunClass = "class"
)

// DepreciationRunsFor is the runs' list with the query.
func DepreciationRunsFor(q url.Values) string { return listPath(DepreciationRunsPath, q) }

// NewDepreciationRunFor is the new run's form with the query: the
// company, ledger and period it previews, and the preview's page.
func NewDepreciationRunFor(q url.Values) string { return listPath(NewDepreciationRunPath, q) }

// DepreciationRunStatusPath is a run's status, as its waiting page asks
// for it.
func DepreciationRunStatusPath(id string) string {
	return DepreciationRunPath(id) + "?" + url.Values{SettlePart: {SettlePartStatus}}.Encode()
}

// AssetHistorySheetFor is the sheet with the query.
func AssetHistorySheetFor(q url.Values) string { return listPath(AssetHistorySheetPath, q) }

// AssetHistorySheetCSVFor is the sheet's download with the query.
func AssetHistorySheetCSVFor(q url.Values) string { return listPath(AssetHistorySheetCSV, q) }

// AssetOrderExpensesFor is the order expenses' report with the query.
func AssetOrderExpensesFor(q url.Values) string { return listPath(AssetOrderExpensesPath, q) }

// DeprRunRow is a run in the list: its company, ledger and period, its
// status, the assets it posted and skipped, the depreciation it posted,
// when and by whom it was started.
type DeprRunRow struct {
	Path, Company, Ledger string
	Year, Period          int32
	Status                Label
	Posted, Skipped       *int32
	Amount                *Money
	Started               time.Time
	By                    Name
}

// DeprRunFilters are the list's filters as the address names them: the
// company, the ledger, the fiscal year (and what is wrong with it) and
// the status, with the companies and ledgers to choose (nil when they
// could not be read).
type DeprRunFilters struct {
	Years                         Lookup // the fiscal years to choose from: the company's, or those of the companies offered
	Companies, Ledgers            []Option
	Company, Ledger, Year, Status string
	YearError                     i18n.Key
}

// DeprRunList is the runs' list: by status, with its filters, the way to
// a new run for a person who may start one, a page of runs, and what
// refused them.
type DeprRunList struct {
	Filters DeprRunFilters
	Tabs    []StatusTab
	New     string
	Rows    []DeprRunRow
	More    string
	Refusal *Refusal
}

// DeprRunBatch is one batch of a run: its status, its assets, those it
// posted and skipped, the depreciation it posted and its journal entry.
type DeprRunBatch struct {
	No, Assets      int32
	Status          Label
	Posted, Skipped *int32
	Amount          *Money
	Entry           *SettleEntry
}

// DeprRunDoc is a depreciation run's page: the run, its counts and what
// it posted once started, the problem that failed it, its batches, what
// was just done, and Waiting while it is queued or running.
type DeprRunDoc struct {
	ID, Company, Ledger    string
	Year, Period           int32
	Posting, Started       time.Time
	By                     Name
	Status                 Label
	Waiting                bool
	Planned, Done, Skipped *int32
	Amount                 *Money
	Error                  *Refusal
	Batches                []DeprRunBatch
	Notice                 i18n.Key
}

// DeprRunLine is a line the run would post: the account, the cost and
// profit centers by code, and the amount (debit positive).
type DeprRunLine struct {
	Account, CostCenter, ProfitCenter string
	Amount                            Money
}

// DeprRunItem is an asset the run would depreciate: its number linked to
// its page, its description, class and method, its cost center, and the
// depreciation planned through the period, booked and to post.
type DeprRunItem struct {
	Number, Path, Description, Class, CostCenter string
	Method                                       Label
	Planned, Booked, Difference                  Money
}

// DeprRunStart is the form that starts the previewed run: what was
// previewed, with the CSRF token and the form's idempotency key.
type DeprRunStart struct {
	CSRF, Key, Company, Ledger, Year, Period string
}

// DeprRunPreview is what a run of the company, ledger and period would
// post: its dates, its totals as the API summed them, the lines, a page
// of its assets, and the form that starts it.
type DeprRunPreview struct {
	Company, Ledger             string
	Year, Period, Assets        int32
	From, To                    time.Time
	Planned, Booked, Difference Money
	Lines                       []DeprRunLine
	Items                       []DeprRunItem
	More                        string
	Start                       DeprRunStart
}

// DeprRunForm is the new run's page: the company, ledger and period
// asked for (a GET form, which previews), what is wrong with them, the
// preview once asked for, the API's refusal of the preview or of the
// start, and Barred for a person who may not start runs (no form).
type DeprRunForm struct {
	Picks                                             FiscalPicks // the years and the regular periods to choose from
	Companies, Ledgers                                []Option
	Company, Ledger, Year, Period                     string
	CompanyError, LedgerError, YearError, PeriodError i18n.Key
	Preview                                           *DeprRunPreview
	Refusal                                           *Refusal
	Barred                                            bool
}

// DeprRunValues are a row's or the totals' amounts of the history
// sheet, as the API wrote them, in the order of its columns: the
// acquisition cost (opening, acquisitions, retirements, transfers,
// closing), then the accumulated depreciation (opening, depreciation,
// impairment losses and reversals, retirements, transfers, closing) and
// the net book value (opening, closing).
type DeprRunValues struct {
	Cost, Accumulated []Money
}

// DeprRunSheetRow is a row of the sheet: a class by its code and name,
// or an asset by its number (linked to its page) and description.
type DeprRunSheetRow struct {
	Code, Name, Path string
	Values           DeprRunValues
}

// DeprRunSheetHead is what a report read is of: the company, the ledger
// (the sheet's), the fiscal year's dates and the currency.
type DeprRunSheetHead struct {
	Company, Ledger, Currency string
	From, To                  time.Time
}

// DeprRunSheetFilters are a report's filters as the address names them,
// with what is wrong with them and the companies and ledgers to choose:
// the sheet's, and the company and year of the order expenses.
type DeprRunSheetFilters struct {
	Years                                 Lookup // the company's fiscal years to choose from
	Classes                               Lookup // the tenant's asset classes the sheet's filter chooses from
	Companies, Ledgers                    []Option
	Company, Ledger, Year, GroupBy, Class string
	CompanyError, YearError               i18n.Key
}

// DeprRunSheet is the asset history sheet: its filters, the sheet once a
// company and year are chosen (Head nil until then), its rows and
// totals, a next page by asset, its download, the way to the order
// expenses, and the API's refusal.
type DeprRunSheet struct {
	Filters             DeprRunSheetFilters
	Head                *DeprRunSheetHead
	ByAsset             bool
	Rows                []DeprRunSheetRow
	Totals              DeprRunValues
	More, CSV, Expenses string
	Refusal             *Refusal
}

// DeprRunExpense is one asset order item's amounts that invoices
// expensed: the order by its number (linked where the person may read
// orders), the item, its account, and the API's amounts.
type DeprRunExpense struct {
	Order, OrderPath, Description, Account string
	Item                                   int32
	Amounts                                []Money
}

// DeprRunUnattributed is what the rows cannot show: the price difference
// lines that name no order item, their net, debits and credits, and the
// entries they are on.
type DeprRunUnattributed struct {
	Expensed, Debits, Credits Money
	Entries                   int32
}

// DeprRunExpenses is the report of what was expensed on asset purchase
// order items: its filters (a company and a year), the report once both
// are chosen (Head nil until then), its rows, totals (tax not recovered,
// price difference, expensed, GR/IR cleared) and what is unattributed, a
// next page, the way back to the sheet, and the API's refusal.
type DeprRunExpenses struct {
	Filters      DeprRunSheetFilters
	Head         *DeprRunSheetHead
	Rows         []DeprRunExpense
	Totals       []Money
	Unattributed DeprRunUnattributed
	More, Sheet  string
	Refusal      *Refusal
}
