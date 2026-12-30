package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Quotations: the list, a quotation with its revisions, its form, its
// acceptance, decline and revision (batch 119, lane quotations; ADR-0085):
// the lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with
// Quotation.

// QuotationsPath is the quotations' list, NewQuotationPath the form of a
// new one.
const (
	QuotationsPath   = "/quotations"
	NewQuotationPath = QuotationsPath + "/new"
)

// QuotationPath is a quotation's page: the sales order made from one links
// to it.
func QuotationPath(id string) string { return QuotationsPath + "/" + id }

// The segments after a quotation's id: the customer's acceptance and
// decline recorded (POST), the form that revises it, and the sales order
// made from it (POST).
const (
	QuotationAccept  = "accept"
	QuotationDecline = "decline"
	QuotationRevise  = "revise"
	QuotationToOrder = "order"
)

// QuotationRevisePath is the form that revises a quotation.
func QuotationRevisePath(id string) string { return QuotationPath(id) + "/" + QuotationRevise }

// QuotationsFor is the list with the query, "" values left out.
func QuotationsFor(q url.Values) string { return listPath(QuotationsPath, q) }

// The quotation form's fields besides the shared ones (FieldCompany,
// FieldCurrency, FieldComment, FieldOp, FieldIdempotency, FieldIfMatch and
// the items' FieldItem…): the customer by number, the validity, a new
// item's key (FieldItemKey, as the contracts'), unit price and tax jurisdiction, and on a revision an
// item's new quantity, by the prefix and the item's number, and the items
// removed.
const (
	FieldQuotationCustomer = "customer"
	FieldValidUntil        = "valid_until"
	FieldQuotationPrice    = "item_unit_price"
	FieldItemArea          = "item_tax_jurisdiction"
	FieldRevisedQuantity   = "revised_quantity_"
	FieldRevisedRemove     = "revised_remove"
)

// MaxQuotationLines is the most new items the form holds at once.
const MaxQuotationLines = 50

// QuotationRow is one quotation of the list.
type QuotationRow struct {
	Path, Number, Company string
	Customer              PartyName
	Date, ValidUntil      time.Time
	Net                   Money
	Status                Label
	Revision              int32
}

// QuotationFilters are the list's filters as the person chose them: the
// status (a tab), the company and a document number.
type QuotationFilters struct {
	Status, Number string
	Companies      []Option
}

// QuotationList is the quotations' list: a page of them, the next page's
// path, the filters, whether a new one may be made, and why there are
// none (a filter that is not valid, the API's refusal).
type QuotationList struct {
	Tabs     []StatusTab
	Filters  QuotationFilters
	Rows     []QuotationRow
	More     string
	CanWrite bool
	Invalid  bool
	Refusal  *Refusal
}

// QuotationItem is an item of a quotation as its page shows it.
type QuotationItem struct {
	No                        int32
	Key, Description          string
	Quantity, Unit            string
	Price, Net                Money
	PriceUnit                 int32
	Source                    Label
	Account, TaxCode, TaxArea string
}

// QuotationRevisionRow is a revision of a quotation, with the items it
// changed.
type QuotationRevisionRow struct {
	No                      int32
	At                      time.Time
	By, Reason              string
	NetBefore, NetAfter     Money
	UntilBefore, UntilAfter time.Time
	Items                   []QuotationRevisionItem
}

// QuotationRevisionItem is an item a revision changed, added or removed,
// with its quantity and net value before and after.
type QuotationRevisionItem struct {
	No                  int32
	Description         string
	Change              Label
	QtyBefore, QtyAfter string
	UnitBefore, Unit    string
	NetBefore, NetAfter Money
}

// QuotationOrder is a sales order made from the quotation.
type QuotationOrder struct {
	Path, Number string
	Date         time.Time
	Net          Money
	Status       Label
}

// QuotationAction is the form of one of the quotation's actions: where it
// posts, the CSRF token, the quotation's ETag and the form's idempotency
// key.
type QuotationAction struct {
	Action, CSRF, ETag, Key string
}

// QuotationPage is a quotation's page: what the API says of it, its
// items and revisions, the orders made from it, what was just done, the
// API's refusal of what was asked, and the actions the person may take
// while it is open.
type QuotationPage struct {
	Number, Company, Customer string
	Date, ValidUntil          time.Time
	Net                       Money
	Status                    Label
	Revision                  int32
	Items                     []QuotationItem
	Revisions                 []QuotationRevisionRow
	MoreRevisions             string // the next page of revisions, "" for none
	RevisionsRefusal          *Refusal
	OrdersShown               bool // the person may read sales orders
	Orders                    []QuotationOrder
	OrdersRefusal             *Refusal
	NewOrder                  *QuotationAction // the order made from an accepted quotation, for a person who may make one
	Accept, Decline           *QuotationAction
	Revise                    string
	Why                       i18n.Key // why an open quotation offers no action
	Audit                     string
	Done                      i18n.Key
	Refusal                   *Refusal
}

// QuotationLine is a new item as typed in the form, what is wrong with
// each of its fields by name, and what the API refused of it.
type QuotationLine struct {
	No                                    int
	Key, Description, Quantity, Unit      string
	Price, Account, TaxCode, Jurisdiction string
	Errors                                map[string]i18n.Key
	Refused                               []FieldRefusal
}

// QuotationRevised is an item of the quotation on its revision's form:
// its number, description and unit, the quantity typed, its error and
// whether it is removed.
type QuotationRevised struct {
	No                int32
	Description, Unit string
	Quantity          string
	Error             i18n.Key
	Removed           bool
}

// QuotationForm is the form of a new quotation, or of a quotation's
// revision (Revise): its header, its items and new items, what is wrong
// with them, and the API's refusal. Barred is a person who may not write
// quotations: no form. Closed is a quotation no longer open: nothing to
// revise.
type QuotationForm struct {
	Action, CSRF, Key, ETag string
	Revise                  bool
	Back, Number, Customer  string
	Barred, Closed          bool
	Companies               []Option
	Currency                string
	ValidUntil, Reason      string
	Errors                  map[string]i18n.Key
	Customers, Accounts     []Option
	Items                   []QuotationRevised
	Lines                   []QuotationLine
	LinesError              i18n.Key
	Refusal                 *Refusal
	Picks                   QuotationPicks
	Company                 string // a revision's quotation's company, whose lists its new items take
}

// QuotationPicks are the form's pick lists (ADR-0087): the customers
// and the company's accounts searched, the currencies listed, the units
// offered to every item from one list, and the company's tax codes of
// sales and the jurisdictions they levy listed.
type QuotationPicks struct {
	Customers, Currencies, Accounts, Units, TaxCodes, Regions Lookup
	Keys                                                      Lookup // the item keys in use, searched in the quotation's company
}

// CanAdd reports whether the form takes another new item.
func (f QuotationForm) CanAdd() bool { return len(f.Lines) < MaxQuotationLines }
