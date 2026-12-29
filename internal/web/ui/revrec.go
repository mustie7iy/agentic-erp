package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Revenue contracts and revenue recognition runs (batch 122, lane revrec;
// ADR-0068, ADR-0085): the lane's views, each a Go function that fills a
// ds page template inside Screen (README.md). The texts are the i18n keys
// that begin with RevRec. A confirmed sales order's page links to its new
// contract's form (NewRevenueContractFor).

// RevenueContractsPath is the revenue contracts' list,
// NewRevenueContractPath the form that creates a sales order's contract,
// which it takes in RevRecOrder (the order's id), RevenueRunsPath the
// recognition runs' list.
const (
	RevenueContractsPath   = "/revenue-contracts"
	NewRevenueContractPath = RevenueContractsPath + "/new"
	RevRecOrder            = "order"
	RevenueRunsPath        = "/revenue-runs"
)

// RevenueContractPath is a revenue contract's page.
func RevenueContractPath(id string) string { return RevenueContractsPath + "/" + id }

// NewRevenueContractFor is the form that creates a confirmed sales
// order's revenue contract: the order's page links to it.
func NewRevenueContractFor(order string) string {
	return NewRevenueContractPath + "?" + url.Values{RevRecOrder: {order}}.Encode()
}

// NewRevenueRunPath is the form that runs revenue recognition for a
// company and a period; RevRecEdit and RevRecActivate are the last
// segments of a contract's obligations' form and of its activation.
const (
	NewRevenueRunPath = RevenueRunsPath + "/new"
	RevRecEdit        = "edit"
	RevRecActivate    = "activate"
)

// RevenueRunPath is a recognition run's page.
func RevenueRunPath(id string) string { return RevenueRunsPath + "/" + id }

// RevenueContractEditPath is the form that sets a draft contract's
// obligations.
func RevenueContractEditPath(id string) string { return RevenueContractPath(id) + "/" + RevRecEdit }

// RevenueContractActivatePath activates a draft contract.
func RevenueContractActivatePath(id string) string {
	return RevenueContractPath(id) + "/" + RevRecActivate
}

// RevRecView names, in a contract's address, its section shown
// (RevRecViewSchedule: the recognition schedule; none: the obligations);
// FieldRevRecStart, in a run's address, the first of its postings shown.
const (
	RevRecView         = "view"
	RevRecViewSchedule = "schedule"
	FieldRevRecStart   = "from"
)

// RevenueContractSchedulePath is a contract's recognition schedule.
func RevenueContractSchedulePath(id string) string {
	return RevenueContractPath(id) + "?" + url.Values{RevRecView: {RevRecViewSchedule}}.Encode()
}

// RevenueContractsFor is the contracts' list with the query.
func RevenueContractsFor(q url.Values) string { return listPath(RevenueContractsPath, q) }

// RevenueRunsFor is the runs' list with the query.
func RevenueRunsFor(q url.Values) string { return listPath(RevenueRunsPath, q) }

// RevenueRunFrom is a run's page from its posting at index from on.
func RevenueRunFrom(id string, from int) string {
	return RevenueRunPath(id) + "?" + url.Values{FieldRevRecStart: {strconv.Itoa(from)}}.Encode()
}

// The fields of a contract's obligations' form, each named by
// RevRecField with the obligation's number.
const (
	FieldRevRecTiming    = "timing"
	FieldRevRecService   = "service_from"
	FieldRevRecServiceTo = "service_to"
	FieldRevRecSatisfied = "satisfied_on"
	FieldRevRecPrice     = "price"
)

// The two timings of an obligation, as the API names them.
const (
	RevRecPointInTime = "point_in_time"
	RevRecOverTime    = "over_time"
)

// RevRecField is the name of an obligation's field on the form.
func RevRecField(field string, no int32) string {
	return field + "_" + strconv.FormatInt(int64(no), 10)
}

// RevRecContractRow is a contract in the list: its sales order, customer,
// company, status (ended once its order is cancelled), transaction price
// and number of obligations.
type RevRecContractRow struct {
	Path, Order, Company string
	Customer             PartyName
	Status               Label
	Ended                bool
	Price                Money
	Obligations          int
}

// RevRecContractList is the contracts' list: by status (drafts first), a
// company's or every one.
type RevRecContractList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []RevRecContractRow
	More      string
	Invalid   bool
	Refusal   *Refusal
}

// RevRecObligation is a performance obligation of a contract: its number,
// its order item, its timing and service period or the day it is
// satisfied, its order value, its stand-alone selling price, what is
// allocated to it once the contract is active, and when it ended.
type RevRecObligation struct {
	No, Item         int32
	Key, Description string
	Timing           Label
	From, To, On     *time.Time
	Net, Price       Money
	Allocated        *Money
	Ended            *time.Time
}

// RevRecAction is a form that changes the contract: its address, the
// person's CSRF token, the contract's ETag as If-Match and the form's own
// idempotency key.
type RevRecAction struct {
	Action, CSRF, ETag, Key string
}

// RevRecPeriod is what the schedule gives a fiscal period: the amount, and
// what of it is recognized and planned as of the schedule's day.
type RevRecPeriod struct {
	Year, Period                int32
	Amount, Recognized, Planned Money
}

