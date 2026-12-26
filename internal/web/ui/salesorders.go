package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Sales orders: the list, an order with its changes, deliveries, credit
// exposure and billing documents, its confirmation, cancellation and
// delivery, the release and rejection of its credit block, and the credit
// block worklist (batch 119, lane salesorders; ADR-0085): the lane's views,
// each a Go function that fills a ds page template inside Screen
// (README.md). The texts are the i18n keys that begin with SalesOrder.

// SalesOrdersPath is the sales orders' list, NewSalesOrderPath the form of
// a new one (the lane orderentry's, orderentry.go).
const (
	SalesOrdersPath   = "/sales-orders"
	NewSalesOrderPath = SalesOrdersPath + "/new"
)

// CreditBlocksPath is the worklist of the orders blocked for credit.
const CreditBlocksPath = "/credit-blocks"

// SalesOrderEdit is the segment after an order's id of the form that
// changes it (orderentry.go), in its routes' patterns.
const SalesOrderEdit = "edit"

// SalesOrderPath is a sales order's page: a quotation, a billing document
// and a customer's page link an order to it.
func SalesOrderPath(id string) string { return SalesOrdersPath + "/" + id }

// SalesOrderEditPath is the form that changes a sales order.
func SalesOrderEditPath(id string) string { return SalesOrderPath(id) + "/" + SalesOrderEdit }

// SalesOrderChanges is the segment after an order's id of its changes'
// page: the order's own page holds five reads (ADR-0052 §10: six), so its
// changes, with the names of who made them, are a page of their own.
const SalesOrderChanges = "changes"

// SalesOrderChangesPath is a sales order's changes.
func SalesOrderChangesPath(id string) string { return SalesOrderPath(id) + "/" + SalesOrderChanges }

// The actions on an order, by the verb of their route under its page:
// its confirmation, its cancellation, the release and the rejection of
// its credit block, and a delivery confirmed.
const (
	SalesOrderConfirm = "confirm"
	SalesOrderCancel  = "cancel"
	SalesOrderRelease = "release-credit"
	SalesOrderReject  = "reject-credit"
	SalesOrderDeliver = "deliveries"
	// SalesOrderWithdraw withdraws the rejection of an item's rest (lane
	// scrsales), the item named in FieldWithdrawItem.
	SalesOrderWithdraw = "withdraw-rejection"
	FieldWithdrawItem  = "item_no"
)

// The lane's fields besides those of the other screens: the customer a
// list is of, the credit block it shows, and a delivery's items, each by
// its number and unit with the quantity typed, in the order of the form.
const (
	FieldSalesCustomer    = CustomerFilter
	FieldCreditBlock      = "credit_block"
	FieldDeliveryBlocked  = "delivery_blocked"
	FieldDeliveryItem     = "item_no"
	FieldDeliveryUnit     = "unit"
	FieldDeliveryQuantity = "quantity"
)

// SalesOrdersFor is the orders' list with the query, "" values left out.
func SalesOrdersFor(q url.Values) string { return listPath(SalesOrdersPath, q) }

// CreditBlocksFor is the credit block worklist with the query.
func CreditBlocksFor(q url.Values) string { return listPath(CreditBlocksPath, q) }

// SalesOrderFilters are the orders' list's filters as the person chose
// them: the status (the tabs), the company, the credit block, a document
// number, and the customer a link chose (CustomerName, when a row names
// it).
type SalesOrderFilters struct {
	Status, Number, Customer, CustomerName string
	Companies                              []Option
	Credit                                 []LabelOption
	Blocked                                []LabelOption // by delivery block (V259): "true", "false"
}

// SalesOrderRow is an order of the list.
type SalesOrderRow struct {
	Path, Number   string
	Date           time.Time
	Company        string
	Customer       PartyName
	Net            Money
	Status, Credit Label
	Requested      *time.Time
}

// SalesOrderList is a page of the orders' list, the API's refusal, or
// that a filter is no valid value; New is the new order's form for a
// person who may create one.
type SalesOrderList struct {
	Tabs    []StatusTab
	Filters SalesOrderFilters
	Rows    []SalesOrderRow
	More    string
	New     bool
	Capture bool // the capture of an order from a document, for a person who may capture orders (lane scrsales)
	Invalid bool
	Refusal *Refusal
}

// SalesOrderHeader is an order as the top of its pages shows it.
type SalesOrderHeader struct {
	ID, Number, Company, Customer, CustomerID, Currency, PaymentTerm string
	CustomerPath, Quotation, QuotationPath, Plant                    string
	Date                                                             time.Time
	Requested                                                        *time.Time
	Net                                                              Money
	Status, Credit                                                   Label
	Changes                                                          int32
	Complete                                                         bool
	// DeliveryBlock is the order's delivery block, its code and
	// description ("" none, V259); Partial its partial delivery rule
	// (V260).
	DeliveryBlock string
	Partial       Label
	Tab           string // "" the order, SalesOrderChanges its changes
	// BillTo is the party the order's invoices are addressed to, Payer
	// the party that pays them and whose credit limit the order is
	// checked against (V251), each by number and name as the API gives
	// them (the id where it gives neither).
	BillTo, Payer string
}

// SalesOrderItem is an item of an order as the API gives it: its
// quantities each in the item's unit, its confirmed quantity only where
// the confirmation set one, and whether a change removed or rejected it.
type SalesOrderItem struct {
	No                                     int32
	Key, Description, Unit                 string
	Quantity, Confirmed, Delivered, Billed string
	Price                                  Money
	PriceUnit                              int32
	Net                                    Money
	TaxCode                                string
	Removed, Rejected                      bool
	// Withdrawn: its rejection was withdrawn (T78g); ByOrder: it is billed
	// by the order, not by delivery (V287).
	Withdrawn, ByOrder bool
}

