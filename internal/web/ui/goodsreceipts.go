package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// Goods receipts: the list, a receipt and its reversal, the receipt and the return against a purchase order (batch 118, lane receipts; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with GR.

// GoodsReceiptsPath is the goods receipts' list.
const GoodsReceiptsPath = purchasingPath + "/receipts"

// NewGoodsReceiptPath is the form that posts a receipt against an order,
// ReturnGoodsReceiptPath the one that returns goods received on it; each
// takes the order in GoodsReceiptOrder.
const (
	NewGoodsReceiptPath    = GoodsReceiptsPath + "/new"
	ReturnGoodsReceiptPath = GoodsReceiptsPath + "/return"
	GoodsReceiptOrder      = "order"
)

// GoodsReceiptPath is a goods receipt's page.
func GoodsReceiptPath(id string) string { return GoodsReceiptsPath + "/" + id }

// NewGoodsReceiptFor is the receipt's form for an order, ReturnGoodsReceiptFor
// the return's: an order's page links to both.
func NewGoodsReceiptFor(order string) string {
	return NewGoodsReceiptPath + "?" + url.Values{GoodsReceiptOrder: {order}}.Encode()
}

// ReturnGoodsReceiptFor is the return's form for an order.
func ReturnGoodsReceiptFor(order string) string {
	return ReturnGoodsReceiptPath + "?" + url.Values{GoodsReceiptOrder: {order}}.Encode()
}

// GoodsReceiptReverse is the segment of a movement's reversal after its
// id in the route's pattern.
const GoodsReceiptReverse = "reverse"

// The fields of the receipt's and the return's forms. An item's fields
// are named by the order item's number after the prefix (GRField), so an
// item left out of the form shifts no other item's values.
const (
	FieldGRReason    = "reason"
	FieldGRQuantity  = "quantity_"
	FieldGRStockType = "stock_type_"
	FieldGRBatch     = "batch_"
	FieldGRMade      = "batch_made_"
	FieldGRExpires   = "batch_expires_"
	FieldGRSerials   = "serials_"
)

// GRField is an item's field in the forms: the prefix and the order
// item's number.
func GRField(prefix string, item int32) string {
	return prefix + strconv.FormatInt(int64(item), 10)
}

// GoodsReceiptsFor is the goods receipts' list with the query.
func GoodsReceiptsFor(q url.Values) string { return listPath(GoodsReceiptsPath, q) }

// GRQuantity is a quantity as the API gives it: a decimal string and its
// unit. The workspace neither parses nor adds quantities.
type GRQuantity struct{ Value, Unit string }

// GRRow is a goods movement in the list.
type GRRow struct {
	Path      string
	Number    string
	Movement  Label
	Reversal  bool
	Posting   time.Time
	Company   string
	Reference string
	Items     int
}

// GRFilters are the list's filters as the address names them (the API's
// own), and what is wrong with a date. Order is a purchase order's id,
// kept by the form and shown as a chip.
type GRFilters struct {
	Company, Order, Number, From, To string
	FromError, ToError               i18n.Key
}

// GRList is the goods receipts' list (listGoodsReceipts): the companies
// to filter by, a page of movements, the next page's path, the list
// without the order's filter, and the API's refusal.
type GRList struct {
	Companies []Option
	Filters   GRFilters
	Rows      []GRRow
	More      string
	AllOrders string
	Refusal   *Refusal
	Invalid   bool
}

// GRItem is an item of a movement: the order item it moved (its order's
// page, "" for a person who may not read orders, and the order's number
// when it could be read), the quantity as the API gives it (negative on
// a reversal and a return), and a stock item's batch, serial numbers and
// stock type.
type GRItem struct {
	No          int32
	Order       string
	OrderNumber string
	OrderItem   int32
	Quantity    GRQuantity
	Batch       string
	Serials     []string
	StockType   *Label
}

// GRReverseForm reverses the movement: its ETag as If-Match, the form's
// own idempotency key, and the reversal's posting date as typed with
// what is wrong with it.
type GRReverseForm struct {
	Action, CSRF, ETag, Key, Date string
	DateError                     i18n.Key
}

// GRPage is one goods movement (getGoodsReceipt): its facts, the links
// to its order (when all its items are one order's), the journal entry
// it posted and the movement it reverses, its material document's
// number, its items, the reversal's form (nil when not offered), what
// was just done and the API's refusal.
type GRPage struct {
	Number           string
	Movement         Label
	Reversal         bool
	Company          string
	DocDate, Posting time.Time
	Reference        string
	Reason           string
	By               Name
	At               time.Time
	Order            string
	Entry            string
	ReversalOf       string
	ReversalOfNumber string // the number of the movement it reverses, "" where it could not be read
	MaterialDocument string
	Items            []GRItem
	Reverse          *GRReverseForm
	Done             i18n.Key
	Refusal          *Refusal
}

// GRFormItem is an order item in the receipt's or the return's form:
// what the order says of it (ordered, received and still open, as the
// API computed them; nil when it gives none), whether it is a stock item
// (it names a storage location) and so may take a batch, serial numbers
// and a stock type, and what the person typed with what is wrong with
// it.
type GRFormItem struct {
	No                            int32
	Description                   string
	Unit                          string
	Ordered                       GRQuantity
	Received, Open                *GRQuantity
	Completed                     bool
	Stock                         bool
	Location                      string
	Quantity                      string
	StockType                     string
	Batch, Made, Expires, Serials string
	QuantityError                 i18n.Key
	MadeError, ExpiresError       i18n.Key
}

// GRForm is the form that posts a goods receipt against a purchase order
// (postGoodsReceipt), or with Return a return to its supplier (movement
// 122, with its reason): the order's number, page and supplier, its
// items, the document's dates and reference as typed, the form's
// idempotency key, what is wrong with what was sent, and the API's
// refusal. Barred: the person may not post goods movements, and gets no
// form. NoOrder: the address names no order.
type GRForm struct {
	Return                      bool
	Barred                      bool
	NoOrder                     bool
	OrderID                     string
	OrderNumber                 string
	Order                       string
	Supplier                    string
	CSRF, Key                   string
	DocDate, Posting, Reference string
	Reason                      string
	DocDateError, PostingError  i18n.Key
	ReferenceError, ReasonError i18n.Key
	ItemsError                  i18n.Key
	Items                       []GRFormItem
	Refusal                     *Refusal
}
