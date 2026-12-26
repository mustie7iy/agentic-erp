package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// SalesOrder is one sales order on the document template (ADR-0067,
// ADR-0085): its customer, dates, value and state in the header with its
// changes as a tab, then what was done or refused, the state that stands
// in the way (a credit block, a cancellation), the person's actions, the
// customer's exposure while the order is blocked, its items with their
// quantities as the API gives them, its deliveries and its billing
// documents.
func SalesOrder(s Shell, sp SalesOrderPage) templ.Component {
	return Screen(s, salesOrderDocument(sp))
}

// salesOrderDocument fills the document.
func salesOrderDocument(sp SalesOrderPage) ds.DocumentPage {
	notices := salesOrderStates(sp)
	if done := doneOrRefused("order-done", sp.Done, sp.Refusal); done != nil {
		notices = append([]templ.Component{done}, notices...)
	}
	var body []templ.Component
	if len(sp.Actions) > 0 {
		body = append(body, salesOrderActions(sp.Actions))
	}
	if sp.Exposure != nil || sp.ExposureRefusal != nil {
		body = append(body, salesOrderExposure(sp))
	}
	body = append(body, salesOrderDeliveries(sp))
	if !sp.BillingHidden {
		body = append(body, salesOrderBilling(sp))
	}
	if sp.Deliver != nil {
		body = append(body, ds.Card{Title: ds.M(i18n.SalesOrderDeliverTitle), Body: salesOrderDeliverForm(*sp.Deliver)})
	}
	body = append(body, journalLinks(journalLink{sp.Header.CustomerPath, i18n.SalesOrderCustomerLink},
		journalLink{SalesOrdersFor(customerOnly(sp.Header)), i18n.SalesOrderCustomerOrders}, journalLink{sp.Audit, i18n.AuditLink})...)
	lines := salesOrderLines(sp.Header, sp.Items)
	return ds.DocumentPage{Header: salesOrderHeader(sp.Header, sp.Edit, sp.Bill, sp.Ship, sp.Revenue), Notice: noticeGroup(notices), Body: ds.Group(body...), Lines: &lines}
}

// customerOnly is the orders' list's query of the order's customer.
func customerOnly(h SalesOrderHeader) map[string][]string {
	return map[string][]string{FieldSalesCustomer: {h.CustomerID}}
}

// salesOrderStates says what state stands in the way of the order: its
// credit block, which stops its deliveries and billing until a credit
// manager decides, or its cancellation, by whom, when and why (a
// person's text: data).
func salesOrderStates(sp SalesOrderPage) []templ.Component {
	var out []templ.Component
	if sp.Header.Credit.Key == i18n.SalesOrderCreditBlocked && sp.Header.Status.Key == i18n.SalesOrderStatusConfirmed {
		out = append(out, ds.Message{Tone: ds.Warning, ID: "order-blocked", Title: ds.M(i18n.SalesOrderBlockedTitle), Body: ds.M(i18n.SalesOrderBlockedBody)})
	}
	if c := sp.Cancelled; c != nil {
		facts := []ds.Fact{{Label: ds.M(i18n.SalesOrderCancelledBy), Value: party(c.By)}}
		if c.At != nil {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderCancelledAt), Value: ds.Date(c.At.UTC())})
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderCancelReason), Value: ds.Data(c.Reason)})
		out = append(out, ds.Message{Tone: ds.Neutral, ID: "order-cancelled", Title: ds.M(i18n.SalesOrderCancelledTitle),
			Body: ds.Facts{Rows: true, Items: facts}})
	}
	if r := sp.Released; r != nil {
		facts := []ds.Fact{{Label: ds.M(i18n.SalesOrderReleasedBy), Value: party(r.By)}}
		if r.At != nil {
			facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderReleasedAt), Value: ds.Date(r.At.UTC())})
		}
		out = append(out, ds.Message{Tone: ds.Success, ID: "order-released", Title: ds.M(i18n.SalesOrderReleasedTitle), Body: ds.Facts{Rows: true, Items: facts}})
	}
	return out
}

// salesOrderCrumbs is where an order's pages are: the orders' list, then
// the order.
func salesOrderCrumbs(h SalesOrderHeader) ds.Breadcrumb {
	return ds.Breadcrumb{{Label: ds.M(i18n.SalesOrderListTitle), Href: SalesOrdersPath}, {Label: ds.Raw(h.Number)}}
}