// RevRecScheduleObligation is an obligation's part of the schedule.
type RevRecScheduleObligation struct {
	No                                          int32
	Description                                 string
	Timing                                      Label
	Allocated, Recognized, Planned, Unscheduled Money
}

// RevRecSchedule is an active contract's recognition schedule as of the
// company's day: its totals, by obligation and by fiscal period.
type RevRecSchedule struct {
	AsOf                                    time.Time
	Price, Recognized, Planned, Unscheduled Money
	Obligations                             []RevRecScheduleObligation
	Periods                                 []RevRecPeriod
}

// RevRecContractDoc is a revenue contract's page: the contract, its
// obligations or (an active contract's) its schedule, the ways to change
// and to activate a draft, what was just done and the API's refusals.
type RevRecContractDoc struct {
	ID, Order, OrderPath, Company string
	Customer                      PartyName
	Status                        Label
	Price                         Money
	Changes                       int32
	Ended                         *time.Time
	Created                       time.Time
	By                            Name
	Obligations                   []RevRecObligation
	Active, ScheduleShown         bool
	Schedule                      *RevRecSchedule
	Edit                          string
	Activate                      *RevRecAction
	Done                          i18n.Key
	Refusal, ScheduleRefusal      *Refusal
}

// RevRecNewForm is the page that creates a confirmed sales order's
// revenue contract: the order as read (its number, customer, status and
// net value, when the person may read it), the form, what the API refused
// of the order's read or of the creation, Missing when the address names
// no order, Barred for a person who may not create contracts and Pending
// for one who may read them when the order has none yet.
type RevRecNewForm struct {
	Order, OrderPath, Number string
	Customer                 PartyName
	Status                   Label
	Net                      *Money
	CSRF, Key                string
	Missing, Barred, Pending bool
	Refusal, OrderRefusal    *Refusal
}

// RevRecEditLine is an obligation on the form: its number, its order
// item's description and its value.
type RevRecEditLine struct {
	No          int32
	Description string
	Net         Money
}

// RevRecEditForm is the form that sets a draft contract's obligations:
// the contract's order, its currency, the obligations, what was typed and
// what is wrong with each field by its name, the API's refusal, Fixed for
// a contract that is no draft (no form) and Barred for a person who may
// not change contracts.
type RevRecEditForm struct {
	ID, Order, CSRF, ETag, Key string
	Currency                   string
	Lines                      []RevRecEditLine
	Values                     map[string]string
	Errors                     map[string]FormSaid
	Refusal                    *Refusal
	Fixed, Barred              bool
}

// RevRecRunRow is a recognition run in the list; Reversed for one no
// longer in force (V047).
type RevRecRunRow struct {
	Path, Company                string
	Year, Period                 int32
	Posted, At                   time.Time
	Contracts, Entries           int32
	Revenue, Assets, Liabilities Money
	By                           Name
	Reversed                     bool
}

// RevRecRunList is the runs' list: a company's or every one, the latest
// posting date first, with the way to a new run.
type RevRecRunList struct {
	Companies []Option
	Rows      []RevRecRunRow
	New, More string
	Invalid   bool
	Refusal   *Refusal
}

// RevRecPosting is a contract a run posted for: its sales order and
// contract, customer, cumulative amounts, position and what it moved
// revenue by, and its journal entry and, once the run was reversed, the
// entry reversing it (each linked where the person may open entries).
type RevRecPosting struct {
	Order, Contract                                  string
	Customer                                         PartyName
	Recognized, Billed, Assets, Liabilities, Revenue Money
	Entry, EntryPath                                 string
	Reversal, ReversalPath                           string
}

// RevRecRunDoc is a recognition run's page: the run, its totals, a page of
// its postings and what was just done; Reversal once it was reversed
// (V047).
type RevRecRunDoc struct {
	Company                                          string
	Year, Period, Contracts, Entries                 int32
	Posted, At                                       time.Time
	By                                               Name
	Recognized, Billed, Assets, Liabilities, Revenue Money
	Postings                                         []RevRecPosting
	More                                             string
	Done                                             i18n.Key
	Reversal                                         *RevRecReversal
	Reverse                                          *RevRecReverseForm
	Refusal                                          *Refusal
}

// RevRecReverseForm is the form that reverses a run in force (V047), for
// a person who may run recognition: sent at the run's ETag with its own
// key, the reason typed and what is wrong with it.
type RevRecReverseForm struct {
	CSRF, ETag, Key, Reason string
	ReasonErr               i18n.Key
	Action                  string
}

// RevRecReversal is when, by whom and why a run was reversed, as the API
// gives it.
type RevRecReversal struct {
	At     time.Time
	By     Name
	Reason string
}

// RevRecRunForm is the form that runs recognition: the company, year and
// period typed and what is wrong with each, the API's refusal, and Barred
// for a person who may not run it.
type RevRecRunForm struct {
	Picks                                FiscalPicks // the years and the regular periods to choose from
	Companies                            []Option
	Company, Year, Period                string
	CompanyError, YearError, PeriodError i18n.Key
	CSRF, Key                            string
	Refusal                              *Refusal
	Barred                               bool
}
