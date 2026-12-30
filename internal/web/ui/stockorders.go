package ui

import (
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Stock transport orders between plants of one company (lane scrpur;
// ADR-0082 As built S2h, ADR-0085): the list, an order with its goods
// issue and receipt, and the form of a new one.

// The orders' paths, the verbs under an order's and the forms' fields.
const (
	StockOrdersPath   = "/purchasing/stock-transport-orders"
	NewStockOrderPath = StockOrdersPath + "/new"
	StockOrderCancel  = "cancel"
	StockOrderIssue   = "goods-issue"
	StockOrderReceipt = "goods-receipt"

	FieldStockFrom         = "supplying_plant"
	FieldStockTo           = "receiving_plant"
	FieldStockMaterial     = "item_material"
	FieldStockQuantity     = "item_quantity"
	FieldStockFromLocation = "item_from_location"
	FieldStockToLocation   = "item_to_location"
	FieldStockItemNo       = "item_no"
	FieldStockOrderBatch   = "batch_number"
	FieldStockOrderSerials = "serial_numbers"
)

// StockOrderPath is an order's page.
func StockOrderPath(id string) string { return StockOrdersPath + "/" + id }

// StockOrdersFor is the list with the query.
func StockOrdersFor(q url.Values) string { return listPath(StockOrdersPath, q) }

// StockOrderRow is an order in the list.
type StockOrderRow struct {
	Path, Number, Company, From, To string
	Date                            time.Time
	Items                           int
	Status                          Label
}

// StockOrderList is the list (listStockTransportOrders): the statuses as
// tabs, the companies to filter by, a page of orders, the next page's
// path, the way to a new order for a person who may write them, and the
// API's refusal.
type StockOrderList struct {
	Tabs      []StatusTab
	Status    string
	Companies []Option
	Rows      []StockOrderRow
	More, New string
	Refusal   *Refusal
	Invalid   bool
}

// StockOrders is the list, on the list template.
func StockOrders(s Shell, l StockOrderList) templ.Component {
	return Screen(s, statusList{Title: i18n.StockOrderTitle, Lead: i18n.StockOrderLead, TabsLabel: i18n.StockOrderStatusNav, NewLabel: i18n.StockOrderNew,
		RefusedTitle: i18n.StockOrderRefusedTitle, Path: StockOrdersPath, FilterID: "stockorders-company", New: l.New, Status: l.Status, Tabs: l.Tabs,
		Companies: l.Companies, Invalid: l.Invalid, Refusal: l.Refusal}.page(func() ds.Table { return stockOrdersTable(l) }))
}

// stockOrdersTable is a page of orders.
func stockOrdersTable(l StockOrderList) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.StockOrderTitle),
		Columns: columns([]i18n.Key{i18n.StockOrderNumber, i18n.InvoiceCompany, i18n.StockOrderDate, i18n.StockOrderFrom, i18n.StockOrderTo,
			i18n.StockOrderItemsCount, i18n.StockOrderStatus}, i18n.StockOrderItemsCount),
		Empty:      ds.Empty{Icon: "vehicle-truck-profile", Title: ds.M(i18n.StockOrderEmpty), Body: ds.M(i18n.StockOrderEmptyBody)},
		Pagination: ds.Pagination{Next: l.More}}
	for _, r := range l.Rows {
		t.Rows = append(t.Rows, ds.Row{Href: r.Path, Cells: []templ.Component{ds.Code(r.Number), ds.Code(r.Company), ds.Date(r.Date), party(r.From), party(r.To),
			number(r.Items), labelTag(r.Status, stockOrderTone(r.Status))}})
	}
	return t
}

// stockOrderTone is the tone of an order's status: in transit still to
// receive, received done.
func stockOrderTone(l Label) string {
	switch l.Key {
	case i18n.StockOrderStatusOpen:
		return ds.Info
	case i18n.StockOrderStatusInTransit:
		return ds.Warning
	case i18n.StockOrderStatusReceived:
		return ds.Success
	default:
		return ds.Neutral
	}
}

