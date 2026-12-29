package ui

import (
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ReturnsPage is a returns order's page: what the API says of it, the
// pages it leads to (each "" where the person may not open it), its
// receipts, the person's actions on it, and what was just done or
// refused.
type ReturnsPage struct {
	ID, Number, Company, Customer, BillingDoc, Order string
	Date                                             time.Time
	Reason                                           Label
	ReasonText                                       string
	Status                                           Label
	Items                                            []ReturnsItem
	Receipts                                         []ReturnsReceiptRow
	ReceiptsRefusal                                  *Refusal
	Links                                            ReturnsLinks
	Confirm                                          *ReturnsAction
	Receive                                          *ReturnsReceiveForm
	Reverse                                          []ReturnsAction
	Done                                             i18n.Key
	Refusal                                          *Refusal
}

// ReturnsLinks are the pages a returns order leads to: its billing
// document, its sales order, its customer, the credit memo requests of
// it, a new one for what it received, and its audit trail.
type ReturnsLinks struct {
	BillingDoc, Order, Customer, Credits, NewCredit, Audit string
}

// ReturnsItem is an item of a returns order, its quantities in its unit
// as the API counts them.
type ReturnsItem struct {
	No, BillingItem, OrderItem          int32
	Key, Description, Unit              string
	Billed, Returned, Received, Pending string
}

// ReturnsReceiptRow is one item of a receipt: the receipt's number and
// date, the item and its quantity, what it took back from the cost of
// goods sold and the delivery whose goods issue's cost it went back at
// (V433), its material document, and its reversal, if any.
type ReturnsReceiptRow struct {
	Receipt                int32
	Date                   time.Time
	Item                   int32
	Key, Description       string
	Quantity, Unit         string
	Cost                   *Money
	Delivery               int32
	Document, DocumentPath string
	Reversed               *time.Time
	Reversal, ReversalPath string
}

// ReturnsAction is one action's form on a returns order: where it posts,
// the CSRF token, the order's ETag as If-Match and the form's own
// idempotency key; Receipt names the receipt a reversal reverses.
type ReturnsAction struct {
	Action, CSRF, ETag, Key string
	Receipt                 int32
}

// ReturnsReceiveForm is the form that confirms what came back: its date,
// a line for each item still expected, and what is wrong with them.
type ReturnsReceiveForm struct {
	Action, CSRF, Key string
	Date              string
	DateError         i18n.Key
	LinesError        i18n.Key
	Lines             []ReturnsReceiveLine
	Locations         []Option
	WithoutLocations  bool
	Batches           Lookup      // the batch numbers' pick list, searched (ADR-0087)
	Serials           SerialPicks // the serial numbers' of the order's company
}

// ReturnsReceiveLine is an item still expected: what was typed of it, the
// serial numbers it names, a field a number, the deliveries of its order
// item it may name, and what is wrong with it.
type ReturnsReceiveLine struct {
	No                              int32
	Description, Unit, Open         string
	Quantity, Location, Batch, Sent string
	Serials                         []Picked
	Deliveries                      []Option
	Error                           i18n.Key
}

// ReturnsOrder is a returns order on the document template (ADR-0085).
func ReturnsOrder(s Shell, rp ReturnsPage) templ.Component {
	return Screen(s, returnsDocument(rp))
}

// returnsDocument fills the document: its decisions first, where it
// stands, the receipt's form, its receipts, its links and its items.
func returnsDocument(rp ReturnsPage) ds.DocumentPage {
	reason := ds.Group(ds.Tag{Label: labelMsg(rp.Reason), Tone: ds.Neutral})
	if rp.ReasonText != "" {
		reason = ds.Group(reason, ds.Value(" "), ds.Data(rp.ReasonText))
	}
	facts := []ds.Fact{
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(rp.Customer)},
		{Label: ds.M(i18n.ReturnsBillingDoc), Value: codeLink(rp.BillingDoc, rp.Links.BillingDoc)},
		{Label: ds.M(i18n.BillingOrder), Value: codeLink(rp.Order, rp.Links.Order)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(rp.Company)},
		{Label: ds.M(i18n.ReturnsDate), Value: ds.Date(rp.Date)},
		{Label: ds.M(i18n.ReturnsReason), Value: reason},
	}
	p := ds.DocumentPage{
		Header: ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ReturnsNav), Href: ReturnsPath}, {Label: ds.Raw(rp.Number)}},
			Title: ds.M(i18n.ReturnsDocTitle), Code: rp.Number, Status: returnsStatus(rp.Status), Facts: ds.Facts{Items: facts}},
		Notice: doneOrRefused("returns-done", rp.Done, rp.Refusal),
		Body:   ds.Group(returnsCards(rp)...),
		Lines:  &ds.LineItems{Table: returnsItemsTable(rp.Items)},
	}
	if rp.Links.Audit != "" {
		p.Header.Actions = ds.Button{Label: ds.M(i18n.AuditLink), Href: rp.Links.Audit, Icon: "history"}
	}
	return p
}

