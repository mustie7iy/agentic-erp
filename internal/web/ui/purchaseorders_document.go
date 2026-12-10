package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// POHeader is a purchase order's summary as the API answers it: its
// supplier by name when the API's expansion gives it (linked for a
// person who may read suppliers), who created it, and the pages of what
// it came from, each "" when it has none or the person may not read it:
// its requisition, its contract and the approval request its release
// waits for. Valuation is nil until the order is released.
type POHeader struct {
	Number, Currency, Term          string
	Status                          Label
	Supplier                        Supplier
	Date, Created                   time.Time
	Total                           Money
	Revision                        int32
	Valuation                       *Label
	Delivered                       bool
	CreatedBy                       Name
	Requisition, Contract, Approval string
	Plant, PlantCompany, Issue      string // an intercompany order's supplying plant, its company's code and its goods issue's number
	IssueDate                       *time.Time
}

// POItem is one item of an order as the API answers it: what is ordered
// at which price per how many, and, on the order's read, what of it is
// received and still open ("" when the API gives neither).
type POItem struct {
	No, Per                              int32
	Description, Quantity, Unit, TaxCode string
	Price                                Money
	Delivery                             *time.Time
	Plant, Storage                       string
	Received, Open                       string
	Completed                            bool
}

// POReceipt is one item of a goods movement against the order: the
// receipt's number and page ("" for a person who may not read receipts'
// pages), its movement type, and the order item and quantity it moved.
type POReceipt struct {
	Path, Number, Movement, Quantity, Unit string
	Date                                   time.Time
	Item                                   int32
}

// PODownPayment is one down payment request for the order.
type PODownPayment struct {
	Number, Reference string
	Status            Label
	Amount            Money
	Due               time.Time
}

// POChangeRow is one change to the order: its page (the lane
// orderchanges'), its status, why it was asked, the revision it was
// based on and the one it made (0 until applied), and the order's total
// before and after.
type POChangeRow struct {
	Path, Reason   string
	Status         Label
	Base, Revision int32
	Before, After  Money
	Created        time.Time
}

// POAction is one decision on the order: a real form with the order's
// ETag and its own idempotency key. Close and cancel cannot be undone,
// so each asks for a ticked box, whose absence is ConfirmError.
type POAction struct {
	Verb, Action, CSRF, ETag, Key string
	ConfirmError                  i18n.Key
}

// POLinks are the pages an order's page leads to, each "" when the
// order's status or the person's permissions do not offer it: the
// draft's form, the match, the document's download, the changes and the
// form of a new one, the goods receipt and the return for the order, and
// its supplier invoices.
type POLinks struct {
	Edit, Match, Document, Changes, NewChange, Receive, Return, Invoices string
}

// POSection is a page of one of an order's lists: whether it is shown
// (the person may read it), the next page's path, and the API's refusal
// to list it.
type POSection struct {
	Shown bool
	More  string
	Error *Refusal
}

// POPage is one purchase order: its header and items, the pages it leads
// to, the person's decisions on it, its goods receipts, down payment
// requests and changes, a notice of what was just done and the API's
// refusal of what was asked.
type POPage struct {
	Header       POHeader
	Items        []POItem
	Links        POLinks
	Actions      []POAction
	Receipts     []POReceipt
	ReceiptsList POSection
	DownPayments []PODownPayment
	DownList     POSection
	Changes      []POChangeRow
	ChangesList  POSection
	Done         i18n.Key
	Refusal      *Refusal
}

// PODocument is one purchase order on the document template
// (ADR-0085): its number, status and summary in the header with the
// pages it leads to, then the person's decisions on it, its items, its
// goods receipts, its down payment requests and its changes.
func PODocument(s Shell, pp POPage) templ.Component {
	return Screen(s, purchaseOrderDocument(pp))
}

