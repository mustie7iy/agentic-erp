package ui

import (
	"net/url"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Outbound deliveries: the list, a delivery with its picking, goods issue
// (whole or partial), reversal, short close, cancellation, trade
// compliance release and proof of delivery, and the form that delivers a
// sales order from stock (batch 120, lane outbound; ADR-0083, ADR-0085):
// the lane's views, each a Go function that fills a ds page template
// inside Screen (README.md). The texts are the i18n keys that begin with
// Outbound. Delivery… is the suppliers' delivery performance (Purchasing)
// and SalesOrderDelivery a delivery confirmed on a sales order.

// OutboundDeliveriesPath is the outbound deliveries' list,
// NewOutboundDeliveryPath the form that delivers a sales order from
// stock, which it takes in OutboundOrder (the order's id).
const (
	OutboundDeliveriesPath  = "/outbound-deliveries"
	NewOutboundDeliveryPath = OutboundDeliveriesPath + "/new"
	OutboundOrder           = "order"
)

// OutboundPartial is the segment after a delivery's id of the form that
// posts a partial goods issue, in its routes' patterns.
const OutboundPartial = "partial"

// OutboundDeliveryPath is an outbound delivery's page: a sales order's
// deliveries link a goods issue's delivery to it.
func OutboundDeliveryPath(id string) string { return OutboundDeliveriesPath + "/" + id }

// NewOutboundDeliveryFor is the form that delivers a sales order from
// stock: the order's page links to it.
func NewOutboundDeliveryFor(order string) string {
	return NewOutboundDeliveryPath + "?" + url.Values{OutboundOrder: {order}}.Encode()
}

// OutboundPartialPath is the form of a delivery's partial goods issue.
func OutboundPartialPath(id string) string { return OutboundDeliveryPath(id) + "/" + OutboundPartial }

// OutboundFor is the deliveries' list with the query, "" values left out.
func OutboundFor(q url.Values) string { return listPath(OutboundDeliveriesPath, q) }

// The verbs of a delivery's actions, each the last segment of the path
// its form posts to.
const (
	OutboundPick           = "pick"
	OutboundIssue          = "goods-issue"
	OutboundReverse        = "reverse"
	OutboundReversePartial = "reverse-partial"
	OutboundCloseShort     = "close-short"
	OutboundCancel         = "cancel"
	OutboundRelease        = "release"
	OutboundProof          = "proof-of-delivery"
)

// The fields of the outbound screens' forms besides the shared ones: the
// sales order typed by its number, the storage location (with its plant)
// a delivery ships from, a partial goods issue's number, a short
// closure's reason code, who signed for a delivery, and an item received
// damaged. A form's lines send FieldDeliveryItem, FieldDeliveryUnit and
// FieldDeliveryQuantity, as a sales order's delivery does.
const (
	FieldOutboundOrderNumber = "order_number"
	FieldOutboundLocation    = "location"
	FieldOutboundIssueNo     = "goods_issue_no"
	FieldOutboundReasonCode  = "reason_code"
	FieldOutboundSignedBy    = "signed_by"
	FieldOutboundDamaged     = "damaged"
	// OutboundOpStock is the form's submit that shows the stock at the
	// location chosen and sends nothing.
	OutboundOpStock = "stock"
)

// OutboundList is a page of outbound deliveries: the statuses as tabs,
// the filters, the rows, the next page's path, the order the list is of
// (its page's path, "" for every order or one the person may not open),
// the form of a new delivery ("" for a person who may not create one),
// and what takes the rows' place: an order number that names no order, a
// filter that is not valid, or the API's refusal.
type OutboundList struct {
	Tabs                  []StatusTab
	Filters               OutboundFilters
	Rows                  []OutboundRow
	More, Order, New      string
	OrderUnknown, Invalid bool
	Refusal               *Refusal
}

// OutboundFilters are the list's filters as the query names them: the
// status and the order (an id) the bar keeps, the companies to choose
// from, the order number and the delivery number typed.
type OutboundFilters struct {
	Status, Order, OrderNumber, Number string
	Companies                          []Option
}

// OutboundRow is a delivery in the list, each value as the API names it.
type OutboundRow struct {
	Path, Number, Order, Plant, Location string
	Customer                             PartyName
	Status, Picking                      Label
	Issued                               *time.Time
}

// OutboundPage is a delivery's page: what the API says of it, the pages
// it leads to (each "" where the person may not open it), its actions or
// why there are none, and what was just done or refused.
type OutboundPage struct {
	ID, Number, Company, Customer, Order, Plant, Location string
	Status, Picking                                       Label
	Next                                                  i18n.Key
	Created                                               time.Time
	Items                                                 []OutboundItem
	StockUnread                                           bool
	Cost                                                  *Money
	Issue, Reversal                                       *OutboundMove
	ClosedShort, Cancelled                                *OutboundClosed
	Partials                                              []OutboundPartialIssue
	Compliance                                            *OutboundCompliance
	Proof                                                 *OutboundProofView
	Links                                                 OutboundLinks
	Actions                                               OutboundActions
	Done                                                  i18n.Key
	Refusal                                               *Refusal
}

// OutboundLinks are the pages a delivery leads to: its order, its
// customer, the form that bills the order once goods are issued, and its
// audit trail.
type OutboundLinks struct{ Order, Customer, Bill, Audit string }

// OutboundItem is an item of a delivery: the order item it delivers, its
// material by number (its page's path, "" where the person may not open
// it), its quantities in its unit, the unrestricted stock of the material
// at the delivery's location in the material's base unit ("" where it was
// not read) and, once issued, its cost of goods sold.
type OutboundItem struct {
	No, OrderItem                             int32
	Material, MaterialPath, Description, Unit string
	Quantity, Picked, Open, Stock, StockUnit  string
	Cost                                      *Money
}

// OutboundMove is a goods issue or its reversal: its date and material
// document (its page's path, "" where the person may not open it).
type OutboundMove struct {
	Date           time.Time
	Document, Path string
}

// OutboundClosed is a delivery's short closure or cancellation: its date,
// the reason's code and text (a person's or the configuration's: data)
// and a closure's note.
type OutboundClosed struct {
	Date               time.Time
	Code, Reason, Note string
}

// OutboundPartialIssue is a partial goods issue: its number, its material
// document, its cost, its reversal once reversed, and the form that
// reverses it (nil where it may not be).
type OutboundPartialIssue struct {
	No       int32
	Issue    OutboundMove
	Items    []OutboundIssued
	Cost     Money
	Reversal *OutboundMove
	Reverse  *OutboundAction
}

// OutboundIssued is what a partial goods issue issued of one of the
// delivery's items: the item's number and the quantity in its unit.
type OutboundIssued struct {
	No             int32
	Quantity, Unit string
}

// OutboundCompliance is a delivery's trade compliance screening: its
// status, the service's reason code, and who released it by hand, when.
type OutboundCompliance struct {
	Status     Label
	Reason, By string
	At         *time.Time
}

// OutboundProofView is the customer's receipt as confirmed: the day, who
// signed for it, who recorded it and when, and every item as received.
type OutboundProofView struct {
	Received     time.Time
	SignedBy, By string
	At           time.Time
	Items        []OutboundProofItem
}

// OutboundProofItem is an item as the customer received it.
type OutboundProofItem struct {
	No                                 int32
	Unit, Issued, Received, Difference string
	Reason                             Label
}

// OutboundActions are a delivery's forms in its status (nil where it
// takes none or the person may not), the partial goods issue's form's
// path, and why there are none.
type OutboundActions struct {
	Pick, Proof                                 *OutboundLinesForm
	Issue, Reverse, Release, CloseShort, Cancel *OutboundAction
	Partial                                     string
	Why                                         i18n.Key
}

// OutboundAction is one action's form on a delivery: where it posts, the
// CSRF token, the delivery's ETag as If-Match and the form's own
// idempotency key, a partial goods issue's number, what the person typed
// (a reason's code and text) and what is wrong with it. Primary is the
// page's one primary action.
type OutboundAction struct {
	Action, CSRF, ETag, Key string
	IssueNo                 int32
	Code, Text              string
	CodeError, TextError    i18n.Key
	Primary                 bool
	Reasons                 Lookup // a short closure's: the tenant's shortfall reasons, chosen from
}

// OutboundLinesForm is a form with a line per item: the picked
// quantities, a partial goods issue's, the customer's receipt (with its
// day and who signed) or a new delivery's; each holds what was typed and
// what is wrong with it.
type OutboundLinesForm struct {
	Action, CSRF, ETag, Key string
	Lines                   []OutboundLine
	LinesError              i18n.Key
	Date, SignedBy          string
	DateError, SignedError  i18n.Key
	Primary                 bool
}

// OutboundLine is a line of such a form: the item, its unit, the
// quantities the API gives of it in the form's columns' order (Shown),
// what was typed, whether it was received damaged, and what is wrong
// with it.
type OutboundLine struct {
	No                       int32
	Description, Unit, Value string
	Shown                    []OutboundQty
	Damaged                  bool
	Error                    i18n.Key
}

// OutboundQty is a quantity in its unit, as the API gives it; none
// where both are "".
type OutboundQty struct{ Value, Unit string }

// OutboundPartialForm is the page of a delivery's partial goods issue: the
// delivery's number and id, the form (nil for a delivery that takes
// none), whether the person may not post goods issues, and the API's
// refusal of what was sent.
type OutboundPartialForm struct {
	ID, Number string
	Form       *OutboundLinesForm
	Barred     bool
	Refusal    *Refusal
}

// OutboundForm is the form that delivers a sales order from stock. Barred
// is a person who may not create deliveries, NoOrder a form opened
// without an order (it asks for the order's number, OrderError what is
// wrong with it), Invalid one whose order is no id. Order is the order
// read; Locations the storage locations it may ship from, each with its
// plant, and LocationsUnread why there are none; Lines its items of a
// material with what is ordered, delivered, held by deliveries and, once
// a location is chosen, in stock there (Stock), or why not (StockUnread).
type OutboundForm struct {
	Barred, NoOrder, Invalid bool
	OrderID, OrderNumber     string
	OrderError               i18n.Key
	CSRF, Key                string
	Order                    *OutboundOrderView
	OrderRefusal             *Refusal
	Locations                []Option
	Location                 string
	LocationError            i18n.Key
	LocationsUnread          i18n.Key
	Lines                    []OutboundLine
	LinesError, StockUnread  i18n.Key
	Stock                    bool
	Refusal                  *Refusal
}

// OutboundOrderView is the sales order a form delivers: its number, its
// page's path ("" where the person may not open it), its customer and
// company, and its plant (a fixed plant: its deliveries ship from there).
type OutboundOrderView struct {
	Number, Path, Customer, Company, Plant string
}