// salesOrderHeader is the top of each of an order's pages: its number
// and state, its key facts, the links to its form, its billing and its
// delivery from stock for a person who may use them, and its parts as
// tabs.
func salesOrderHeader(h SalesOrderHeader, edit, bill, ship, revenue string) ds.PageHeader {
	facts := []ds.Fact{
		{Label: ds.M(i18n.SalesOrderCustomer), Value: party(h.Customer)},
		{Label: ds.M(i18n.SalesOrderBillTo), Value: party(h.BillTo)},
		{Label: ds.M(i18n.SalesOrderPayer), Value: party(h.Payer)},
		{Label: ds.M(i18n.InvoiceCompany), Value: party(h.Company)},
		{Label: ds.M(i18n.SalesOrderDate), Value: ds.Date(h.Date)},
		{Label: ds.M(i18n.SalesOrderRequested), Value: optionalDate(h.Requested)},
		{Label: ds.M(i18n.SalesOrderNet), Value: ds.Amount{Value: h.Net.Amount, Currency: h.Net.Currency, Large: true}},
		{Label: ds.M(i18n.SalesOrderTerm), Value: code(h.PaymentTerm)},
		{Label: ds.M(i18n.SalesOrderPlant), Value: ds.Data(h.Plant)},
		{Label: ds.M(i18n.SalesDataPartial), Value: labelMsg(h.Partial)},
	}
	if h.DeliveryBlock != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderDeliveryBlock), Value: ds.Tag{Label: ds.Raw(h.DeliveryBlock), Tone: ds.Warning}})
	}
	if h.Quotation != "" {
		quotation := templ.Component(ds.Code(h.Quotation))
		if h.QuotationPath != "" {
			quotation = ds.Link{Label: ds.Raw(h.Quotation), Href: h.QuotationPath, Code: true}
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.SalesOrderQuotation), Value: quotation})
	}
	var actions []templ.Component
	if edit != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OrderEntryEdit), Href: edit, Icon: "edit"})
	}
	if ship != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.OutboundNew), Href: ship, Icon: "arrow-export"})
	}
	if bill != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.BillingNew), Href: bill, Icon: "document-arrow-right"})
	}
	if revenue != "" {
		actions = append(actions, ds.Button{Label: ds.M(i18n.RevRecForOrder), Href: revenue, Icon: "document-checkmark"})
	}
	return ds.PageHeader{Breadcrumb: salesOrderCrumbs(h), Title: ds.M(i18n.SalesOrderTitle), Code: h.Number, Status: salesOrderState(h.Status, h.Credit),
		Facts: ds.Facts{Items: facts}, Actions: ds.Group(actions...), Tabs: salesOrderTabs(h)}
}

// salesOrderTabs are an order's parts, each a link: the order itself and
// its changes, counted as the API counts them.
func salesOrderTabs(h SalesOrderHeader) ds.Tabs {
	return ds.Tabs{Label: ds.M(i18n.SalesOrderTabsLabel), Items: []ds.Tab{
		{Label: ds.M(i18n.SalesOrderTabOrder), Href: SalesOrderPath(h.ID), Current: h.Tab == ""},
		{Label: ds.M(i18n.SalesOrderTabChanges), Href: SalesOrderChangesPath(h.ID), Current: h.Tab == SalesOrderChanges, Count: strconv.Itoa(int(h.Changes))},
	}}
}

// salesOrderActionSpecs are what each action's form says: confirming and
// releasing are the page's primary action (an order is never both a
// draft and blocked), cancelling and rejecting are not undone and ask
// for the reason the API records.
var salesOrderActionSpecs = map[string]struct {
	Button, Hint, Reason i18n.Key
	Kind                 string
}{
	SalesOrderConfirm:  {i18n.SalesOrderConfirmButton, i18n.SalesOrderConfirmHint, "", ds.Primary},
	SalesOrderRelease:  {i18n.SalesOrderReleaseButton, i18n.SalesOrderReleaseHint, "", ds.Primary},
	SalesOrderCancel:   {i18n.SalesOrderCancelButton, i18n.SalesOrderCancelHint, i18n.SalesOrderCancelReason, ds.DangerKind},
	SalesOrderReject:   {i18n.SalesOrderRejectButton, i18n.SalesOrderRejectHint, i18n.SalesOrderRejectReason, ds.DangerKind},
	SalesOrderWithdraw: {i18n.SalesOrderWithdrawButton, i18n.SalesOrderWithdrawHint, i18n.SalesOrderWithdrawReason, ""},
}