// returnsCards are the order's decisions, the receipt's form, its
// receipts and its links.
func returnsCards(rp ReturnsPage) []templ.Component {
	d := ds.Decisions{Label: ds.M(i18n.BillingActionsTitle)}
	if rp.Confirm != nil {
		a := rp.Confirm
		d.Forms = append(d.Forms, ds.ActionForm{ID: "returns-confirm", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Help: ds.M(i18n.ReturnsConfirmHint), Submit: ds.Button{Label: ds.M(i18n.ReturnsConfirmButton), Kind: ds.Primary,
				Attrs: templ.Attributes{"id": "returns-confirm-button"}}})
	}
	for _, a := range rp.Reverse {
		id := "returns-reverse-" + strconv.Itoa(int(a.Receipt))
		d.Forms = append(d.Forms, ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key),
			Title: ds.M(i18n.ReturnsReverseTitle, a.Receipt), Help: ds.M(i18n.ReturnsReverseHint),
			Submit: ds.Button{Label: ds.M(i18n.ReturnsReverseButton, a.Receipt), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": id + "-button"}}})
	}
	cards := []templ.Component{d}
	if rp.Receive != nil {
		cards = append(cards, ds.Card{Title: ds.M(i18n.ReturnsReceiveTitle), Body: returnsReceiveForm(*rp.Receive)})
	}
	cards = append(cards, ds.Card{Title: ds.M(i18n.ReturnsReceiptsTitle), Body: returnsReceipts(rp)})
	l := rp.Links
	return append(cards, journalLinks(journalLink{l.BillingDoc, i18n.ReturnsLinkBilling}, journalLink{l.Order, i18n.BillingOrderLink},
		journalLink{l.Customer, i18n.BillingCustomerLink}, journalLink{l.Credits, i18n.ReturnsLinkMemoRequests},
		journalLink{l.NewCredit, i18n.ReturnsLinkNewCredit})...)
}

// returnsItemsTable are the order's items with what is billed, returned,
// received and still expected of each, in its unit.
func returnsItemsTable(items []ReturnsItem) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.ReturnsBillingItem, i18n.LineDescription, i18n.ReturnsBilled, i18n.ReturnsReturned,
			i18n.ReturnsReceived, i18n.ReturnsOpen}, i18n.ReturnsBilled, i18n.ReturnsReturned, i18n.ReturnsReceived, i18n.ReturnsOpen),
	}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), number(it.BillingItem), billingItemText(it.Key, it.Description),
			ds.Money(it.Billed, it.Unit), ds.Money(it.Returned, it.Unit), ds.Money(it.Received, it.Unit), ds.Money(it.Pending, it.Unit)}})
	}
	return t
}

// returnsReceipts are the order's receipts, an item a row: what came back
// when, at what cost and from which delivery, and its reversal; or why
// they cannot be shown.
func returnsReceipts(rp ReturnsPage) templ.Component {
	if rp.ReceiptsRefusal != nil {
		return RefusalMessage(*rp.ReceiptsRefusal)
	}
	t := ds.Table{
		Caption: ds.M(i18n.ReturnsReceiptsTitle),
		Columns: columns([]i18n.Key{i18n.ReturnsReceipt, i18n.ReturnsReceiptDate, i18n.LineDescription, i18n.LineQuantity, i18n.ReturnsCost,
			i18n.ReturnsDelivery, i18n.ReturnsDocument, i18n.ReturnsReversal}, i18n.LineQuantity, i18n.ReturnsCost),
		Empty: ds.Note{Body: ds.M(i18n.ReturnsReceiptsNone), Muted: true},
	}
	for _, r := range rp.Receipts {
		delivery := templ.Component(none)
		if r.Delivery > 0 {
			delivery = number(r.Delivery)
		}
		reversal := templ.Component(none)
		if r.Reversed != nil {
			reversal = ds.Group(ds.Tag{Label: ds.M(i18n.ReturnsReversedTag), Tone: ds.Warning, Small: true}, ds.Value(" "), ds.Date(*r.Reversed),
				ds.Value(" "), codeLink(r.Reversal, r.ReversalPath))
		}
		doc := templ.Component(none)
		if r.Document != "" {
			doc = codeLink(r.Document, r.DocumentPath)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(r.Receipt), ds.Date(r.Date), returnsItemText(r.Item, r.Key, r.Description),
			ds.Money(r.Quantity, r.Unit), optionalMoney(r.Cost), delivery, doc, reversal}})
	}
	return t
}

