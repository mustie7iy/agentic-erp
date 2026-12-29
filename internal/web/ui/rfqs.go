package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Requests for quotation: the list, a request with its quotations and their comparison, its form, its publication, closing, cancellation and award (batch 118, lane rfqs; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with Rfq.

// RfqsPath is the requests for quotation's list, NewRfqPath the form of a
// new one.
const (
	RfqsPath   = purchasingPath + "/rfqs"
	NewRfqPath = RfqsPath + "/new"
)

// The pages and decisions under a request's page, as its routes name
// them.
const (
	RfqPublish      = "publish"
	RfqClose        = "close"
	RfqCancel       = "cancel"
	RfqAward        = "award"
	RfqComparison   = "comparison"
	RfqNewQuotation = "quotations/new"
)

// The fields of the lane's forms: the requisition a request is created
// from, its due date and its suppliers' numbers; an item's key and
// delivery date (its description, quantity, unit and account are the
// invoice items' names); a quotation's supplier, last day, the items it
// prices, their prices and price units; an award's quotation, what it
// creates and the contract's last day.
const (
	FieldDueDate         = "due_date"
	FieldSuppliers       = "suppliers"
	FieldRfqItemKey      = "item_key"
	FieldRfqItemDelivery = "item_delivery"
	FieldRfqSupplier     = "supplier_id"
	FieldRfqValidUntil   = "valid_until"
	FieldRfqItemNo       = "item_no"
	FieldRfqPrice        = "price"
	FieldRfqPriceUnit    = "price_unit"
	FieldRfqQuotation    = "quotation_id"
	FieldRfqAwardTo      = "award_to"
	FieldRfqValidTo      = "valid_to"
)

// What an award creates, as the API names it.
const (
	RfqToContract = "contract"
	RfqToOrder    = "purchase_order"
)

// RfqPath is a request for quotation's page.
func RfqPath(id string) string { return RfqsPath + "/" + id }

// RfqActionPath is where a request's decision posts to.
func RfqActionPath(id, verb string) string { return RfqPath(id) + "/" + verb }

// RfqComparisonPath is the comparison of a request's quotations.
func RfqComparisonPath(id string) string { return RfqPath(id) + "/" + RfqComparison }

// NewRfqQuotationPath is the form that records a supplier's quotation.
func NewRfqQuotationPath(id string) string { return RfqPath(id) + "/" + RfqNewQuotation }

// RfqsFor is the list with the query.
func RfqsFor(q url.Values) string { return listPath(RfqsPath, q) }

// NewRfqFor is the form of a request created from the requisition of the
// company: its items are the requisition's.
func NewRfqFor(requisition, company string) string {
	return listPath(NewRfqPath, url.Values{FieldRequisition: {requisition}, FieldCompany: {company}})
}

// RfqRow is a request in the list: how many items it asks for and how
// many suppliers it invites.
type RfqRow struct {
	Path      string
	Number    string
	Company   string
	Due       time.Time
	Currency  string
	Items     int
	Suppliers int
	Status    Label
}

// RfqList is the list (listRfqs): the statuses as tabs, the companies to
// filter by, a page of requests, the next page's path, the way to a new
// request for a person who may manage them, and the API's refusal.
type RfqList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []RfqRow
	More      string
	New       string
	Refusal   *Refusal
	Invalid   bool
}

// RfqItem is an item a request asks for: no price. Its key and
// description are what a person typed: data.
type RfqItem struct {
	No          int32
	Key         string
	Description string
	Quantity    string
	Unit        string
	Account     string
	Delivery    *time.Time
}

// RfqLink is a document or a supplier a request names, by its number (a
// supplier's with its name); Path is "" when the person may not read it.
type RfqLink struct {
	Number string
	Name   string
	Path   string
}

// RfqQuotation is a supplier's quotation as recorded: the items it leaves
// out by number (none: it is complete) and its total in its own currency.
type RfqQuotation struct {
	Supplier  string
	Reference string
	Until     time.Time
	Status    Label
	Unquoted  []int32
	Total     Money
}

// RfqAction is a decision on a request, a form of its own: the request's
// ETag as If-Match, the form's idempotency key, and the reason as typed
// with what is wrong with it.
type RfqAction struct {
	Action, CSRF, ETag, Key string
	Reason                  string
	ReasonError             i18n.Key
}

// RfqPage is one request (getRfq) with its quotations
// (listSupplierQuotations): what it asks for and of whom, why it was
// closed, what its award created, the person's decisions on it (nil when
// not offered), what was just done and the API's refusal.
type RfqPage struct {
	Number        string
	Status        Label
	Company       string
	Currency      string
	Due           time.Time
	ClosingReason string
	AwardReason   string
	Contract      *RfqLink
	Order         *RfqLink
	Requisition   *RfqLink
	Items         []RfqItem
	Suppliers     []RfqLink
	Quotations    []RfqQuotation
	Unread        *Refusal // the quotations could not be listed
	Comparison    string
	NewQuotation  string
	Withdraw      *RfqAction     // an awarded request's award withdrawn (lane scrpur)
	Withdrawn     []RfqWithdrawn // the awards withdrawn before
	Publish       *RfqAction
	Close         *RfqAction
	Cancel        *RfqAction
	Done          i18n.Key
	Refusal       *Refusal
}