// purchaseOrderDocument fills the document: a notice of what was just
// done and the API's refusal of what was asked, then the order's
// sections.
func purchaseOrderDocument(pp POPage) ds.DocumentPage {
	var notices, body []templ.Component
	if pp.Done != "" {
		notices = append(notices, ds.Message{Tone: ds.Success, Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(pp.Done)})
	}
	if pp.Refusal != nil {
		notices = append(notices, RefusalMessage(*pp.Refusal))
	}
	if len(pp.Actions) > 0 {
		body = append(body, poActions(pp.Actions))
	}
	body = append(body, ds.Card{Title: ds.M(i18n.POItemsTitle), Body: poItems(pp.Items, pp.Header.Total)})
	if pp.ReceiptsList.Shown {
		body = append(body, ds.Card{Title: ds.M(i18n.POReceiptsTitle), Body: poReceipts(pp.Receipts, pp.ReceiptsList)})
	}
	if pp.DownList.Shown {
		body = append(body, ds.Card{Title: ds.M(i18n.PODownTitle), Body: poDownPayments(pp.DownPayments, pp.DownList)})
	}
	if pp.ChangesList.Shown {
		body = append(body, poChangesCard(pp))
	}
	return ds.DocumentPage{Header: poHeader(pp), Notice: noticeGroup(notices), Body: ds.Group(body...)}
}

// poCrumbs is where a page of an order is: the orders' list, the order's
// page (by path, for the pages under it), and the page itself.
func poCrumbs(order string, page ds.Msg) ds.Breadcrumb {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.PONav), Href: PurchaseOrdersPath}}
	if order != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.M(i18n.POOne), Href: order})
	}
	return append(crumbs, ds.Crumb{Label: page})
}

// poHeader is the order's header: its number and status, its summary as
// the key facts, and the pages it leads to as buttons that wrap.
func poHeader(pp POPage) ds.PageHeader {
	h := pp.Header
	facts := []ds.Fact{{Label: ds.M(i18n.POSupplier), Value: poSupplier(h.Supplier)}, {Label: ds.M(i18n.PODate), Value: ds.Date(h.Date)},
		{Label: ds.M(i18n.POTotal), Value: money(h.Total)}, {Label: ds.M(i18n.POTerm), Value: code(h.Term)},
		{Label: ds.M(i18n.PORevision), Value: number(h.Revision)}}
	if h.Valuation != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POValuation), Value: labelMsg(*h.Valuation)})
	}
	if h.Delivered {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.PODelivery), Value: ds.Tag{Label: ds.M(i18n.PODelivered), Tone: ds.Success, Small: true}})
	}
	for _, l := range []struct {
		label, open i18n.Key
		path        string
	}{{i18n.PORequisition, i18n.POOpenRequisition, h.Requisition}, {i18n.POContract, i18n.POOpenContract, h.Contract},
		{i18n.POApproval, i18n.MatchApprovalOpen, h.Approval}} {
		if l.path != "" {
			facts = append(facts, ds.Fact{Label: ds.M(l.label), Value: ds.Link{Label: ds.M(l.open), Href: l.path}})
		}
	}
	facts = append(facts, poTransport(h)...)
	// The day in UTC, as the other screens show an instant: none states a time's zone yet.
	facts = append(facts, ds.Fact{Label: ds.M(i18n.POCreatedBy), Value: principal(h.CreatedBy)},
		ds.Fact{Label: ds.M(i18n.POCreated), Value: ds.Date(h.Created.UTC())})
	return ds.PageHeader{Breadcrumb: poCrumbs("", ds.Raw(h.Number)), Title: ds.M(i18n.POOne), Code: h.Number,
		Status: labelTag(h.Status, poTone(h.Status)), Facts: ds.Facts{Items: facts}, Actions: poLinks(pp.Links)}
}

// poTransport are the facts of an intercompany stock transport order:
// the plant that supplies it with its company's code, and its goods
// issue once posted; none for any other order.
func poTransport(h POHeader) []ds.Fact {
	if h.Plant == "" {
		return nil
	}
	facts := []ds.Fact{{Label: ds.M(i18n.POPlant), Value: ds.Data(h.Plant)}}
	if h.PlantCompany != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POPlantCompany), Value: ds.Code(h.PlantCompany)})
	}
	if h.Issue != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POIssue), Value: ds.Code(h.Issue)})
	}
	if h.IssueDate != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.POIssueDate), Value: ds.Date(*h.IssueDate)})
	}
	return facts
}