// SalesOrderDelivery is a delivery confirmed on the order: its items by
// number with the quantity delivered; a goods issue's outbound delivery,
// its material document and its reversal's, each linked to its page for a
// person who may read it ("" otherwise).
type SalesOrderDelivery struct {
	No                                     int32
	Outbound, OutboundPath                 string
	Document, DocumentPath                 string
	ReversalDocument, ReversalDocumentPath string
	Date                                   time.Time
	Reversed                               *time.Time
	Items                                  []SalesOrderDeliveryItem
}

// SalesOrderDeliveryItem is an item of a delivery.
type SalesOrderDeliveryItem struct {
	No                          int32
	Description, Quantity, Unit string
}

// SalesOrderBilling is a billing document of the order.
type SalesOrderBilling struct {
	Path, Number, Invoice string
	Date                  time.Time
	Net                   Money
	Status                Label
}

// SalesOrderExposure is the credit exposure of the order's payer in the
// order's company, as getCreditExposure gives it: the order is blocked
// over it.
type SalesOrderExposure struct {
	Currency                        string
	OpenItems, OpenOrders, Exposure Money
	Limit, Available                *Money
	HasLimit, Within                bool
	OpenItemCount, OpenOrderCount   int32
	LimitPath                       string // the payer's credit limit's form, for a person who may set it
	Payer                           string // the order's payer, whose exposure this is (V251)
}

// SalesOrderAction is one action the person may take on the order: a
// real form posting the CSRF token, the order's ETag as If-Match and its
// own idempotency key, with the reason typed where it takes one.
type SalesOrderAction struct {
	Verb, Action, CSRF, ETag, Key string
	Reason                        string
	ReasonError                   i18n.Key
	Item                          int32 // the item whose rejection is withdrawn (SalesOrderWithdraw)
}

// SalesOrderDeliveryForm confirms a delivery of the order's items: the
// date and each item's quantity typed, and what is wrong with them.
type SalesOrderDeliveryForm struct {
	Action, CSRF, Key string
	Date              string
	DateError         i18n.Key
	Lines             []SalesOrderDeliveryLine
	LinesError        i18n.Key
}

// SalesOrderDeliveryLine is an item a delivery may name.
type SalesOrderDeliveryLine struct {
	No                int32
	Description, Unit string
	Quantity          string
	Error             i18n.Key
}

// SalesOrderPage is an order's own page: its items, deliveries and
// billing documents, the customer's exposure while it is blocked, the
// person's actions and the links to the other screens.
type SalesOrderPage struct {
	Header            SalesOrderHeader
	Items             []SalesOrderItem
	Deliveries        []SalesOrderDelivery
	DeliveriesMore    string
	DeliveriesRefusal *Refusal
	Billing           []SalesOrderBilling
	BillingMore       string // the order's billing documents' list, when the card does not hold them all
	BillingRefusal    *Refusal
	BillingHidden     bool // the person may not read billing documents
	Exposure          *SalesOrderExposure
	ExposureRefusal   *Refusal
	Cancelled         *SalesOrderCancelled
	Released          *SalesOrderReleased
	Actions           []SalesOrderAction
	Deliver           *SalesOrderDeliveryForm
	Edit, Bill        string // the order's form and its billing, for a person who may use them
	Ship              string // the form that delivers the order from stock, for a person who may use it
	Revenue           string // the form that creates a confirmed order's revenue contract, for a person who may use it
	Audit             string
	Done              i18n.Key
	Refusal           *Refusal
}

// SalesOrderCancelled is who cancelled the order, when and why.
type SalesOrderCancelled struct {
	By, Reason string
	At         *time.Time
}

// SalesOrderReleased is who released the order's credit block, and when.
type SalesOrderReleased struct {
	By string
	At *time.Time
}

// SalesOrderChange is one change of an order as changeSalesOrder made it.
type SalesOrderChange struct {
	No                        int32
	Version                   int32
	At                        time.Time
	By                        Name
	Reason                    string
	NetBefore, NetAfter       Money
	DateBefore, DateAfter     *time.Time
	TermBefore, TermAfter     string
	CreditBefore, CreditAfter Label
	Items                     []SalesOrderChangeItem
}

// SalesOrderChangeItem is an item a change touched, its values before and
// after.
type SalesOrderChangeItem struct {
	No                                  int32
	Change                              Label
	QuantityBefore, QuantityAfter, Unit string
	NetBefore, NetAfter                 Money
	Reason                              string
}

// SalesOrderChangesPage is a page of an order's changes, the latest
// first, or the API's refusal of them.
type SalesOrderChangesPage struct {
	Header  SalesOrderHeader
	Changes []SalesOrderChange
	More    string
	Refusal *Refusal
}

// CreditBlockRow is an order of the credit block worklist.
type CreditBlockRow struct {
	Path, Number, LimitPath string
	Customer                PartyName
	Payer                   PartyName // the order's payer, whose credit limit blocked it (V251); zero where the API names none
	Date, BlockedOn         time.Time
	Gross, CompanyGross     *Money
	Age                     int32
}

// CreditBlockList is a page of a company's credit block worklist: the
// company's date today and time zone as the API read them, or its refusal.
type CreditBlockList struct {
	Companies    []Option
	Customer     string
	CustomerName string
	Today        *time.Time
	TimeZone     string
	Rows         []CreditBlockRow
	More         string
	NoCompany    bool
	Invalid      bool
	Refusal      *Refusal
}
