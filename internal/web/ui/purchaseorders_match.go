package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// POMatchItem is one item of an order in its match, each figure as the
// API answers it and none computed here: what is ordered, received and
// still open (the order's own read), and what is invoiced with the
// balance still on the GR/IR account (the item's GR/IR position; "" and
// nil for an item without one, or when the positions were not read).
type POMatchItem struct {
	No                                         int32
	Description, Unit, Ordered, Received, Open string
	Invoiced, InvoicedUnit                     string
	Balance                                    *Money
	Completed                                  bool
}

// POInvoiceLine is one line of a supplier invoice that names an item of
// the order, or an invoice of the order without such a line (Item 0):
// the invoice's number, page, reference, date and status, and the line's
// order item, quantity and amount.
type POInvoiceLine struct {
	Path, Number, Reference, Quantity, Unit string
	Date                                    time.Time
	Status                                  Label
	Item                                    int32
	Amount                                  *Money
}

// POMatchPage is an order's match: each item's ordered, received and
// invoiced, the goods movements and the supplier invoices behind them,
// and the API's refusal to give the GR/IR positions (nil when they were
// read, or not asked for a person who may not read ledger entries).
type POMatchPage struct {
	Order, Number string // the order's page and number
	Status        Label
	Items         []POMatchItem
	Positions     *Refusal
	Receipts      []POReceipt
	ReceiptsList  POSection
	Invoices      []POInvoiceLine
	InvoicesList  POSection
}

// POMatch is an order's match on the document template
// (ADR-0085): a row per item with what is ordered, received, open and
// invoiced, then the goods movements and the supplier invoices.
func POMatch(s Shell, mp POMatchPage) templ.Component {
	return Screen(s, purchaseOrderMatch(mp))
}

// purchaseOrderMatch fills the match.
func purchaseOrderMatch(mp POMatchPage) ds.DocumentPage {
	title := ds.M(i18n.POMatchTitle)
	items := []templ.Component{poMatchItems(mp.Items), ds.Note{Body: ds.M(i18n.POMatchNote), Muted: true}}
	if mp.Positions != nil {
		items = append(items, RefusalMessage(*mp.Positions))
	}
	body := []templ.Component{ds.Card{Title: ds.M(i18n.POItemsTitle), Body: ds.Group(items...)}}
	if mp.ReceiptsList.Shown {
		body = append(body, ds.Card{Title: ds.M(i18n.POReceiptsTitle), Body: poReceipts(mp.Receipts, mp.ReceiptsList)})
	}
	if mp.InvoicesList.Shown {
		body = append(body, ds.Region{ID: POInvoicesAnchor, Body: ds.Card{Title: ds.M(i18n.POInvoicesTitle), Body: poInvoices(mp.Invoices, mp.InvoicesList)}})
	}
	return ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: poCrumbs(mp.Order, title), Title: title, Code: mp.Number, Status: labelTag(mp.Status, poTone(mp.Status))},
		Body:   ds.Group(body...),
	}
}

// poMatchItems is the match itself: a row per item, every figure the
// API's own.
func poMatchItems(items []POMatchItem) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.POMatchTitle),
		Columns: columns([]i18n.Key{i18n.POItem, i18n.PODescription, i18n.POOrdered, i18n.POReceived, i18n.POOpen, i18n.POInvoiced, i18n.POBalance,
			i18n.PODelivery}, i18n.POOrdered, i18n.POReceived, i18n.POOpen, i18n.POInvoiced, i18n.POBalance),
		Density: "compact",
	}
	for _, it := range items {
		delivery := none
		if it.Completed {
			delivery = ds.Tag{Label: ds.M(i18n.PODelivered), Tone: ds.Success, Small: true}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Data(it.Description), ds.Money(it.Ordered, it.Unit),
			quantity(it.Received, it.Unit), quantity(it.Open, it.Unit), quantity(it.Invoiced, it.InvoicedUnit), optionalMoney(it.Balance), delivery}})
	}
	return t
}

// quantity is a quantity with its unit, or the dash where the API gives
// none.
func quantity(value, unit string) templ.Component {
	if value == "" {
		return none
	}
	return ds.Money(value, unit)
}

// poInvoices are the supplier invoices of the order, a row per line that
// names one of its items, each linked to its invoice. A reference is the
// supplier's own text, shown as data.
func poInvoices(lines []POInvoiceLine, s POSection) templ.Component {
	t := ds.Table{
		Caption: ds.M(i18n.POInvoicesTitle),
		Columns: columns([]i18n.Key{i18n.POInvoiceNumber, i18n.POInvoiceReference, i18n.POInvoiceDate, i18n.POStatus, i18n.POItem, i18n.POQuantity,
			i18n.POInvoiceAmount}, i18n.POQuantity, i18n.POInvoiceAmount),
		Empty: ds.Empty{Icon: "receipt", Title: ds.M(i18n.POInvoicesNone)},
	}
	for _, l := range lines {
		item := none
		if l.Item != 0 {
			item = number(l.Item)
		}
		t.Rows = append(t.Rows, ds.Row{Href: l.Path, Cells: []templ.Component{ds.Code(l.Number), ds.Data(l.Reference), ds.Date(l.Date),
			labelMsg(l.Status), item, quantity(l.Quantity, l.Unit), optionalMoney(l.Amount)}})
	}
	return poSectionBody(s, t)
}
