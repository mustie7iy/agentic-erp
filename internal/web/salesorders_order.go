package web

import (
	"cmp"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An order's own page reads the order and a page of its deliveries, its
// billing documents and, while it is blocked for credit, its customer's
// exposure in its company: with getCurrentPrincipal five calls (ADR-0052
// §10: six). Its changes, which need the names of who made them, are a
// page of their own. The customer, the company, the plant and the
// quotation are named by the API on the order.

// The notices of an action done, by the done parameter of the address
// the action redirects to.
var salesOrderDone = map[string]i18n.Key{"confirmed": i18n.SalesOrderDoneConfirmed, "cancelled": i18n.SalesOrderDoneCancelled,
	"released": i18n.SalesOrderDoneReleased, "rejected": i18n.SalesOrderDoneRejected, "delivered": i18n.SalesOrderDoneDelivered,
	"withdrawn": i18n.SalesOrderDoneWithdrawn}

// salesItemChanges are the kinds of change of an order's item.
var salesItemChanges = map[string]i18n.Key{"added": i18n.SalesOrderItemAdded, "changed": i18n.SalesOrderItemChanged,
	"removed": i18n.SalesOrderItemRemoved, "rejected": i18n.SalesOrderItemRejected, "rejection_withdrawn": i18n.SalesOrderItemWithdrawn}

// salesBillingStatuses are a billing document's statuses.
var salesBillingStatuses = map[string]i18n.Key{"created": i18n.SalesOrderBillingCreated, "posted": i18n.SalesOrderBillingPosted,
	"cancelled": i18n.SalesOrderBillingCancelled}

// salesOrderTyped is what the person typed in one of the page's forms,
// and what is wrong with it; the page is rendered again with it.
type salesOrderTyped struct {
	verb, reason string
	reasonErr    i18n.Key
	delivery     *deliveryTyped
	item         int32 // the item whose rejection's withdrawal was typed
}

// salesOrder is an order's own page.
func (s *Server) salesOrder(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSalesOrder(w, r, p, m, id, http.StatusOK, salesOrderTyped{}, nil)
}

// readSalesOrder reads the order (getSalesOrder) and its ETag. ok is
// false when the answer is already written: not found, or the refusal on
// a page of its own.
func (s *Server) readSalesOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.SalesOrder, string, bool) {
	res, err := s.API.GetSalesOrder(r.Context(), gen.GetSalesOrderParams{ID: id})
	got, ok := res.(*gen.GetSalesOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getSalesOrder", res, err)
		if !show {
			return gen.SalesOrder{}, "", false
		}
		if prob.Status == http.StatusNotFound {
			s.notFound(w, r)
			return gen.SalesOrder{}, "", false
		}
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.SalesOrderTitle, ui.SalesOrdersPath, p, m), i18n.SalesOrderRefused,
			ui.SalesOrdersPath, i18n.SalesOrderBack, *explainIn(i18n.SalesOrderProblems, i18n.SalesOrderRefused, prob, m)))
		return gen.SalesOrder{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// orderParty is a party of a sales order (its bill-to party, its payer;
// V251) as its documents show it: its number and name as the API gives
// them, its id where it gives neither.
func orderParty(sp gen.SalesOrderParty) string {
	return cmp.Or(codeName(sp.PartnerNumber, sp.PartnerName), sp.PartnerID.String())
}

// optOrderParty is orderParty of a party the API may leave out (a
// document of an earlier version), "" without one: the page then shows
// none, never a party the workspace assumed.
func optOrderParty(sp gen.OptSalesOrderParty) string {
	if v, ok := sp.Get(); ok {
		return orderParty(v)
	}
	return ""
}

// salesOrderHeader is the order as the top of its pages shows it, on the
// tab; the customer and the quotation are linked for a person who may
// read them.
func salesOrderHeader(o gen.SalesOrder, m me, tab string) ui.SalesOrderHeader {
	h := ui.SalesOrderHeader{ID: o.ID.String(), Number: o.DocumentNumber, Company: codeName(o.CompanyCode, o.CompanyName),
		Customer: codeName(o.CustomerNumber, o.CustomerName), CustomerID: o.CustomerID.String(), Currency: o.Currency, PaymentTerm: o.PaymentTermCode,
		Quotation: o.QuotationNumber.Or(""), Plant: codeName(o.PlantCode.Or(""), o.PlantName.Or("")), Date: o.OrderDate, Net: moneyOf(o.NetAmount),
		Status: labelOf(salesOrderStatuses, o.Status), Credit: labelOf(salesCreditBlocks, o.CreditBlock), Changes: o.Changes, Complete: o.Complete, Tab: tab,
		BillTo: orderParty(o.BillTo), Payer: orderParty(o.Payer)}
	if d, ok := o.RequestedDeliveryDate.Get(); ok {
		h.Requested = &d
	}
	if code, ok := o.DeliveryBlockCode.Get(); ok {
		h.DeliveryBlock = codeName(code, o.DeliveryBlock.Or(""))
	}
	h.Partial = labelOf(ui.PartialDeliveryKeys, o.PartialDelivery)
	if m.may(permReadSuppliers) {
		h.CustomerPath = ui.CustomerPath(o.CustomerID.String())
	}
	if q, ok := o.QuotationID.Get(); ok && m.may(permReadQuotations) {
		h.QuotationPath = ui.QuotationPath(q.String())
	}
	return h
}

// showSalesOrder reads the order and renders its page with status: the
// actions' forms fresh (the order's current ETag, new idempotency keys)
// holding what the person typed, and the API's refusal of what they
// asked.
func (s *Server) showSalesOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t salesOrderTyped, refused *ui.Refusal) {
	o, tag, ok := s.readSalesOrder(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	sp := ui.SalesOrderPage{Header: salesOrderHeader(o, m, ""), Items: salesOrderItems(o.Items), Done: salesOrderDone[q.Get("done")], Refusal: refused,
		Audit: auditLink(m, o.ID)}
	sp.Cancelled, sp.Released = salesOrderCancelled(o), salesOrderReleased(o)
	sp.Actions = salesOrderActions(o, m, p, tag, t)
	sp.Deliver = salesOrderDeliverForm(o, m, p, t.delivery)
	open := o.Status != "cancelled"
	if open && m.may(permWriteSalesOrders) {
		sp.Edit = ui.SalesOrderEditPath(o.ID.String())
	}
	if o.Status == "confirmed" && o.CreditBlock != "blocked" && m.may(permWriteBilling) {
		sp.Bill = ui.NewBillingFor(o.ID.String())
	}
	if o.Status == "confirmed" && (m.may(permWriteRevenue) || m.may(permRevRecRead)) {
		sp.Revenue = ui.NewRevenueContractFor(o.ID.String())
	}
	if salesOrderFromStock(o) && m.may(permWriteShipping) {
		sp.Ship = ui.NewOutboundDeliveryFor(o.ID.String())
	}
	if !s.salesOrderReads(w, r, p, m, o, q, &sp) {
		return
	}
	s.render(w, r, status, ui.SalesOrder(s.page(i18n.SalesOrderTitle, ui.SalesOrdersPath, p, m), sp))
}

// salesOrderReads are the page's reads besides the order: its deliveries,
// its billing documents for a person who may read them and its
// customer's exposure while it is blocked, each refused in its own
// place. ok is false when the answer was written instead.
func (s *Server) salesOrderReads(w http.ResponseWriter, r *http.Request, p *person, m me, o gen.SalesOrder, q url.Values, sp *ui.SalesOrderPage) bool {
	var ok bool
	if sp.Deliveries, sp.DeliveriesMore, sp.DeliveriesRefusal, ok = s.salesOrderDeliveries(w, r, p, m, o.ID, q); !ok {
		return false
	}
	sp.BillingHidden = !m.may(permReadBilling)
	if !sp.BillingHidden {
		if sp.Billing, sp.BillingMore, sp.BillingRefusal, ok = s.salesOrderBilling(w, r, p, m, o.ID); !ok {
			return false
		}
	}
	if o.CreditBlock == "blocked" && o.Status == "confirmed" && m.may(permReadCredit) {
		if sp.Exposure, sp.ExposureRefusal, ok = s.salesOrderExposure(w, r, p, m, o); !ok {
			return false
		}
	}
	return true
}

// salesOrderFromStock is whether the order may be delivered from stock
// by an outbound delivery (ADR-0083): it is confirmed, not blocked for
// credit nor complete, and an item that stands is of a material the
// availability check confirmed, which it does only for a material kept
// in stock, or, on an order without a plant, which nothing checks, of
// any material. The API decides (createOutboundDelivery); the form says
// why it refuses.
func salesOrderFromStock(o gen.SalesOrder) bool {
	if o.Status != "confirmed" || o.CreditBlock == "blocked" || o.Complete {
		return false
	}
	for _, it := range o.Items {
		if it.MaterialID.Set && !it.RemovedInChange.Set && (it.ConfirmedQuantity.Set || !o.PlantID.Set) {
			return true
		}
	}
	return false
}

// salesOrderItems are the order's items as the API gives them.
func salesOrderItems(items []gen.SalesOrderItem) []ui.SalesOrderItem {
	out := make([]ui.SalesOrderItem, 0, len(items))
	for _, it := range items {
		v := ui.SalesOrderItem{No: it.ItemNo, Key: it.ItemKey.Or(""), Description: it.Description, Unit: it.Quantity.Unit, Quantity: it.Quantity.Value,
			Delivered: it.DeliveredQuantity.Value, Billed: it.BilledQuantity.Value, Price: moneyOf(it.UnitPrice), PriceUnit: it.PriceUnit,
			Net: moneyOf(it.NetAmount), TaxCode: it.TaxCode.Or(""), Removed: it.RemovedInChange.Set, Rejected: it.RejectedInChange.Set,
			Withdrawn: it.RejectionWithdrawnInChange.Set, ByOrder: it.BillingBasis == "order"}
		if c, ok := it.ConfirmedQuantity.Get(); ok {
			v.Confirmed = c.Value
		}
		out = append(out, v)
	}
	return out
}

// salesOrderCancelled is who cancelled the order, when and why; nil for
// an order not cancelled.
func salesOrderCancelled(o gen.SalesOrder) *ui.SalesOrderCancelled {
	if o.Status != "cancelled" {
		return nil
	}
	return &ui.SalesOrderCancelled{By: o.CancelledByName.Or(""), Reason: o.CancellationReason.Or(""), At: instantOf(o.CancelledAt)}
}

// salesOrderReleased is who released the order's credit block, and when;
// nil for an order whose block is not released.
func salesOrderReleased(o gen.SalesOrder) *ui.SalesOrderReleased {
	if o.CreditBlock != "released" {
		return nil
	}
	return &ui.SalesOrderReleased{By: o.CreditReleasedByName.Or(""), At: instantOf(o.CreditReleasedAt)}
}

// salesOrderDeliveries reads a page of the order's deliveries
// (listSalesDeliveries), the latest first, and the next page's address;
// a refusal is shown in their place. ok is false when the answer is
// already written.
func (s *Server) salesOrderDeliveries(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, q url.Values) (
	[]ui.SalesOrderDelivery, string, *ui.Refusal, bool) {
	params := gen.ListSalesDeliveriesParams{ID: id, PageSize: gen.NewOptInt32(salesOrderCardSize), OrderBy: gen.NewOptString("delivery_date desc")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	res, err := s.API.ListSalesDeliveries(r.Context(), params)
	page, ok := res.(*gen.SalesDeliveryPage)
	if !ok {
		refused, ok := s.inPlace(w, r, p, m, i18n.SalesOrderProblems, "listSalesDeliveries", res, err, i18n.SalesOrderDeliveriesRefused, "deliveries-refusal")
		return nil, "", refused, ok
	}
	out := make([]ui.SalesOrderDelivery, 0, len(page.Items))
	for _, d := range page.Items {
		v := salesOrderDelivery(d, m)
		for _, it := range d.Items {
			v.Items = append(v.Items, ui.SalesOrderDeliveryItem{No: it.ItemNo, Description: it.Description, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit})
		}
		out = append(out, v)
	}
	more := nextList(func(v url.Values) string { return salesOrderPath(id) + "?" + v.Encode() }, without(q, "done"), page.NextPageToken)
	return out, more, nil, true
}

// salesOrderDelivery is a delivery as its row shows it: a goods issue's
// outbound delivery and material documents, each linked to its page for a
// person who may read it.
func salesOrderDelivery(d gen.SalesDelivery, m me) ui.SalesOrderDelivery {
	v := ui.SalesOrderDelivery{No: d.DeliveryNo, Outbound: d.OutboundDeliveryNumber.Or(""), Document: d.MaterialDocumentNumber.Or(""),
		ReversalDocument: d.ReversalMaterialDocumentNumber.Or(""), Date: d.DeliveryDate}
	if rd, ok := d.ReversalDate.Get(); ok {
		v.Reversed = &rd
	}
	if id, ok := d.OutboundDeliveryID.Get(); ok && m.may(permReadShipping) {
		v.OutboundPath = ui.OutboundDeliveryPath(id.String())
	}
	if !m.may(permReadStock) {
		return v
	}
	if id, ok := d.MaterialDocumentID.Get(); ok {
		v.DocumentPath = ui.MovementPath(id.String())
	}
	if id, ok := d.ReversalMaterialDocumentID.Get(); ok {
		v.ReversalDocumentPath = ui.MovementPath(id.String())
	}
	return v
}

// salesOrderBilling reads the order's latest billing documents
// (listBillingDocuments), each linked to its page, and, when there are
// more, the billing documents' list of the order; a refusal is shown in
// their place.
func (s *Server) salesOrderBilling(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) ([]ui.SalesOrderBilling, string, *ui.Refusal, bool) {
	res, err := s.API.ListBillingDocuments(r.Context(), gen.ListBillingDocumentsParams{SalesOrderID: gen.NewOptUUID(id),
		PageSize: gen.NewOptInt32(salesOrderCardSize), OrderBy: gen.NewOptString("billing_date desc")})
	page, ok := res.(*gen.BillingDocumentPage)
	if !ok {
		refused, ok := s.inPlace(w, r, p, m, i18n.SalesOrderProblems, "listBillingDocuments", res, err, i18n.SalesOrderBillingRefused, "billing-refusal")
		return nil, "", refused, ok
	}
	more := ""
	if page.NextPageToken.Set {
		more = ui.BillingFor(url.Values{ui.BillingOrder: {id.String()}})
	}
	out := make([]ui.SalesOrderBilling, 0, len(page.Items))
	for _, b := range page.Items {
		out = append(out, ui.SalesOrderBilling{Path: ui.BillingDocumentPath(b.ID.String()), Number: b.DocumentNumber, Date: b.BillingDate,
			Net: moneyOf(b.NetAmount), Status: labelOf(salesBillingStatuses, b.Status), Invoice: b.CustomerInvoiceNumber.Or("")})
	}
	return out, more, nil, true
}

// salesOrderExposure reads the credit exposure of the order's payer in
// the order's company (getCreditExposure): the party whose credit limit
// the API checks the order against, the customer itself unless the order
// names another (V251). With the way to the payer's credit limit for a
// person who may set it; a refusal is shown in its place.
func (s *Server) salesOrderExposure(w http.ResponseWriter, r *http.Request, p *person, m me, o gen.SalesOrder) (*ui.SalesOrderExposure, *ui.Refusal, bool) {
	res, err := s.API.GetCreditExposure(r.Context(), gen.GetCreditExposureParams{LegalEntityID: o.LegalEntityID, CustomerID: o.Payer.PartnerID})
	e, ok := res.(*gen.CreditExposure)
	if !ok {
		refused, ok := s.inPlace(w, r, p, m, i18n.SalesOrderProblems, "getCreditExposure", res, err, i18n.SalesOrderExposureRefused, "exposure-refusal")
		return nil, refused, ok
	}
	out := &ui.SalesOrderExposure{Currency: e.Currency, OpenItems: moneyOf(e.OpenItems), OpenOrders: moneyOf(e.OpenOrders), Exposure: moneyOf(e.Exposure),
		Limit: optionalMoneyOf(e.Limit), Available: optionalMoneyOf(e.Available), HasLimit: e.HasLimit, Within: e.IsWithinLimit,
		OpenItemCount: e.OpenItemCount, OpenOrderCount: e.OpenOrderCount, Payer: orderParty(o.Payer)}
	if m.may(permWriteCredit) {
		out.LimitPath = ui.CustomerCreditLimitPath(o.Payer.PartnerID.String())
	}
	return out, nil, true
}

// salesOrderChanges is a page of an order's changes (listSalesOrderChanges),
// the latest first, each with who made it by name.
func (s *Server) salesOrderChanges(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	o, _, ok := s.readSalesOrder(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	cp := ui.SalesOrderChangesPage{Header: salesOrderHeader(o, m, ui.SalesOrderChanges)}
	params := gen.ListSalesOrderChangesParams{ID: id, PageSize: gen.NewOptInt32(salesOrderChangesSize), OrderBy: gen.NewOptString("change_no desc")}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	res, err := s.API.ListSalesOrderChanges(r.Context(), params)
	page, ok := res.(*gen.SalesOrderChangePage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listSalesOrderChanges", res, err)
		if !show {
			return
		}
		cp.Refusal, status = explainIn(i18n.SalesOrderProblems, i18n.SalesOrderChangesRefused, prob, m), int(prob.Status)
	} else {
		cp.Changes = s.salesOrderChangeList(r, p, page.Items)
		cp.More = nextList(func(v url.Values) string { return ui.SalesOrderChangesPath(id.String()) + "?" + v.Encode() }, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.SalesOrderChangesScreen(s.page(i18n.SalesOrderTitle, ui.SalesOrdersPath, p, m), cp))
}

// salesOrderChangeList are the changes as their page shows them, who made
// each by name (listPrincipalNames).
func (s *Server) salesOrderChangeList(r *http.Request, p *person, items []gen.SalesOrderChange) []ui.SalesOrderChange {
	ids := make([]uuid.UUID, 0, len(items))
	for _, c := range items {
		ids = append(ids, c.CreatedBy)
	}
	names := s.names(r.Context(), p, ids)
	out := make([]ui.SalesOrderChange, 0, len(items))
	for _, c := range items {
		v := ui.SalesOrderChange{No: c.ChangeNo, Version: c.Version, At: c.CreatedAt, By: names[c.CreatedBy], Reason: c.Reason.Or(""),
			NetBefore: moneyOf(c.NetAmountBefore), NetAfter: moneyOf(c.NetAmountAfter), TermBefore: c.PaymentTermCodeBefore.Or(""),
			TermAfter: c.PaymentTermCodeAfter.Or(""), CreditBefore: labelOf(salesCreditBlocks, c.CreditBlockBefore),
			CreditAfter: labelOf(salesCreditBlocks, c.CreditBlockAfter)}
		if d, ok := c.RequestedDeliveryDateBefore.Get(); ok {
			v.DateBefore = &d
		}
		if d, ok := c.RequestedDeliveryDateAfter.Get(); ok {
			v.DateAfter = &d
		}
		for _, it := range c.Items {
			v.Items = append(v.Items, ui.SalesOrderChangeItem{No: it.ItemNo, Change: labelOf(salesItemChanges, it.Change), QuantityBefore: it.QuantityBefore.Value,
				QuantityAfter: it.QuantityAfter.Value, Unit: it.QuantityAfter.Unit, NetBefore: moneyOf(it.NetAmountBefore), NetAfter: moneyOf(it.NetAmountAfter),
				Reason: it.RejectionReason.Or("")})
		}
		out = append(out, v)
	}
	return out
}