// RfqLine is an item of a new request as typed, with what is wrong with
// each field by its name.
type RfqLine struct {
	No                                                  int
	Key, Description, Quantity, Unit, Account, Delivery string
	Errors                                              map[string]i18n.Key
}

// RfqForm is a new request's form (createRfq): the company, the currency
// and the due date, the suppliers' numbers, and the items, or the
// requisition they are taken from; what is wrong with each field by its
// name (Wrong is the supplier's number an error names) and the API's
// refusal.
type RfqForm struct {
	Barred      bool // the person may not manage requests: no form
	CSRF, Key   string
	Companies   []Option
	Requisition string // its id; "" for a request with its own items
	Currency    string
	Due         string
	Suppliers   string
	Wrong       string
	Lines       []RfqLine
	Picks       RfqPicks
	CanAdd      bool
	Errors      map[string]i18n.Key
	Refusal     *Refusal
}

// RfqPicks are a new request's pick lists (lookups.go, ADR-0087): the
// currencies listed, the units a list the items' column shares, the
// company's accounts searched.
type RfqPicks struct {
	Currency, Units, Accounts Lookup
	Keys                      Lookup // the item keys in use, searched in the request's company
}

// RfqPriceLine is an item of the request in a quotation's form: the price
// and its unit as typed, with what is wrong with each by its field.
type RfqPriceLine struct {
	No               int32
	Key              string
	Price, PriceUnit string
	Errors           map[string]i18n.Key
}

// RfqQuoteForm records a supplier's quotation (createSupplierQuotation):
// the request's number, page and items, the suppliers invited to choose
// from, the quotation as typed with what is wrong with each field, and
// the API's refusal. Barred: the person may not manage requests; Closed:
// the request takes no quotation (it is not published).
type RfqQuoteForm struct {
	Barred, Closed bool
	Number, Back   string
	Action         string
	CSRF, Key      string
	Suppliers      []Option
	Reference      string
	Until          string
	Currency       string
	Currencies     Lookup // the currencies' pick list (ADR-0087)
	Items          []RfqItem
	Lines          []RfqPriceLine
	Errors         map[string]i18n.Key
	Refusal        *Refusal
}

// RfqRate is the exchange rate the API converted a quotation at.
type RfqRate struct {
	From, To, Rate string
	ValidFrom      time.Time
}

// RfqCompared is a supplier invited in the comparison, as the API ranks
// it: its rank (0: not ranked, Why says why), its quotation's total in
// its own currency and converted into the company's, and the rate used.
type RfqCompared struct {
	Rank      int32
	Supplier  string
	Reference string
	Until     *time.Time
	Why       i18n.Key
	Unquoted  []int32
	Total     *Money
	Converted *Money
	Rate      *RfqRate
}

// RfqPrice is a supplier's price of an item in the comparison: the amount
// in the quotation's currency, converted into the company's when the API
// converted it, and whether the API marks it the lowest.
type RfqPrice struct {
	Amount    Money
	Converted *Money
	Lowest    bool
}

// RfqComparedItem is an item of the request in the comparison: the lowest
// converted amount quoted for it and each answering supplier's price, in
// the order of the suppliers' columns, nil where a supplier gives none.
type RfqComparedItem struct {
	RfqItem
	Lowest *Money
	Prices []*RfqPrice
}

// RfqAwardForm awards the request to one of the quotations the API ranks
// (awardRfq): the request's ETag as If-Match, the form's idempotency key,
// the quotations and what an award may create to choose from, the
// contract's validity and the reason as typed, with what is wrong with
// each field by its name.
type RfqAwardForm struct {
	Action, CSRF, ETag, Key string
	Quotations              []Option
	Targets                 []LabelOption
	ValidFrom, ValidTo      string
	Reason                  string
	Errors                  map[string]i18n.Key
}

// RfqComparisonPage is the comparison of a request's quotations
// (getRfqComparison), as the API computed it: nothing is added, converted
// or ranked here.
type RfqComparisonPage struct {
	Number, Back       string
	Status             Label
	Company            string
	Currency           string
	ComparisonCurrency string
	RateType           string
	AsOf               time.Time
	Invited            int32
	Answered           int32
	Ranked             int32
	Suppliers          []RfqCompared
	Columns            []string // the answering suppliers, a column of prices each
	Items              []RfqComparedItem
	Award              *RfqAwardForm
	Refusal            *Refusal
}

// RfqWithdraw is the verb of an award's withdrawal, under the request's
// page.
const RfqWithdraw = "withdraw-award"

// RfqWithdrawn is an award of the request that was withdrawn, as the API
// keeps it: the supplier that had won, what the award had created and
// its number, the award's reason, and why and when it was withdrawn.
type RfqWithdrawn struct {
	Supplier            string
	To                  Label
	Document            string
	AwardReason, Reason string
	At                  time.Time
}
