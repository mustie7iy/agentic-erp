package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Billing documents: the list, a document, the form that bills a sales
// order, its posting and cancellation (batch 119, lane billing; ADR-0085):
// the lane's views, each a Go function that fills a ds page template inside
// Screen (README.md). The texts are the i18n keys that begin with Billing.

// BillingPath is the billing documents' list, NewBillingPath the form that
// bills a sales order, which it takes in BillingOrder.
const (
	BillingPath    = "/billing"
	NewBillingPath = BillingPath + "/new"
	BillingOrder   = "order"
)

// BillingDocumentPath is a billing document's page: an order's page and
// the customer invoice posted from one link to it.
func BillingDocumentPath(id string) string { return BillingPath + "/" + id }

// NewBillingFor is the form that bills a sales order: the order's page
// links to it.
func NewBillingFor(order string) string {
	return NewBillingPath + "?" + url.Values{BillingOrder: {order}}.Encode()
}

// BillingFor is the billing documents' list with the query, "" values left
// out.
func BillingFor(q url.Values) string { return listPath(BillingPath, q) }

// The verbs of a billing document's actions, each the last segment of the
// path its form posts to.
const (
	BillingPost   = "post"
	BillingCancel = "cancel"
)

// BillingList is a page of billing documents: the statuses as tabs, the
// filters, the rows, the next page's path, the order the list is of
// (its page's path, "" for every order), and a filter that is not valid or
// the API's refusal in the rows' place.
type BillingList struct {
	Tabs    []StatusTab
	Filters BillingFilters
	Rows    []BillingRow
	More    string
	Order   string
	Invalid bool
	Refusal *Refusal
	// Intercompany is the intercompany billings' list, for a person who
	// may read billing documents (lane scrsales).
	Intercompany string
}

// BillingFilters are the list's filters as the query names them: the
// status and the order kept by the bar, the companies to choose from and
// the document number typed.
type BillingFilters struct {
	Status, Order, Number string
	Companies             []Option
}

// BillingRow is a billing document in the list, its customer and order by
// number and name as the API names them.
type BillingRow struct {
	Path, Number, Company, Order, Invoice string
	Customer                              PartyName
	Date                                  time.Time
	Amount                                Money
	Status                                Label
}

// BillingPage is a billing document's page: what the API says of it, the
// pages it links to (each "" where the person may not open it), where it
// stands, its actions or why there are none, and what was just done or
// refused.
type BillingPage struct {
	ID, Number, Company, Customer, Order, PaymentTerm string
	Date                                              time.Time
	Posting                                           *time.Time
	Amount                                            Money
	Status                                            Label
	Items                                             []BillingItem
	Invoice, EntryNumber                              string
	EntryYear                                         int32
	Cancellation                                      *BillingCancellationView
	Links                                             BillingLinks
	Next                                              i18n.Key
	Post, Cancel                                      *BillingAction
	Why                                               i18n.Key
	Done                                              i18n.Key
	Refusal                                           *Refusal
	// BillTo is the party the document is addressed to, Payer the party
	// that pays it and whose open item its invoice is (V251), each by
	// number and name; "" where the API names none.
	BillTo, Payer string
}

// BillingLinks are the pages a billing document leads to: its order, its
// customer, the customer invoice it posted as and that invoice's journal
// entry, the credit memo its cancellation posted and that memo's entry,
// and its audit trail.
type BillingLinks struct {
	Order, Customer, Invoice, Entry, CreditMemo, CreditEntry, Audit string
	// Of a posted document (lane scrsales): the form that returns its
	// items and its returns orders, the form that requests a credit for
	// it and its credit memo requests.
	NewReturns, Returns, NewCredit, Credits string
}

// BillingItem is an item of a billing document: the order item it bills,
// what it is, the quantity billed at the order's price, its amount,
// account and tax code, and what credit memo requests credited of it.
type BillingItem struct {
	No, OrderItem                  int32
	Key, Description               string
	Quantity, Unit                 string
	UnitPrice                      Money
	PriceUnit                      int32
	Amount, Credited               Money
	Account, TaxCode, Jurisdiction string
}

// BillingCancellationView is a billing document's cancellation: its own
// document, date and reason, who cancelled it, and the credit memo it
// posted for a posted document.
type BillingCancellationView struct {
	Number, Reason, CreditMemo, CreditEntry string
	Date                                    time.Time
	By                                      Name
}

// BillingAction is one action's form on a billing document: where it
// posts, the CSRF token, the document's ETag as If-Match and the form's
// own idempotency key, what the person typed and what is wrong with it.
// Posted tells a posted document's cancellation, which posts a credit
// memo, from a created one's, which posts nothing.
type BillingAction struct {
	Action, CSRF, ETag, Key string
	Text, Date              string
	TextError, DateError    i18n.Key
	Posted                  bool
}

// BillingForm is the form that bills a sales order: the order (its id,
// and what the API says of it where the person may read it), the billing
// date, the form's own idempotency key, and the API's refusal of what was
// sent. Barred is a person who may not bill, NoOrder a form opened without
// an order, Invalid one whose order is no id.
type BillingForm struct {
	Barred, NoOrder, Invalid bool
	OrderID, CSRF, Key       string
	Order                    *BillingOrderView
	OrderRefusal             *Refusal
	Date                     string
	DateError                i18n.Key
	Refusal                  *Refusal
}

// BillingOrderView is the sales order a form bills: its number, customer,
// company, date and net value, its page's path ("" where the person may
// not open it), and its items with what is ordered, delivered and billed
// of each, as the API counts them.
type BillingOrderView struct {
	Number, Customer, Company, Path string
	Date                            time.Time
	Amount                          Money
	Items                           []BillingOrderItem
	BillTo, Payer                   string // the order's bill-to party and payer (V251), which its billing documents take
}

// BillingOrderItem is an item of the order a form bills.
type BillingOrderItem struct {
	No                         int32
	Description, Unit          string
	Ordered, Delivered, Billed string
}