// StockOrderBatch is what a posting's form names for an item: its batch
// and its serial numbers, a field a number, as sent, and what is wrong
// with each.
type StockOrderBatch struct {
	Batch      string
	BatchError i18n.Key
	Serials    []Picked
}

// StockOrderItem is an item of an order: its quantities are the API's
// (ordered, in the material's base unit, and still in transit). Typed is
// what a posting's form held for it.
type StockOrderItem struct {
	No                                                       int32
	Material, Description, From, To                          string
	Quantity, Unit, Base, BaseUnit, InTransit, InTransitUnit string
	Typed                                                    StockOrderBatch
}

// StockOrderAction is a decision on the order at its version: its
// cancellation, its goods issue or its goods receipt.
type StockOrderAction struct{ Verb, Action, CSRF, ETag, Key string }

// StockOrderPage is an order (getStockTransportOrder): its plants, its
// items, the material documents of its goods issue and receipt (linked
// for a person who may read stock), the decisions offered, what was just
// done and the API's refusal.
type StockOrderPage struct {
	Number, Company, From, To              string
	Status                                 Label
	Date                                   time.Time
	Issue, IssuePath, Receipt, ReceiptPath string
	IssueDate, ReceiptDate                 *time.Time
	Items                                  []StockOrderItem
	Actions                                []StockOrderAction
	Batches                                Lookup      // the batch numbers' pick list of a posting's form (ADR-0087)
	Serials                                SerialPicks // the serial numbers' of the order's company
	Done                                   i18n.Key
	Refusal                                *Refusal
}

// StockOrder is the order's page, on the document template.
func StockOrder(s Shell, op StockOrderPage) templ.Component { return Screen(s, stockOrderDocument(op)) }

// stockOrderDocument fills the document: the order's facts, its
// decisions, then its items.
func stockOrderDocument(op StockOrderPage) ds.DocumentPage {
	document := func(number, path string, on *time.Time) templ.Component {
		if number == "" {
			return ds.M(i18n.LineNone)
		}
		return ds.Group(codeLink(number, path), until(on))
	}
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.StockOrderTitle), Href: StockOrdersPath}, {Label: ds.Raw(op.Number)}},
		Title:      ds.M(i18n.StockOrderDocTitle), Code: op.Number, Status: labelTag(op.Status, stockOrderTone(op.Status)),
		Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(op.Company)}, {Label: ds.M(i18n.StockOrderDate), Value: ds.Date(op.Date)},
			{Label: ds.M(i18n.StockOrderFrom), Value: party(op.From)}, {Label: ds.M(i18n.StockOrderTo), Value: party(op.To)},
			{Label: ds.M(i18n.StockOrderIssueDocument), Value: document(op.Issue, op.IssuePath, op.IssueDate)},
			{Label: ds.M(i18n.StockOrderReceiptDocument), Value: document(op.Receipt, op.ReceiptPath, op.ReceiptDate)}}}}
	items := ds.Table{Caption: ds.M(i18n.StockOrderItemsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.POItem, i18n.StockOrderMaterial, i18n.CatalogDescription, i18n.MovementQuantity, i18n.StockOrderBase,
			i18n.StockOrderInTransit, i18n.StockOrderFromLocation, i18n.StockOrderToLocation}, i18n.MovementQuantity, i18n.StockOrderBase, i18n.StockOrderInTransit)}
	for _, it := range op.Items {
		items.Rows = append(items.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Code(it.Material), ds.Data(it.Description),
			ds.Money(it.Quantity, it.Unit), ds.Money(it.Base, it.BaseUnit), ds.Money(it.InTransit, it.InTransitUnit), party(it.From), party(it.To)}})
	}
	var body []templ.Component
	for _, a := range op.Actions {
		body = append(body, stockOrderAction(a, op.Items, op.Batches, op.Serials))
	}
	body = append(body, ds.Card{Title: ds.M(i18n.StockOrderItemsTitle), Body: items})
	return ds.DocumentPage{Header: header, Notice: journalNotice("stockorder-done", op.Done, op.Refusal), Body: ds.Group(body...)}
}

