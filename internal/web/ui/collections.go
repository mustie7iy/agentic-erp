package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Collections: the collection worklist, the dunning runs with their
// notices, confirmation and cancellation, and the dispute cases with their
// resolution and closing (batch 119, lane collections; ADR-0085): the
// lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// Collection. Every amount is the API's (ADR-0065: a notice's charges and
// interest as the run computed them); the views add, net and round
// nothing.

// CollectionsPath is the collection worklist, DunningPath the dunning
// runs' list, DisputesPath the dispute cases'.
const (
	CollectionsPath = "/collections"
	DunningPath     = "/dunning"
	DisputesPath    = "/disputes"
)

// DunningRunPath is a dunning run's page.
func DunningRunPath(id string) string { return DunningPath + "/" + id }

// DisputePath is a dispute case's page: the customer invoice it disputes
// links to it.
func DisputePath(id string) string { return DisputesPath + "/" + id }

// DunningStartPath is where a new dunning run is posted: under the list,
// so a sign-in again comes back to it.
const DunningStartPath = DunningPath + "/new"

// The decisions on a dunning run and on a dispute case, by the verb of
// their route.
const (
	DunningConfirm = "confirm"
	DunningCancel  = "cancel"
	DisputeResolve = "resolve"
	DisputeClose   = "close"
)

// The fields of the lane's forms and filters besides the shared ones.
const (
	FieldCollector  = "collector"
	FieldResolution = "resolution"
	// FieldAccepted is an item's accepted amount, its item number after it.
	FieldAccepted = "accepted_"
	// CollectorMine is the worklist's filter of the person's own customers,
	// as the API takes it.
	CollectorMine = "me"
)

// CollectionsFor is the worklist with the query, "" values left out.
func CollectionsFor(q url.Values) string { return listPath(CollectionsPath, q) }

// DunningFor is the dunning runs' list with the query.
func DunningFor(q url.Values) string { return listPath(DunningPath, q) }

// DisputesFor is the dispute cases' list with the query.
func DisputesFor(q url.Values) string { return listPath(DisputesPath, q) }

// CollectionWorklist is the worklist page: the company, key date and
// collector chosen, the API's totals over every customer listed, a page of
// customers with the next page's path, and why there are none.
type CollectionWorklist struct {
	Companies    []Option // nil: the companies could not be listed
	Company      string   // the company the worklist is of, its statements' too
	KeyDate      string
	Collector    string
	KeyDateError i18n.Key
	Invalid      bool     // a filter in the address is not valid
	Choose       bool     // no company or key date is chosen yet
	Refusal      *Refusal // the API's refusal of the worklist
	Totals       *CollectionTotals
	Rows         []CollectionCustomer
	More         string
	Statements   bool // the person may read a customer's account statement
	Blocks       bool // the person may read the dunning blocks
}

// CollectionTotals are the worklist's totals over every customer it
// lists, as the API gives them.
type CollectionTotals struct {
	Company           string
	CompanyName       string
	KeyDate           time.Time
	Customers         int32
	Open              Money
	Overdue           Money
	Disputed          Money
	DisputeCases      int32
	Promised          Money
	Resubmissions     int32
	ResubmissionsOwed Money
}

// CollectionCustomer is one customer of the worklist with what it owes,
// its dunning, its disputes and promises, its last contact and its
// collector, as the API gives them.
type CollectionCustomer struct {
	ID              string
	Number, Name    string
	Overdue, Open   Money
	OldestDue       time.Time
	Level           int32
	LastDunned      *time.Time
	Disputed        *Money // nil: no open case
	DisputeCases    int32
	Promised        *Money // nil: no open promise
	BrokenPromises  int32
	LastContact     *time.Time
	Outcome         string // the outcome's name, data
	Collector       string
	CollectorActive bool
}

// DunningRunRow is one run of the list.
type DunningRunRow struct {
	Path        string
	Company     string
	CompanyName string
	KeyDate     time.Time
	Status      Label
	Notices     int32
	Overdue     Money
	Total       Money
	Started     time.Time
}

// DunningStartForm starts a run (createDunningRun): a company and a key
// date, a fresh idempotency key, and what is wrong with what was sent.
type DunningStartForm struct {
	CSRF         string
	Key          string
	Companies    []Option
	KeyDate      string
	CompanyError i18n.Key
	KeyDateError i18n.Key
}

// DunningList is the runs' list: the status tabs, the company filter, a
// page of runs with the next page's path, the form that starts one for a
// person who may, and the API's refusals.
type DunningList struct {
	Tabs         []StatusTab
	Status       string
	Companies    []Option // nil: the companies could not be listed
	Invalid      bool
	Rows         []DunningRunRow
	More         string
	Start        *DunningStartForm
	Refusal      *Refusal
	StartRefusal *Refusal
}

// DunningRunHeader is a run as its page's header shows it.
type DunningRunHeader struct {
	ID              string
	Company         string
	CompanyName     string
	KeyDate         time.Time
	Status          Label
	Currency        string
	Notices, Items  int32
	Overdue         Money
	Charges         Money
	Interest        Money
	Total           Money
	GraceDays       int32
	Minimum         Money
	InterestRate    string
	BelowMinimum    int32
	BelowAmount     Money
	Disputed        int32
	DisputedAmount  Money
	Blocked         int32
	BlockedAmount   Money
	Promised        int32
	PromisedAmount  Money
	ChargeDocuments int32
	Cancellation    string // the reason given, data
	Started         time.Time
}