// salesOrderActions are the person's actions on the order in its state,
// as the row of decisions first in the page's body (polish 2).
func salesOrderActions(actions []SalesOrderAction) ds.Decisions {
	d := ds.Decisions{Label: ds.M(i18n.SalesOrderActionsTitle)}
	for _, a := range actions {
		d.Forms = append(d.Forms, salesOrderActionForm(a))
	}
	return d
}

// salesOrderActionForm is one action: a real form posting the CSRF
// token, the order's ETag as If-Match and the form's own idempotency key,
// with the reason where the API takes one. A destructive action's
// required reason is its confirmation, as a supplier's block's is.
func salesOrderActionForm(a SalesOrderAction) ds.ActionForm {
	spec := salesOrderActionSpecs[a.Verb]
	var fields []ds.Field
	if spec.Reason != "" {
		fields = append(fields, ds.Field{Kind: ds.TextAreaField, ID: "order-" + a.Verb + "-text", Name: FieldComment, Label: ds.M(spec.Reason),
			Help: ds.M(i18n.ActionReasonHint), Value: a.Reason, Error: keyMsg(a.ReasonError), Required: true})
	}
	id, hidden, button := "order-"+a.Verb, sentHidden(a.ETag, a.Key), ds.M(spec.Button)
	if a.Item > 0 {
		id = id + "-" + strconv.Itoa(int(a.Item))
		hidden, button = append(hidden, ds.Hidden{Name: FieldWithdrawItem, Value: strconv.Itoa(int(a.Item))}), ds.M(spec.Button, a.Item)
		fields[0].ID = id + "-text"
	}
	return ds.ActionForm{ID: id, Action: a.Action, CSRF: a.CSRF, Hidden: hidden, Help: ds.M(spec.Hint), Fields: fields,
		Submit: ds.Button{Label: button, Kind: spec.Kind, Attrs: templ.Attributes{"id": id + "-button"}}}
}

// salesOrderExposure is the credit exposure of the order's payer in the
// order's company while the order is blocked, as the API sums it (the
// workspace adds nothing), with the way to the payer's credit limit; or
// the API's refusal of it.
func salesOrderExposure(sp SalesOrderPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.SalesOrderExposureTitle)}
	if sp.ExposureRefusal != nil {
		c.Body = RefusalMessage(*sp.ExposureRefusal)
		return c
	}
	e := sp.Exposure
	within := ds.Tag{Label: ds.M(i18n.SalesOrderExposureOver), Tone: ds.Warning}
	if e.Within {
		within = ds.Tag{Label: ds.M(i18n.SalesOrderExposureWithin), Tone: ds.Success}
	}
	limit, available := templ.Component(ds.M(i18n.SalesOrderExposureNoLimit)), templ.Component(none)
	if e.HasLimit {
		limit, available = optionalMoney(e.Limit), optionalMoney(e.Available)
	}
	c.Body = ds.Facts{Rows: true, Items: []ds.Fact{
		{Label: ds.M(i18n.SalesOrderPayer), Value: party(e.Payer)},
		{Label: ds.M(i18n.SalesOrderExposureOpenItems, e.OpenItemCount), Value: money(e.OpenItems)},
		{Label: ds.M(i18n.SalesOrderExposureOpenOrders, e.OpenOrderCount), Value: money(e.OpenOrders)},
		{Label: ds.M(i18n.SalesOrderExposureTotal), Value: money(e.Exposure)},
		{Label: ds.M(i18n.SalesOrderExposureLimit), Value: limit},
		{Label: ds.M(i18n.SalesOrderExposureAvailable), Value: available},
		{Label: ds.M(i18n.SalesOrderExposureState), Value: within},
	}}
	if e.LimitPath != "" {
		c.Foot = ds.Link{Label: ds.M(i18n.CustomerCreditLimit), Href: e.LimitPath, Standalone: true}
	}
	return c
}

