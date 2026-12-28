package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Tax: the registrations with their periods, a return's draft and the returns (batch 117, lane tax; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Tax.
//
// Tax is a legal area (ADR-0049): a return's boxes, their labels and
// their amounts are the country pack's and the API's, shown as they are
// given. The workspace names no box, adds no rate or rule and does no
// arithmetic on them; a registration's number is shown by what the API
// gives of it (its last characters).

// TaxPath is the tax registrations' list.
const TaxPath = "/tax"

// TaxRegistrationsPath is under which a registration's page is, and
// TaxReturnsPath a return's.
const (
	TaxRegistrationsPath = TaxPath + "/registrations"
	TaxReturnsPath       = TaxPath + "/returns"
)

// TaxListPath is the registrations' list with the query, "" values left
// out.
func TaxListPath(q url.Values) string { return listPath(TaxPath, q) }

// The decisions on a return, by the verb of their route; TaxPrepare is
// the route a registration's return is prepared at.
const (
	TaxPrepare  = "prepare"
	TaxFile     = "file"
	TaxWithdraw = "withdraw"
)

// The tax forms' fields besides the reason (FieldComment): the period and
// the kind of the return to prepare, and the authority's confirmation of
// a filing.
const (
	FieldPeriodStart  = "period_start"
	FieldReturnKind   = "kind"
	FieldConfirmation = "confirmation_number"
	FieldFiledOn      = "filed_on"
)

// TaxRegistrationRow is one registration of the list: its company by
// code and name (Company "" when it could not be named), a tax group's
// other members by their codes, and the number by its last characters,
// as the API gives it.
type TaxRegistrationRow struct {
	Path        string
	Code        string
	CompanyCode string
	Company     string
	Members     []string
	Authority   string
	NumberLast4 string
	ReturnType  string
	Frequency   Label
	First       time.Time
	Last        *time.Time // nil while the registration runs
	Status      Label
}

// TaxFilters are the list's filters as chosen.
type TaxFilters struct {
	Companies   []Option // nil: the companies could not be listed, so no choice is offered
	Authority   string
	Authorities Lookup // the authorities the tenant's registrations are with
}

// TaxRegistrationList is the registrations' list: the filters, a page of
// registrations with the next page's path, and the API's refusal.
type TaxRegistrationList struct {
	Filters TaxFilters
	Rows    []TaxRegistrationRow
	More    string
	Refusal *Refusal
	Invalid bool
}

// TaxPeriodRow is one filing period of a registration; Draft is its draft
// return's page, "" for a person who may not read returns.
type TaxPeriodRow struct {
	Start, End time.Time
	Draft      string
}

// TaxReturnRow is one return of a registration.
type TaxReturnRow struct {
	Path       string
	Start, End time.Time
	Kind       Label
	Status     Label
	ReturnType string
	PreparedBy Name
	PreparedAt time.Time
}

// TaxReturnList is a page of a registration's returns, or the API's
// refusal to list them.
type TaxReturnList struct {
	Rows    []TaxReturnRow
	More    string
	Refusal *Refusal
}

// TaxRegistrationPage is one registration: its code, the date its
// periods are listed up to (the company's today, in the time zone the API
// names), a page of its periods and, for a person who may read returns,
// of its returns.
type TaxRegistrationPage struct {
	Code        string
	UpTo        time.Time
	TimeZone    string // "" when the API names none
	Periods     []TaxPeriodRow
	PeriodsMore string
	Returns     *TaxReturnList // nil: the person may not read returns
	AuditFiles  string         // the registration's audit files; "" for a person who may not read them
}

// TaxBox is one box of a return as the API gives it: the country pack's
// code and label, its kind, its amount and the part of it from
// prior-period items; a prepared return's box has the period's figure
// after the return besides. Items is absent for a box computed from
// others; Drill is the page of the items a draft's box sums.
type TaxBox struct {
	Code      string
	Label     string
	Kind      Label
	Amount    Money
	Prior     Money
	Corrected *Money
	Items     *int64
	Drill     string
}

// TaxPrior are a return's prior-period items as the API gives them.
type TaxPrior struct {
	Items     int64
	Tax       Money
	Threshold *Money // nil: the pack sets none
	Above     bool
}

// TaxSummary is what a draft and a prepared return share: the
// registration, the return's type and name, its period, the country pack
// that defines its boxes, its currency and items, and the boxes.
type TaxSummary struct {
	Registration string // the registration's page
	Code         string // the registration's code
	ReturnType   string
	ReturnName   string
	Start, End   time.Time
	PackCountry  string
	PackVersion  string
	Currency     string
	Items        int64
	Prior        TaxPrior
	Boxes        []TaxBox
}

// TaxItemRow is one tax item a draft's box sums; Entry is its journal
// entry's page, "" for a person who may not read entries.
type TaxItemRow struct {
	Entry       string
	Document    string
	ItemNo      int32
	TaxDate     time.Time
	Posting     time.Time
	CompanyCode string
	TaxCode     string
	Component   string
	Direction   Label
	Base        Money
	Tax         Money
	Recoverable Money
	BoxAmount   Money
	Prior       bool
}

// TaxItems are a page of the items a draft's box sums, or the API's
// refusal to list them.
type TaxItems struct {
	Box     string
	Rows    []TaxItemRow
	More    string
	Refusal *Refusal
}

// TaxPrepareForm prepares the draft's return (prepareTaxReturn): the
// period, the kind chosen and a fresh idempotency key.
type TaxPrepareForm struct {
	Action string
	CSRF   string
	Key    string
	Period string
	Kind   string
}

// TaxDraftPage is a registration's draft return of a period: the draft
// with, when a box was asked for, its items, the form that prepares it
// for a person who may, and the API's refusals; Invalid when the address
// names no period.
type TaxDraftPage struct {
	Registration   string // the registration's page
	Draft          *TaxSummary
	Items          *TaxItems
	Prepare        *TaxPrepareForm
	Refusal        *Refusal // the draft's
	PrepareRefusal *Refusal
	Invalid        bool
	NotEnded       bool // the period has not ended on the company's date: no draft yet, which is no error
}

// TaxFiling is the filing a person recorded.
type TaxFiling struct {
	Number     string
	FiledOn    time.Time
	RecordedBy Name
	RecordedAt time.Time
}

// TaxDecision is who withdrew or rejected a return, and why.
type TaxDecision struct {
	By      Name
	At      time.Time
	Comment string
}

// TaxReturnForm is one decision on a return (ADR-0052 §7): the return's
// ETag as If-Match, a fresh idempotency key, what the person typed and
// what is wrong with it.
type TaxReturnForm struct {
	Verb        string
	Action      string
	CSRF        string
	ETag        string
	Key         string
	Number      string
	FiledOn     string
	Text        string
	NumberError i18n.Key
	DateError   i18n.Key
	TextError   i18n.Key
}

// TaxReturnPage is one prepared return: its snapshot, status and who
// moved it, its approval request's page (Request, "" for a person who
// may not read requests), the return it amends, the person's decisions,
// a notice of what was just done and the API's refusal of what was
// asked.
type TaxReturnPage struct {
	Summary    TaxSummary
	Kind       Label
	Status     Label
	Amends     string
	PreparedBy Name
	PreparedAt time.Time
	ApprovedBy *Name
	ApprovedAt *time.Time
	Hash       string
	Request    string
	Filing     *TaxFiling
	Decision   *TaxDecision
	Actions    []TaxReturnForm
	Done       i18n.Key
	Refusal    *Refusal
}