// poLinks are the pages the order leads to, in the order a buyer goes
// through them; nil when there is none.
func poLinks(l POLinks) templ.Component {
	var out []templ.Component
	for _, b := range []struct {
		label i18n.Key
		icon  string
		path  string
	}{{i18n.POFormEdit, "edit", l.Edit}, {i18n.POMatchTitle, "scales", l.Match}, {i18n.POReceive, "box", l.Receive}, {i18n.POReturn, "", l.Return},
		{i18n.POInvoicesTitle, "receipt", l.Invoices}, {i18n.POChangeNav, "history", l.Changes}, {i18n.POEditNew, "", l.NewChange},
		{i18n.PODocument, "arrow-download", l.Document}} {
		if b.path != "" {
			out = append(out, ds.Button{Label: ds.M(b.label), Icon: b.icon, Href: b.path})
		}
	}
	return noticeGroup(out)
}

// poSpec is what a decision on an order asks: its button and hint, the
// box that confirms one that cannot be undone ("" for none), and whether
// it is the page's primary action or a dangerous one.
type poSpec struct {
	Button, Hint, Confirm i18n.Key
	Primary, Danger       bool
}

var poSpecs = map[string]poSpec{
	PORelease: {Button: i18n.POReleaseButton, Hint: i18n.POReleaseHint, Primary: true},
	POClose:   {Button: i18n.POCloseButton, Hint: i18n.POCloseHint, Confirm: i18n.POCloseConfirm},
	POCancel:  {Button: i18n.POCancelButton, Hint: i18n.POCancelHint, Confirm: i18n.POCancelConfirm, Danger: true},
}

// POConfirms reports whether a decision on an order asks for its box to
// be ticked: the close and the cancellation, which cannot be undone.
func POConfirms(verb string) bool { return poSpecs[verb].Confirm != "" }

// poActions are the person's decisions on the order in its status.
func poActions(actions []POAction) ds.Card {
	body := make([]templ.Component, 0, len(actions))
	for _, a := range actions {
		body = append(body, poActionForm(a))
	}
	return ds.Card{Title: ds.M(i18n.POActionsTitle), Body: ds.Group(body...)}
}

// poActionForm is one decision on the order: a real form posting the
// CSRF token, the order's ETag as If-Match and the form's own
// idempotency key. A decision that cannot be undone is confirmed by a
// box the person ticks, with no script. Its button is named by id.
func poActionForm(a POAction) ds.ActionForm {
	spec := poSpecs[a.Verb]
	button := ds.Button{Label: ds.M(spec.Button), Attrs: templ.Attributes{"id": "po-" + a.Verb + "-button"}}
	switch {
	case spec.Primary:
		button.Kind = ds.Primary
	case spec.Danger:
		button.Kind = ds.DangerKind
	}
	form := ds.ActionForm{ID: "po-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(spec.Hint), Submit: button}
	if spec.Confirm != "" {
		form.Fields = []ds.Field{msgError(ds.Field{Kind: ds.CheckboxField, ID: "po-" + a.Verb + "-confirm", Name: FieldPOConfirm, Label: ds.M(spec.Confirm),
			Required: true}, a.ConfirmError)}
	}
	return form
}

// poItems are the order's items with its total, which the API derives.
// A description is the buyer's own words, shown as data.
func poItems(items []POItem, total Money) ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.POItemsTitle),
		Columns: columns([]i18n.Key{i18n.POItem, i18n.PODescription, i18n.POQuantity, i18n.POPrice, i18n.POPer, i18n.LineTaxCode, i18n.PODeliveryDate,
			i18n.POItemPlant}, i18n.POQuantity, i18n.POPrice, i18n.POPer),
		Density: "compact",
	}
	for _, it := range items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Data(it.Description), ds.Money(it.Quantity, it.Unit),
			money(it.Price), number(it.Per), codeOrNone(it.TaxCode), until(it.Delivery), codeRow(placed(it))}})
	}
	return ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.POTotal), Value: money(total), Grand: true}}}
}

