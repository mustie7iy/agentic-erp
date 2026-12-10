package ui

import (
	"net/url"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Purchase orders: the list, an order with its receipts, down payment requests and changes, its release, closing and cancellation, its match of ordered, received and invoiced, and its document's download (batch 118, lane orders; ADR-0085): the lane's views, each a
// Go function that fills a ds page template inside Screen (README.md).
// The texts are the i18n keys that begin with PO.

// purchasingPath is the address every screen of Purchasing begins with;
// no page is served at it.
const purchasingPath = "/purchasing"

// PurchaseOrdersPath is the purchase orders' list, NewPurchaseOrderPath
// the form of a new one (the lane orderform's, orderform.go).
const (
	PurchaseOrdersPath   = purchasingPath + "/orders"
	NewPurchaseOrderPath = PurchaseOrdersPath + "/new"
)

// The pages under a purchase order, the segment after its id in their
// routes' patterns: the draft's form (orderform.go), the match of
// ordered, received and invoiced, the document's download, and its
// changes (orderchanges.go) with the form of a new one.
const (
	PurchaseOrderEdit      = "edit"
	PurchaseOrderMatch     = "match"
	PurchaseOrderDocument  = "document"
	PurchaseOrderChanges   = "changes"
	PurchaseOrderNewChange = PurchaseOrderChanges + "/new"
)

// PurchaseOrderPath is a purchase order's page.
func PurchaseOrderPath(id string) string { return PurchaseOrdersPath + "/" + id }

// PurchaseOrderEditPath is the form that changes a draft order.
func PurchaseOrderEditPath(id string) string { return PurchaseOrderPath(id) + "/" + PurchaseOrderEdit }

// PurchaseOrderMatchPath is an order's match: each item's ordered,
// received and invoiced.
func PurchaseOrderMatchPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderMatch
}

// PurchaseOrderDocumentPath is the download of an order's document.
func PurchaseOrderDocumentPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderDocument
}

// PurchaseOrderChangesPath is the list of an order's changes.
func PurchaseOrderChangesPath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderChanges
}

// NewPurchaseOrderChangePath is the form of a new change to an order.
func NewPurchaseOrderChangePath(id string) string {
	return PurchaseOrderPath(id) + "/" + PurchaseOrderNewChange
}

// PurchaseOrderChangePath is the page of one change to an order.
func PurchaseOrderChangePath(id, change string) string {
	return PurchaseOrderChangesPath(id) + "/" + change
}

// The decisions on a purchase order, the last segment of their forms'
// paths.
const (
	PORelease = "release"
	POClose   = "close"
	POCancel  = "cancel"
)

// The orders' list's filters besides FieldCompany and FieldStatus, named
// as the API's parameters are; FieldPOConfirm is the box that confirms a
// decision that cannot be undone; FieldPOReceipts and FieldPOInvoices are
// the pages of an order's receipts and invoices.
const (
	FieldPONumber   = "document_number"
	FieldPOFrom     = "order_date_from"
	FieldPOTo       = "order_date_to"
	FieldPOConfirm  = "confirm"
	FieldPOReceipts = "receipts_page"
	FieldPOInvoices = "invoices_page"
)

// POInvoicesAnchor is the part of an order's match that lists its
// supplier invoices: the order's page links to it.
const POInvoicesAnchor = "po-invoices"

// PurchaseOrdersFor is the orders' list with the query, "" values left
// out.
func PurchaseOrdersFor(q url.Values) string { return listPath(PurchaseOrdersPath, q) }

// POFilters are the list's filters as the person chose them (the API's
// own), the companies to choose from (nil when they could not be
// listed), and what is wrong with a date.
type POFilters struct {
	Status, Number, From, To string
	Companies                []Option
	FromError, ToError       i18n.Key
}

// PORow is one purchase order of the list, as the API answers it: its
// supplier by name when the API's expansion gives it, its company by
// name when the person may read companies.
type PORow struct {
	Path, Number, Company string
	Supplier              Supplier
	Date                  time.Time
	Status                Label
	Total                 Money
}

