package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Returns orders (ADR-0067, As built T85a, T85b; V432, V433; lane
// scrsales): the list, the form that returns a posted billing document's
// items, and a returns order's page with its confirmation, the receipt of
// what came back (each item at the cost of the delivery it returns, where
// one is named) and the reversal of a wrong receipt. The texts are the
// i18n keys that begin with Returns.

// ReturnsPath is the returns orders' list, NewReturnsPath the form that
// returns a billing document's items, which it takes in ReturnsBilling.
const (
	ReturnsPath    = "/returns-orders"
	NewReturnsPath = ReturnsPath + "/new"
	ReturnsBilling = "billing"
)

// The verbs of a returns order's actions, each the last segment of the
// path its form posts to; a receipt's reversal posts to its own path
// under ReturnsReceipts.
const (
	ReturnsConfirm  = "confirm"
	ReturnsReceipts = "receipts"
	ReturnsReverse  = "reverse"
)

// The fields of the returns forms: an item's number, unit and quantity on
// each line, the reason and its words, and a receipt line's storage
// location, batch, serial numbers and the delivery it returns.
const (
	FieldRetItem     = "item_no"
	FieldRetUnit     = "unit"
	FieldRetQuantity = "quantity"
	FieldRetReason   = "reason"
	FieldRetText     = "reason_text"
	FieldRetLocation = "storage_location_id"
	FieldRetBatch    = "batch_number"
	FieldRetSerials  = "serial_numbers"
	FieldRetDelivery = "delivery_id"
)

// ReturnsOrderPath is a returns order's page.
func ReturnsOrderPath(id string) string { return ReturnsPath + "/" + id }

// ReturnsReceiptPath is where a receipt of the returns order is reversed.
func ReturnsReceiptPath(order, receipt string) string {
	return ReturnsOrderPath(order) + "/" + ReturnsReceipts + "/" + receipt + "/" + ReturnsReverse
}

// NewReturnsFor is the form that returns the billing document's items:
// the document's page links to it.
func NewReturnsFor(billing string) string {
	return NewReturnsPath + "?" + url.Values{ReturnsBilling: {billing}}.Encode()
}

// ReturnsFor is the returns orders' list with the query, "" values left
// out.
func ReturnsFor(q url.Values) string { return listPath(ReturnsPath, q) }

// ReturnsList is a page of returns orders: the statuses as tabs, the
// company filter, the rows and the next page, the way to the billing
// documents a return starts from, and a filter that is not valid or the
// API's refusal in the rows' place.
type ReturnsList struct {
	Status    string
	Tabs      []StatusTab
	Companies []Option
	Rows      []ReturnsRow
	More      string
	Billing   string
	New       string // the new form, for a person who may create one
	Invalid   bool
	Refusal   *Refusal
}

// ReturnsRow is a returns order in the list.
type ReturnsRow struct {
	Path, Number, Company, BillingDoc, Order string
	Customer                                 PartyName
	Date                                     time.Time
	Reason, Status                           Label
}

// Returns is the returns orders' list (ADR-0085), the latest first.
func Returns(s Shell, l ReturnsList) templ.Component {
	return Screen(s, returnsListPage(l))
}

// returnsListPage fills the list; a return starts from a posted billing
// document, which the header leads to.
func returnsListPage(l ReturnsList) ds.ListPage {
	p := statusList{Title: i18n.ReturnsTitle, Lead: i18n.ReturnsLead, TabsLabel: i18n.ReturnsStatusNav, RefusedTitle: i18n.ReturnsRefused,
		Path: ReturnsPath, FilterID: "returns-company", Status: l.Status, Tabs: l.Tabs, Companies: l.Companies, Invalid: l.Invalid,
		Refusal: l.Refusal}.page(func() ds.Table { return returnsTable(l) })
	p.Header.Actions = listActions(l.Billing, l.New, i18n.ReturnsNewTitle)
	return p
}

// returnsTable is a page of returns orders.
func returnsTable(l ReturnsList) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.ReturnsTitle),
		Columns: columns([]i18n.Key{i18n.ReturnsNumber, i18n.ReturnsDate, i18n.BillingCustomer, i18n.ReturnsBillingDoc, i18n.BillingOrder,
			i18n.InvoiceCompany, i18n.ReturnsReason, i18n.PeriodStatus}),
		Empty:      ds.Empty{Icon: "arrow-undo", Title: ds.M(i18n.ReturnsEmpty), Body: ds.M(i18n.ReturnsEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), partyCell(r.Customer),
			code(r.BillingDoc), code(r.Order), ds.Data(r.Company), ds.Tag{Label: labelMsg(r.Reason), Tone: ds.Neutral}, returnsStatus(r.Status)}})
	}
	return t
}

// returnsStatus is a returns order's status in words.
func returnsStatus(l Label) ds.Tag {
	switch l.Key {
	case i18n.ReturnsStatusDraft:
		return labelTag(l, ds.Info)
	case i18n.ReturnsStatusConfirmed:
		return labelTag(l, ds.Success)
	default:
		return labelTag(l, ds.Neutral)
	}
}

// returnsItemText is what an item returns: its key and description.
func returnsItemText(no int32, key, description string) templ.Component {
	return ds.Group(number(no), ds.Value(" "), billingItemText(key, description))
}

// itemNo is an item's number as a form sends it.
func itemNo(no int32) string { return strconv.FormatInt(int64(no), 10) }

// listActions are a returns or credit list's header actions: the posted
// billing documents a document starts from, and the new form.
func listActions(billing, newPath string, newKey i18n.Key) templ.Component {
	var actions []templ.Component
	if billing != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ReturnsBillingLink), Href: billing})
	}
	if newPath != "" {
		actions = append(actions, ds.Button{Label: ds.M(newKey), Kind: ds.Primary, Href: newPath, Icon: "add"})
	}
	return ds.Group(actions...)
}