// returnsReceiveForm confirms what came back on a date: a line for each
// item still expected, with the storage location an item of a stocked
// material goes into, its batch, and, optionally, the delivery it
// returns, whose goods issue's cost it goes back at; then the serial
// numbers of the units that came back, a line a number under its item
// (serialLines). The batch is searched in the batch numbers in use; a
// serial number's field suggests those of the order's company and takes
// one the list does not hold, a unit the company never recorded
// (SerialPicks.Open; ADR-0087 As built, batch 155).
func returnsReceiveForm(f ReturnsReceiveForm) ds.ActionForm {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	named := make([]SerialItem, 0, len(f.Lines))
	cols := []i18n.Key{i18n.SalesOrderItem, i18n.LineQuantity, i18n.ReturnsLocation, i18n.ReturnsBatch, i18n.ReturnsDelivery}
	lines := ds.EditLines{ID: "returns-receive-lines", Title: ds.M(i18n.ReturnsReceiveLines), Help: ds.M(i18n.ReturnsReceiveLinesHint),
		Error: keyMsg(f.LinesError), Columns: columns(cols, i18n.LineQuantity)}
	for i, l := range f.Lines {
		n := strconv.Itoa(i)
		hidden = append(hidden, ds.Hidden{Name: FieldRetItem, Value: itemNo(l.No)}, ds.Hidden{Name: FieldRetUnit, Value: l.Unit})
		named = append(named, SerialItem{No: l.No, Name: l.Description, Serials: l.Serials})
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.ReturnsReceiveLine, l.No, l.Description, l.Open, l.Unit), Cells: []ds.EditCell{
			{ID: "returns-receive-quantity-" + n, Name: FieldRetQuantity, Value: l.Quantity, Error: keyMsg(l.Error), Numeric: true,
				Attrs: templ.Attributes{"inputmode": "decimal"}},
			{ID: "returns-receive-location-" + n, Name: FieldRetLocation, Options: lineOptions(f.Locations, l.Location, i18n.ReturnsLocationNone)},
			{ID: "returns-receive-batch-" + n, Name: FieldRetBatch, Value: l.Batch, Code: true, Pick: f.Batches.Search("")},
			{ID: "returns-receive-delivery-" + n, Name: FieldRetDelivery, Options: lineOptions(l.Deliveries, l.Sent, i18n.ReturnsDeliveryNone)},
		}})
	}
	below := templ.Component(none)
	if f.WithoutLocations {
		below = ds.Note{Body: ds.M(i18n.ReturnsLocationsUnread), Muted: true}
	}
	serials, more := serialLines("returns-receive-serials", named, f.Serials)
	return ds.ActionForm{ID: "returns-receive", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Help: ds.M(i18n.ReturnsReceiveHint),
		Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "returns-receive-date", Name: FieldDate, Label: ds.M(i18n.ReturnsReceiptDate),
			Help: ds.M(i18n.ReturnsReceiptDateHint), Value: f.Date, Required: true}, f.DateError)},
		Body:   ds.Group(lines, below, serials),
		Also:   more,
		Submit: ds.Button{Label: ds.M(i18n.ReturnsReceiveButton), Attrs: templ.Attributes{"id": "returns-receive-button"}}}
}

// lineOptions are a line's options with the word for none first, the one
// sent marked.
func lineOptions(options []Option, sent string, noneKey i18n.Key) []ds.Option {
	out := []ds.Option{{Value: "", Label: ds.M(noneKey), Selected: sent == ""}}
	for _, o := range options {
		out = append(out, ds.Option{Value: o.Value, Label: ds.Raw(o.Text), Selected: o.Value == sent})
	}
	return out
}