// salesOrderLines are the order's items with their quantities as the
// API gives them, each in the item's unit, and the order's net value as
// the API sums it. An item's description is the order's text: data.
func salesOrderLines(h SalesOrderHeader, items []SalesOrderItem) ds.LineItems {
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderItemsTitle),
		Columns: columns([]i18n.Key{i18n.SalesOrderItem, i18n.SalesOrderItemDescription, i18n.SalesOrderItemOrdered, i18n.SalesOrderItemConfirmed,
			i18n.SalesOrderItemDelivered, i18n.SalesOrderItemBilled, i18n.SalesOrderItemPrice, i18n.SalesOrderNet, i18n.SalesOrderItemTax},
			i18n.SalesOrderItemOrdered, i18n.SalesOrderItemConfirmed, i18n.SalesOrderItemDelivered, i18n.SalesOrderItemBilled, i18n.SalesOrderItemPrice,
			i18n.SalesOrderNet),
		Empty:   ds.Empty{Title: ds.M(i18n.SalesOrderItemsNone)},
		Density: "compact",
	}
	for _, it := range items {
		confirmed := templ.Component(none)
		if it.Confirmed != "" {
			confirmed = ds.Money(it.Confirmed, it.Unit)
		}
		price := templ.Component(money(it.Price))
		if it.PriceUnit > 1 {
			price = ds.Group(money(it.Price), ds.Value(" "), ds.M(i18n.SalesOrderItemPer, it.PriceUnit, it.Unit))
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), salesOrderItemText(it), ds.Money(it.Quantity, it.Unit), confirmed,
			ds.Money(it.Delivered, it.Unit), ds.Money(it.Billed, it.Unit), price, money(it.Net), codeOrNone(it.TaxCode)}})
	}
	return ds.LineItems{Table: t, Totals: []ds.Total{{Label: ds.M(i18n.SalesOrderNet), Value: money(h.Net), Grand: true}}}
}

// salesOrderItemText is an item's key and description, and that a
// change removed or rejected it.
func salesOrderItemText(it SalesOrderItem) templ.Component {
	out := []templ.Component{}
	if it.Key != "" {
		out = append(out, ds.Code(it.Key), ds.Value(" "))
	}
	out = append(out, ds.Data(it.Description))
	if it.Removed {
		out = append(out, ds.Value(" "), ds.Tag{Label: ds.M(i18n.SalesOrderItemRemoved), Small: true})
	}
	switch {
	case it.Withdrawn:
		out = append(out, ds.Value(" "), ds.Tag{Label: ds.M(i18n.SalesOrderItemWithdrawn), Small: true})
	case it.Rejected:
		out = append(out, ds.Value(" "), ds.Tag{Label: ds.M(i18n.SalesOrderItemRejected), Tone: ds.Danger, Small: true})
	}
	if it.ByOrder {
		out = append(out, ds.Value(" "), ds.Tag{Label: ds.M(i18n.SalesOrderItemByOrder), Tone: ds.Info, Small: true})
	}
	return ds.Group(out...)
}

// salesOrderDeliveries are the deliveries confirmed on the order, a row
// per item delivered; or the API's refusal of them.
func salesOrderDeliveries(sp SalesOrderPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.SalesOrderDeliveriesTitle)}
	if sp.DeliveriesRefusal != nil {
		c.Body = RefusalMessage(*sp.DeliveriesRefusal)
		return c
	}
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderDeliveriesTitle),
		Columns: columns([]i18n.Key{i18n.SalesOrderDelivery, i18n.SalesOrderDeliveryDate, i18n.SalesOrderItem, i18n.SalesOrderItemDescription,
			i18n.SalesOrderDeliveryQuantity, i18n.SalesOrderDeliveryOutbound, i18n.SalesOrderDeliveryDocument}, i18n.SalesOrderDeliveryQuantity),
		Empty:      ds.Empty{Icon: "box", Title: ds.M(i18n.SalesOrderDeliveriesNone), Body: ds.M(i18n.SalesOrderDeliveriesNoneBody)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: sp.DeliveriesMore},
	}
	for _, d := range sp.Deliveries {
		outbound, document := salesOrderDeliveryCode(d.Outbound, d.OutboundPath), salesOrderDeliveryCode(d.Document, d.DocumentPath)
		if d.Reversed != nil {
			outbound = ds.Group(outbound, ds.Value(" "), ds.Tag{Label: ds.M(i18n.SalesOrderDeliveryReversed), Small: true}, ds.Value(" "),
				ds.Date(*d.Reversed))
		}
		if d.ReversalDocument != "" {
			document = ds.Group(document, ds.Value(" "), salesOrderDeliveryCode(d.ReversalDocument, d.ReversalDocumentPath))
		}
		for _, it := range d.Items {
			t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(d.No), ds.Date(d.Date), number(it.No), ds.Data(it.Description),
				ds.Money(it.Quantity, it.Unit), outbound, document}})
		}
	}
	c.Body = t
	return c
}