// DunningNoticeRow is one notice of the run: its customer, level and
// amounts as the run computed them, the debit memo its charges were
// posted with once confirmed, and its items.
type DunningNoticeRow struct {
	Customer, CustomerName string
	Level                  int32
	Items                  int32
	Overdue                Money
	Charge                 Money
	Interest               Money
	Total                  Money
	Memo                   *DunningMemo
	Lines                  []DunningItemRow
	Letter                 string // the notice written out as its letter (lane scrdun)
}

// DunningMemo is the customer debit memo a notice's charges and interest
// were posted with, and its status (reversed once the run is cancelled).
type DunningMemo struct {
	Path   string
	Number string
	Status Label
}

// DunningItemRow is one item of a notice, or an item the run left out for
// its dispute case (Case: the case's page).
type DunningItemRow struct {
	Customer    string
	Document    string
	Reference   string
	Due         time.Time
	DaysOverdue int32
	Amount      Money
	Local       Money
	Previous    int32
	Level       int32
	Interest    *Money
	Case        string
}

// DunningAction is one decision on the run: its verb, where it is posted,
// the run's ETag and a fresh key, and what was typed and is wrong with it
// when it comes back refused.
type DunningAction struct {
	Verb      string
	Action    string
	CSRF      string
	ETag      string
	Key       string
	Text      string
	TextError i18n.Key
}

// DunningRunPage is a run's page: its header, what was done or refused,
// the person's decisions or why there are none, a page of its notices and
// the items it left out for their dispute cases.
type DunningRunPage struct {
	Header        DunningRunHeader
	Done          i18n.Key
	Refusal       *Refusal
	Actions       []DunningAction
	Why           i18n.Key
	Notices       []DunningNoticeRow
	NoticesError  *Refusal
	More          string
	DisputedItems []DunningItemRow
	// The run's e-mails (lane scrdun): what sending it just queued, and
	// the ways to its e-mails and to the addresses they go to.
	Sent       *DunningSent
	Emails     string
	Recipients string
}

// DisputeRow is one dispute case of the list.
type DisputeRow struct {
	Path         string
	Customer     string
	CustomerName string
	Document     string
	Reference    string
	Disputed     Money
	Reason       string
	Assignee     string
	Status       Label
	Opened       time.Time
}

// DisputeList is the cases' list: the status tabs, the company filter, a
// page of cases with the next page's path, and the API's refusal.
type DisputeList struct {
	New       string // the form that opens a case, for a person who may
	Tabs      []StatusTab
	Status    string
	Companies []Option // nil: the companies could not be listed
	Invalid   bool
	Rows      []DisputeRow
	More      string
	Refusal   *Refusal
}

// DisputeItem is one item of a case: the journal line it disputes, the
// amounts disputed and accepted, and the credit memo that resolved it.
type DisputeItem struct {
	No            int32
	Document      string
	Reference     string
	Disputed      Money
	LocalDisputed Money
	Accepted      *Money
	Memo          string // the credit memo's page, "" for none
	MemoNumber    string
}

// DisputeCaseView is a case as its page shows it.
type DisputeCaseView struct {
	ID            string
	Company       string
	CompanyName   string
	Customer      string
	CustomerName  string
	CustomerPath  string
	Document      string
	Reference     string
	Payment       string // the short payment the case was opened from (V078), "" for none
	PaymentPath   string
	Disputed      Money
	LocalDisputed Money
	Reason        string
	Assignee      string
	Note          string
	Status        Label
	Opened        time.Time
	CloseReason   string
	ClosedBy      string
	ClosedAt      *time.Time
	Resolution    Label
	Accepted      *Money
	LocalAccepted *Money
	PostingDate   *time.Time
	WriteOff      string // the write-off entry's number
	Items         []DisputeItem
}

// DisputeResolveForm resolves an open case by credit memo or write-off:
// the resolution, the reason, an optional posting date and per item the
// amount accepted (none typed: every item in full), with what was typed
// and is wrong with it when it comes back refused.
type DisputeResolveForm struct {
	Action          string
	CSRF            string
	ETag            string
	Key             string
	Currency        string // the case's, which the amounts are in
	Resolution      string
	Reason          string
	PostingDate     string
	Items           []DisputeAccepted
	ResolutionError i18n.Key
	ReasonError     i18n.Key
	DateError       i18n.Key
}

// DisputeAccepted is the amount typed as accepted of one item of the
// case, in the case's currency, and what is wrong with it.
type DisputeAccepted struct {
	No       int32
	Document string
	Currency string
	Value    string
	Error    i18n.Key
}

// DisputeCloseForm closes an open case as accepted or rejected with a
// reason.
type DisputeCloseForm struct {
	Action       string
	CSRF         string
	ETag         string
	Key          string
	Outcome      string
	Reason       string
	OutcomeError i18n.Key
	ReasonError  i18n.Key
}

// DisputePage is a case's page: the case, what was done or refused, and
// the person's decisions on it while it is open, or why there are none.
type DisputePage struct {
	Case    DisputeCaseView
	Done    i18n.Key
	Refusal *Refusal
	Resolve *DisputeResolveForm
	Close   *DisputeCloseForm
	Update  *DisputeUpdateForm
	Why     i18n.Key
}