// placed are the codes of the plant and storage location a stock item is
// received into; none for any other item.
func placed(it POItem) []string {
	var out []string
	for _, c := range []string{it.Plant, it.Storage} {
		if c != "" {
			out = append(out, c)
		}
	}
	return out
}

// poSectionBody is a list of an order's page: the API's refusal to list
// it in its place.
func poSectionBody(s POSection, t ds.Table) templ.Component {
	if s.Error != nil {
		return RefusalMessage(*s.Error)
	}
	t.Density, t.Pagination = "compact", ds.Pagination{Next: s.More}
	return t
}

// poReceipts are the goods movements against the order, one row per
// item moved: receipts, returns and their reversals, each by its
// movement type as the API gives it.
func poReceipts(rs []POReceipt, s POSection) templ.Component {
	t := ds.Table{
		Caption: ds.M(i18n.POReceiptsTitle),
		Columns: columns([]i18n.Key{i18n.POReceiptNumber, i18n.POReceiptDate, i18n.POMovement, i18n.POItem, i18n.POQuantity}, i18n.POQuantity),
		Empty:   ds.Empty{Icon: "box", Title: ds.M(i18n.POReceiptsNone)},
	}
	for _, r := range rs {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Date(r.Date), ds.Code(r.Movement), number(r.Item),
			ds.Money(r.Quantity, r.Unit)}})
	}
	return poSectionBody(s, t)
}

// poDownPayments are the down payment requests for the order. A
// reference is another party's text, shown as data.
func poDownPayments(dps []PODownPayment, s POSection) templ.Component {
	t := ds.Table{
		Caption: ds.M(i18n.PODownTitle),
		Columns: columns([]i18n.Key{i18n.PONumber, i18n.POStatus, i18n.PODownAmount, i18n.PODownDue, i18n.PODownReference}, i18n.PODownAmount),
		Empty:   ds.Empty{Icon: "receipt-money", Title: ds.M(i18n.PODownNone)},
	}
	for _, d := range dps {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(d.Number), labelTag(d.Status, downTone(d.Status)), money(d.Amount), ds.Date(d.Due),
			ds.Data(d.Reference)}})
	}
	return poSectionBody(s, t)
}

// downTone is the tone of a down payment request's status.
func downTone(l Label) string {
	switch l.Key {
	case i18n.PODownOpen:
		return ds.Warning
	case i18n.PODownPaid, i18n.PODownCleared:
		return ds.Success
	default:
		return ds.Neutral
	}
}

// poChangesCard is the order's changes, the newest first, each linked
// to its page, with the way to all of them.
func poChangesCard(pp POPage) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.POEditsTitle),
		Columns: columns([]i18n.Key{i18n.POEditCreated, i18n.POStatus, i18n.POEditReason, i18n.POEditBase, i18n.PORevision, i18n.POEditBefore,
			i18n.POEditAfter}, i18n.POEditBefore, i18n.POEditAfter),
		Empty: ds.Empty{Icon: "history", Title: ds.M(i18n.POEditsNone)},
	}
	for _, c := range pp.Changes {
		revision := none
		if c.Revision != 0 {
			revision = number(c.Revision)
		}
		t.Rows = append(t.Rows, ds.Row{Href: c.Path, Cells: []templ.Component{ds.Date(c.Created.UTC()), labelTag(c.Status, poChangeTone(c.Status)),
			ds.Data(c.Reason), number(c.Base), revision, money(c.Before), money(c.After)}})
	}
	card := ds.Card{Title: ds.M(i18n.POEditsTitle), Body: poSectionBody(pp.ChangesList, t)}
	if pp.Links.Changes != "" {
		card.Foot = ds.Link{Label: ds.M(i18n.POEditsAll), Href: pp.Links.Changes, Standalone: true}
	}
	return card
}

// poChangeTone is the tone of a change's status; the word says it.
func poChangeTone(l Label) string {
	switch l.Key {
	case i18n.POEditPending:
		return ds.Warning
	case i18n.POEditApplied:
		return ds.Success
	case i18n.POEditRejected:
		return ds.Danger
	default:
		return ds.Neutral
	}
}