// stockOrderSpecs are the decisions' words: the title, what follows and
// the button.
var stockOrderSpecs = map[string]struct{ Title, Help, Button i18n.Key }{
	StockOrderIssue:   {i18n.StockOrderIssueTitle, i18n.StockOrderIssueHint, i18n.StockOrderIssueButton},
	StockOrderReceipt: {i18n.StockOrderReceiptTitle, i18n.StockOrderReceiptHint, i18n.StockOrderReceiptButton},
	StockOrderCancel:  {i18n.StockOrderCancelTitle, i18n.StockOrderCancelHint, i18n.StockOrderCancelButton},
}

// stockOrderAction is a decision's form: a real form posting the CSRF
// token, the order's ETag as If-Match and its own idempotency key. A
// posting asks, for each item, for the batch, searched among the batch
// numbers, and the serial numbers, a line a number searched among the
// company's (serialLines), that a batch-managed or serial-managed
// material needs; left empty for any other. The company travels with
// the form: the send holds each number to its list.
func stockOrderAction(a StockOrderAction, items []StockOrderItem, batches Lookup, serials SerialPicks) templ.Component {
	spec := stockOrderSpecs[a.Verb]
	form := ds.ActionForm{ID: "stockorder-" + a.Verb, Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Title: ds.M(spec.Title),
		Help: ds.M(spec.Help), Submit: ds.Button{Label: ds.M(spec.Button), Kind: ds.Primary, Attrs: templ.Attributes{"id": "stockorder-" + a.Verb + "-button"}}}
	if a.Verb == StockOrderCancel {
		form.Submit.Kind = ds.Danger
		return ds.Card{Body: form}
	}
	form.Hidden = append(form.Hidden, ds.Hidden{Name: FieldCompany, Value: serials.Company})
	named := make([]SerialItem, 0, len(items))
	for _, it := range items {
		no := strconv.FormatInt(int64(it.No), 10)
		form.Hidden = append(form.Hidden, ds.Hidden{Name: FieldStockItemNo, Value: no})
		form.Fields = append(form.Fields,
			msgError(ds.Field{ID: "stockorder-" + a.Verb + "-batch-" + no, Name: FieldStockOrderBatch, Label: ds.M(i18n.StockOrderBatch, it.No, it.Material),
				Value: it.Typed.Batch, Optional: true, Code: true, Attrs: typed(""), Pick: batches.Search("")}, it.Typed.BatchError))
		named = append(named, SerialItem{No: it.No, Name: it.Material, Serials: it.Typed.Serials})
	}
	form.Body, form.Also = serialLines("stockorder-"+a.Verb+"-serials", named, serials)
	return ds.Card{Body: form}
}

// StockOrderLine is an item of the form as typed, by its fields' names,
// and what is wrong with each.
type StockOrderLine struct {
	No     int
	Values map[string]string
	Errors map[string]i18n.Key
}

// StockOrderForm is the form of a new order
// (createStockTransportOrder): the plants as typed, the lines, what is
// wrong with them, its pick lists, and the API's refusal. Barred: the
// person may not write stock transport orders and gets no form.
type StockOrderForm struct {
	Barred             bool
	From, To           string
	FromError, ToError i18n.Key
	LinesError         i18n.Key
	Lines              []StockOrderLine
	Picks              StockOrderPicks
	CSRF, Key          string
	Refusal            *Refusal
}

// StockOrderPicks are the form's pick lists (lookups.go, ADR-0087): the
// plants of the companies the person may act in and the units listed,
// those companies' storage locations (each by its plant's code and its
// own, P100/FG01) a list the lines share, the materials searched.
type StockOrderPicks struct {
	Plants, Locations, Materials, Units Lookup
}

// stockOrderLocations is the id of the storage locations the lines
// offer.
const stockOrderLocations = "stockorder-locations"