// POList is the orders' list: the status tabs, the filters, a page of
// orders with the next page's path ("" on the last), the way to a new
// order for a person who may create one ("" otherwise), a filter in the
// address that is not valid, and the API's refusal to list them.
type POList struct {
	Tabs    []StatusTab
	Filters POFilters
	New     string
	Rows    []PORow
	More    string
	Invalid bool
	Refusal *Refusal
}

// PurchaseOrders is the orders' list on the list template: the purchase
// orders by status as tabs, filtered by company, number and order date
// in a plain GET form, each linked to its page.
func PurchaseOrders(s Shell, l POList) templ.Component {
	return Screen(s, purchaseOrdersPage(l))
}

// purchaseOrdersPage fills the list; a filter that is not valid is said
// in the list's place.
func purchaseOrdersPage(l POList) ds.ListPage {
	p := ds.ListPage{
		Header:  ds.PageHeader{Title: ds.M(i18n.PONav), Sub: ds.M(i18n.POLead), Tabs: statusTabs(i18n.POStatusNav, l.Tabs)},
		Filters: poFilters(l.Filters),
	}
	if l.New != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.POFormNew), Kind: ds.Primary, Icon: "add", Href: l.New}
	}
	switch {
	case l.Invalid:
		p.Notice = ds.Message{Tone: ds.Danger, Title: ds.M(i18n.PORefusedTitle), Body: ds.M(i18n.FilterInvalid)}
	case l.Filters.FromError != "" || l.Filters.ToError != "":
	case l.Refusal != nil:
		p.Notice = RefusalMessage(*l.Refusal)
	default:
		p.Table = purchaseOrdersTable(l)
	}
	return p
}

// poFilters are the list's filters, a plain GET form keeping the status,
// so a filtered list is an address to keep or share. The companies are
// not offered when they could not be listed.
func poFilters(f POFilters) ds.FilterBar {
	bar := ds.FilterBar{Action: PurchaseOrdersPath, Hidden: []ds.Hidden{{Name: FieldStatus, Value: f.Status}},
		Clear: PurchaseOrdersFor(statusOnly(f.Status))}
	if f.Companies != nil {
		bar.Fields = append(bar.Fields, companyChoice("po-company", f.Companies))
	}
	bar.Fields = append(bar.Fields,
		ds.Field{ID: "po-number", Name: FieldPONumber, Label: ds.M(i18n.PONumber), Value: f.Number, Code: true},
		msgError(ds.Field{Kind: ds.DateField, ID: "po-from", Name: FieldPOFrom, Label: ds.M(i18n.POFilterFrom), Value: f.From}, f.FromError),
		msgError(ds.Field{Kind: ds.DateField, ID: "po-to", Name: FieldPOTo, Label: ds.M(i18n.POFilterTo), Value: f.To}, f.ToError))
	return bar
}

// purchaseOrdersTable is a page of orders, the latest order date first.
func purchaseOrdersTable(l POList) ds.Table {
	t := ds.Table{
		Caption:    ds.M(i18n.PONav),
		Columns:    columns([]i18n.Key{i18n.PONumber, i18n.POSupplier, i18n.InvoiceCompany, i18n.PODate, i18n.POStatus, i18n.POTotal}, i18n.POTotal),
		Empty:      ds.Empty{Icon: "cart", Title: ds.M(i18n.POEmpty), Body: ds.M(i18n.POEmptyBody)},
		Pagination: ds.Pagination{Next: l.More},
	}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{
			ds.Code(r.Number), poSupplier(r.Supplier), party(r.Company), ds.Date(r.Date), labelTag(r.Status, poTone(r.Status)), money(r.Total),
		}})
	}
	return t
}

// poSupplier is an order's supplier by name and number as data, linked
// to the supplier's page when it has a path; the dash when the API's
// expansion did not name it (a person who may not read suppliers).
func poSupplier(s Supplier) templ.Component {
	if s.Name == "" {
		return none
	}
	return supplierValue(s)
}

// poTone is the tone of an order's status; the word says it.
func poTone(l Label) string {
	switch l.Key {
	case i18n.POStatusReleased:
		return ds.Success
	case i18n.POStatusPending:
		return ds.Warning
	case i18n.POStatusDraft:
		return ds.Info
	case i18n.POStatusCancelled:
		return ds.Danger
	default:
		return ds.Neutral
	}
}