// salesOrderDeliveryCode is a delivery's outbound delivery or material
// document: its number, linked to its page where the person may read it,
// or the dash on a delivery confirmed by hand.
func salesOrderDeliveryCode(number, path string) templ.Component {
	if number == "" {
		return none
	}
	return codeLink(number, path)
}

// salesOrderBilling are the order's billing documents, each linked to its
// page; or the API's refusal of them.
func salesOrderBilling(sp SalesOrderPage) ds.Card {
	c := ds.Card{Title: ds.M(i18n.SalesOrderBillingTitle)}
	if sp.BillingRefusal != nil {
		c.Body = RefusalMessage(*sp.BillingRefusal)
		return c
	}
	t := ds.Table{
		Caption: ds.M(i18n.SalesOrderBillingTitle),
		Columns: columns([]i18n.Key{i18n.SalesOrderBillingNumber, i18n.SalesOrderBillingDate, i18n.SalesOrderNet, i18n.SalesOrderStatus,
			i18n.SalesOrderBillingInvoice}, i18n.SalesOrderNet),
		Empty:      ds.Empty{Icon: "document", Title: ds.M(i18n.SalesOrderBillingNone)},
		Density:    "compact",
		Pagination: ds.Pagination{Next: sp.BillingMore},
	}
	for _, b := range sp.Billing {
		t.Rows = append(t.Rows, ds.Row{Href: b.Path, Cells: []templ.Component{ds.Code(b.Number), ds.Date(b.Date), money(b.Net), labelTag(b.Status, ds.Neutral),
			code(b.Invoice)}})
	}
	c.Body = t
	return c
}

// salesOrderDeliverForm confirms a delivery: its date and, for each item
// still on the order, the quantity delivered in the item's unit; an item
// left empty is not delivered. Each line's number and unit go with it
// as hidden fields, in the lines' order.
func salesOrderDeliverForm(f SalesOrderDeliveryForm) ds.ActionForm {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	lines := ds.EditLines{ID: "deliver-lines", Title: ds.M(i18n.SalesOrderDeliverLines), Help: ds.M(i18n.SalesOrderDeliverLinesHint),
		Error: keyMsg(f.LinesError), Columns: columns([]i18n.Key{i18n.SalesOrderItem, i18n.SalesOrderDeliveryQuantity}, i18n.SalesOrderDeliveryQuantity)}
	for i, l := range f.Lines {
		hidden = append(hidden, ds.Hidden{Name: FieldDeliveryItem, Value: strconv.Itoa(int(l.No))}, ds.Hidden{Name: FieldDeliveryUnit, Value: l.Unit})
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.SalesOrderDeliverLine, l.No, l.Description, l.Unit), Cells: []ds.EditCell{{
			ID: "deliver-quantity-" + strconv.Itoa(i), Name: FieldDeliveryQuantity, Value: l.Quantity, Error: keyMsg(l.Error), Numeric: true,
			Attrs: templ.Attributes{"inputmode": "decimal"}}}})
	}
	return ds.ActionForm{Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Help: ds.M(i18n.SalesOrderDeliverHint),
		Fields: []ds.Field{{Kind: ds.DateField, ID: "deliver-date", Name: FieldDate, Label: ds.M(i18n.SalesOrderDeliveryDate),
			Help: ds.M(i18n.SalesOrderDeliveryDateHint), Value: f.Date, Error: keyMsg(f.DateError), Required: true}},
		Body:   lines,
		Submit: ds.Button{Label: ds.M(i18n.SalesOrderDeliverButton), Attrs: templ.Attributes{"id": "deliver-button"}}}
}