// NewStockOrder is the form, on the form template.
func NewStockOrder(s Shell, f StockOrderForm) templ.Component {
	return Screen(s, stockOrderFormPage(f))
}

// stockOrderFormPage fills the form's page: the plants, then a section
// for each item.
func stockOrderFormPage(f StockOrderForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.StockOrderTitle), Href: StockOrdersPath}, {Label: ds.M(i18n.StockOrderNewTitle)}},
		Title: ds.M(i18n.StockOrderNewTitle), Sub: ds.M(i18n.StockOrderNewLead)}
	if f.Barred {
		return barredPage(header, i18n.StockOrderBarredTitle, i18n.StockOrderBarred)
	}
	sections := []ds.Section{{Title: ds.M(i18n.StockOrderPlantsTitle), Fields: []ds.Field{
		picked(msgError(ds.Field{ID: "stockorder-from", Name: FieldStockFrom, Label: ds.M(i18n.StockOrderFrom), Help: ds.M(i18n.StockOrderPlantHint), Value: f.From,
			Code: true, Required: true, Attrs: typed("")}, f.FromError), f.Picks.Plants.Choose(f.From, false, "")),
		picked(msgError(ds.Field{ID: "stockorder-to", Name: FieldStockTo, Label: ds.M(i18n.StockOrderTo), Value: f.To, Code: true, Required: true,
			Attrs: typed("")}, f.ToError), f.Picks.Plants.Choose(f.To, false, ""))}}}
	for _, l := range f.Lines {
		sections = append(sections, stockOrderLineSection(f.Picks, l))
	}
	var lists templ.Component
	if f.Picks.Locations.searched() {
		lists = f.Picks.Locations.SharedList(stockOrderLocations)
	}
	notice := journalNotice("", "", f.Refusal)
	if f.LinesError != "" {
		notice = ds.Message{ID: "stockorder-lines-error", Tone: ds.Danger, Title: ds.M(f.LinesError)}
	}
	form := ds.Form{ID: "stockorder-form", Action: NewStockOrderPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, Sections: sections,
		Body: lists,
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.StockOrderCreateButton), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "stockorder-send-button"}},
			ds.Button{Label: ds.M(i18n.StockOrderBack), Href: StockOrdersPath})}
	return ds.FormPage{Header: header, Notice: notice, Form: form}
}

// stockOrderLineSection is an item's fields, each code picked from its
// list; only the first item is marked required, since a line left empty
// is left out.
func stockOrderLineSection(p StockOrderPicks, l StockOrderLine) ds.Section {
	no := strconv.Itoa(l.No)
	field := func(fd ds.Field, pick *ds.Pick) ds.Field {
		fd.ID, fd.Value, fd.Attrs = "stockorder-"+fd.Name+"-"+no, l.Values[fd.Name], typed("")
		fd.Required, fd.Optional = l.No == 1 && fd.Name != FieldItemUnit, l.No != 1 || fd.Name == FieldItemUnit
		return msgError(picked(fd, pick), l.Errors[fd.Name])
	}
	return ds.Section{Title: ds.M(i18n.StockOrderLineTitle, l.No), Fields: []ds.Field{
		field(ds.Field{Name: FieldStockMaterial, Label: ds.M(i18n.StockOrderMaterial), Code: true}, p.Materials.Search("")),
		field(ds.Field{Name: FieldStockQuantity, Label: ds.M(i18n.MovementQuantity)}, nil),
		field(ds.Field{Name: FieldItemUnit, Label: ds.M(i18n.MovementUnit), Help: ds.M(i18n.StockOrderUnitHint), Code: true},
			p.Units.Choose(l.Values[FieldItemUnit], true, "")),
		field(ds.Field{Name: FieldStockFromLocation, Label: ds.M(i18n.StockOrderFromLocation), Code: true}, p.Locations.Shared(stockOrderLocations)),
		field(ds.Field{Name: FieldStockToLocation, Label: ds.M(i18n.StockOrderToLocation), Code: true}, p.Locations.Shared(stockOrderLocations))}}
}
