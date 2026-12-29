package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A returns order's page and its actions (ADR-0067, As built T85a,
// T85b; V432, V433): a draft is confirmed; a confirmed one receives what
// came back, each item of a stocked material into a storage location,
// with its batch and serial numbers and, optionally, the delivery it
// returns, whose goods issue's cost it goes back at; a standing receipt
// is reversed. The confirmation and a reversal send the order's ETag as
// If-Match, a receipt only its own idempotency key (the API locks the
// order); done, the page says so; refused, it is read again and rendered
// with the refusal and what was typed.

// returnsDone is the notice of what was just done to a returns order.
var returnsDone = map[string]i18n.Key{"created": i18n.ReturnsDoneCreated, "confirmed": i18n.ReturnsDoneConfirmed,
	"received": i18n.ReturnsDoneReceived, "reversed": i18n.ReturnsDoneReversed}

// receiveTyped is what the person typed in the receipt's form, by the
// item's number, with the serial numbers each item names, a field a
// number, and what is wrong with it.
type receiveTyped struct {
	date, key                       string
	dateErr, linesErr               i18n.Key
	quantity, location, batch, sent map[int32]string
	serials                         map[int32][]ui.Picked
	errs                            map[int32]i18n.Key
	unlisted                        bool // a serial number is no entry of its list: said on its line
}

// wrong reports whether anything of the form is wrong, so that nothing
// is sent.
func (t *receiveTyped) wrong() bool {
	return t.dateErr != "" || t.linesErr != "" || len(t.errs) > 0 || t.unlisted
}

// asSent is the form as it was sent with nothing said of it yet, under
// its key: drawn again for more serial numbers, nothing was sent.
func (t *receiveTyped) asSent(key string) *receiveTyped {
	t.key, t.dateErr, t.linesErr, t.errs = key, "", "", map[int32]i18n.Key{}
	return t
}

// returnsOrder is a returns order's page.
func (s *Server) returnsOrder(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showReturnsOrder(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showReturnsOrder reads the order (getReturnsOrder) and its receipts and
// renders its page with status: its forms fresh (its current ETag, new
// idempotency keys), the receipt's holding what was typed, and the API's
// refusal.
func (s *Server) showReturnsOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t *receiveTyped,
	refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetReturnsOrder(ctx, gen.GetReturnsOrderParams{ID: id})
	got, ok := res.(*gen.GetReturnsOrderOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getReturnsOrder", res, err, ui.ReturnsPath, i18n.ReturnsDocTitle, i18n.ReturnsDocRefused, i18n.ReturnsBack)
		return
	}
	o, tag := got.Response, got.ETag.Or(etag.Format(got.Response.Version))
	rp := returnsPage(o, m)
	rp.Done, rp.Refusal = returnsDone[r.URL.Query().Get("done")], refused
	receipts, ok := s.returnReceipts(w, r, p, m, o.ID, &rp)
	if !ok {
		return
	}
	if o.Status == "draft" && m.may(permConfirmSalesReturns) {
		rp.Confirm = &ui.ReturnsAction{Action: returnsOrderPath(o.ID) + "/" + ui.ReturnsConfirm, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if o.Status == "confirmed" && m.may(permReceiveSalesReturns) {
		for _, rc := range receipts {
			if !rc.ReversalDate.Set {
				rp.Reverse = append(rp.Reverse, ui.ReturnsAction{Action: ui.ReturnsReceiptPath(o.ID.String(), rc.ID.String()), CSRF: p.CSRF, ETag: tag,
					Key: uuid.NewString(), Receipt: rc.ReceiptNo})
			}
		}
		rp.Receive = s.returnsReceiveForm(r, o, m, p, t)
	}
	s.render(w, r, status, ui.ReturnsOrder(s.page(i18n.ReturnsDocTitle, ui.ReturnsPath, p, m), rp))
}

// returnsPage is an order as its page shows it: what the API says of it
// and the pages it leads to.
func returnsPage(o gen.ReturnsOrder, m me) ui.ReturnsPage {
	rp := ui.ReturnsPage{ID: o.ID.String(), Number: o.DocumentNumber, Company: codeName(o.CompanyCode, o.CompanyName),
		Customer: codeName(o.CustomerNumber, o.CustomerName), BillingDoc: o.BillingDocumentNumber, Order: o.SalesOrderNumber, Date: o.ReturnsDate,
		Reason: labelOf(ui.ReturnReasonKeys, o.Reason), ReasonText: o.ReasonText.Or(""), Status: labelOf(returnsStatuses, o.Status),
		Links: ui.ReturnsLinks{Audit: auditLink(m, o.ID)}}
	for _, it := range o.Items {
		rp.Items = append(rp.Items, ui.ReturnsItem{No: it.ItemNo, BillingItem: it.BillingItemNo, OrderItem: it.OrderItemNo, Key: it.ItemKey.Or(""),
			Description: it.Description, Unit: it.Quantity.Unit, Billed: it.BilledQuantity.Value, Returned: it.Quantity.Value,
			Received: it.ReceivedQuantity.Value, Pending: it.OpenQuantity.Value})
	}
	if m.may(permReadBilling) {
		rp.Links.BillingDoc = billingDocumentPath(o.BillingDocumentID)
	}
	if m.may(permReadSalesOrders) {
		rp.Links.Order = ui.SalesOrderPath(o.SalesOrderID.String())
	}
	if m.may(permReadSuppliers) {
		rp.Links.Customer = ui.CustomerPath(o.CustomerID.String())
	}
	if m.may(permReadMemoRequests) {
		rp.Links.Credits = ui.MemoRequestsFor(url.Values{ui.MemoRequestsReturns: {o.ID.String()}})
	}
	if o.Status == "confirmed" && m.may(permWriteMemoRequests) {
		rp.Links.NewCredit = ui.NewMemoRequestsFor(o.BillingDocumentID.String(), o.ID.String())
	}
	return rp
}

// returnReceipts reads the order's receipts (listReturnReceipts, the
// first page of returnsPageSize, in the order they were confirmed) into
// the page, an item a row; a refusal is said in their place. ok is false
// when the answer is already written.
func (s *Server) returnReceipts(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, rp *ui.ReturnsPage) ([]gen.ReturnReceipt, bool) {
	res, err := s.API.ListReturnReceipts(r.Context(), gen.ListReturnReceiptsParams{ID: id, PageSize: gen.NewOptInt32(returnsPageSize)})
	page, ok := res.(*gen.ReturnReceiptPage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listReturnReceipts", res, err)
		rp.ReceiptsRefusal = explainIn(i18n.ReturnsProblems, i18n.ReturnsReceiptsRefused, prob, m)
		return nil, show
	}
	for _, rc := range page.Items {
		for _, it := range rc.Items {
			row := ui.ReturnsReceiptRow{Receipt: rc.ReceiptNo, Date: rc.ReceiptDate, Item: it.ItemNo, Key: it.ItemKey.Or(""), Description: it.Description,
				Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Delivery: it.DeliveryNo.Or(0), Document: rc.MaterialDocumentNumber.Or(""),
				Reversal: rc.ReversalMaterialDocumentNumber.Or("")}
			if c, ok := it.Cost.Get(); ok {
				row.Cost = &ui.Money{Amount: c.Amount, Currency: c.Currency}
			}
			if day, ok := rc.ReversalDate.Get(); ok {
				row.Reversed = &day
			}
			if m.may(permReadStock) {
				row.DocumentPath, row.ReversalPath = materialDocPath(rc.MaterialDocumentID), materialDocPath(rc.ReversalMaterialDocumentID)
			}
			rp.Receipts = append(rp.Receipts, row)
		}
	}
	return page.Items, true
}

// materialDocPath is a material document's page, "" for none.
func materialDocPath(id gen.OptUUID) string {
	if v, ok := id.Get(); ok {
		return ui.MovementPath(v.String())
	}
	return ""
}

// returnsReceiveForm is the receipt's form, fresh or holding what was
// typed, for an order with items still expected: a line for each, the
// storage locations to choose from and the sales order's deliveries of
// the line's order item by an outbound delivery's goods issue, not
// reversed, that it may name.
func (s *Server) returnsReceiveForm(r *http.Request, o gen.ReturnsOrder, m me, p *person, t *receiveTyped) *ui.ReturnsReceiveForm {
	ctx := r.Context()
	if t == nil {
		t = &receiveTyped{}
	}
	f := &ui.ReturnsReceiveForm{Action: returnsOrderPath(o.ID) + "/" + ui.ReturnsReceipts, CSRF: p.CSRF, Key: keptOrNew(t.key), Date: t.date,
		DateError: t.dateErr, LinesError: t.linesErr, Batches: s.lookupOf(m, ui.LookupBatch), Serials: s.serialPicks(r, m, o.LegalEntityID)}
	if t.date == "" {
		f.Date = s.today(ctx, m, o.LegalEntityID.String())
	}
	var deliveries []gen.SalesDelivery
	for _, it := range o.Items {
		if strings.Trim(it.OpenQuantity.Value, "0.") == "" {
			continue
		}
		if f.Lines == nil {
			deliveries = s.orderDeliveries(ctx, m, o.SalesOrderID)
			locations := s.storageLocationsOf(ctx, m)
			f.Locations, f.WithoutLocations = unitOptionsOf(locations), locations == nil
		}
		f.Lines = append(f.Lines, ui.ReturnsReceiveLine{No: it.ItemNo, Description: it.Description, Unit: it.Quantity.Unit, Open: it.OpenQuantity.Value,
			Quantity: t.quantity[it.ItemNo], Location: t.location[it.ItemNo], Batch: t.batch[it.ItemNo], Serials: t.serials[it.ItemNo],
			Sent: t.sent[it.ItemNo], Deliveries: deliveryOptions(deliveries, it.OrderItemNo), Error: t.errs[it.ItemNo]})
	}
	if f.Lines == nil {
		return nil
	}
	return f
}

// unitOptionsOf are org units to choose by code and name.
func unitOptionsOf(units []gen.OrgUnit) []ui.Option { return unitOptions(units, "") }

// orderDeliveries are the first page of the sales order's deliveries
// (listSalesDeliveries) for a person who may read orders; none when they
// cannot be read (a line then names no delivery, as before V433).
func (s *Server) orderDeliveries(ctx context.Context, m me, order uuid.UUID) []gen.SalesDelivery {
	if !m.may(permReadSalesOrders) {
		return nil
	}
	res, err := s.API.ListSalesDeliveries(ctx, gen.ListSalesDeliveriesParams{ID: order, PageSize: gen.NewOptInt32(salesOrderPageSize)})
	page, ok := res.(*gen.SalesDeliveryPage)
	if !ok {
		s.lookupUnread(ctx, "listSalesDeliveries", res, err)
		return nil
	}
	return page.Items
}

// deliveryOptions are the deliveries an item of the order item may name:
// those of a goods issue (a material document), not reversed, that
// delivered the order item.
func deliveryOptions(deliveries []gen.SalesDelivery, orderItem int32) []ui.Option {
	var out []ui.Option
	for _, d := range deliveries {
		if !d.MaterialDocumentID.Set || d.ReversalDate.Set {
			continue
		}
		for _, it := range d.Items {
			if it.ItemNo == orderItem {
				text := fmt.Sprintf("%d · %s · %s %s", d.DeliveryNo, d.DeliveryDate.Format("2006-01-02"), it.Quantity.Value, it.Quantity.Unit)
				out = append(out, ui.Option{Value: d.ID.String(), Text: text})
				break
			}
		}
	}
	return out
}

// returnsConfirm confirms the draft (confirmReturnsOrder).
func (s *Server) returnsConfirm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, returnsOrderPath(id), i18n.ReturnsDocBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ConfirmReturnsOrder(r.Context(), gen.ConfirmReturnsOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ConfirmReturnsOrderOKHeaders); ok {
		http.Redirect(w, r, returnsOrderPath(id)+"?done=confirmed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "confirmReturnsOrder", res, err); show {
		s.showReturnsOrder(w, r, p, m, id, int(prob.Status), nil, explainIn(i18n.ReturnsProblems, i18n.ReturnsActionRefused, prob, m))
	}
}

// returnsReverse reverses a receipt (reverseReturnReceipt) at the order's
// ETag.
func (s *Server) returnsReverse(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	receipt, rerr := uuid.Parse(r.PathValue("receipt"))
	if err != nil || rerr != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, returnsOrderPath(id), i18n.ReturnsDocBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.ReverseReturnReceipt(r.Context(), gen.ReverseReturnReceiptParams{ID: id, ReceiptID: receipt, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ReverseReturnReceiptOKHeaders); ok {
		http.Redirect(w, r, returnsOrderPath(id)+"?done=reversed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reverseReturnReceipt", res, err); show {
		s.showReturnsOrder(w, r, p, m, id, int(prob.Status), nil, explainIn(i18n.ReturnsProblems, i18n.ReturnsActionRefused, prob, m))
	}
}

// returnsReceive confirms what came back (confirmReturnReceipt): done,
// the order's page says so; refused, it is rendered again with the
// refusal, the lines it names marked, and what was typed. Sent by the
// button for more serial numbers, the page is drawn again as sent and
// nothing is confirmed.
func (s *Server) returnsReceive(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, returnsOrderPath(id), i18n.ReturnsDocBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, body, sent := receiptOf(r)
	if askedMore(r) {
		s.showReturnsOrder(w, r, p, m, id, http.StatusOK, t.asSent(key), nil)
		return
	}
	s.returnsPicksListed(r.Context(), m, uuidOr(r.PostForm.Get(ui.FieldCompany)), t, body)
	if t.wrong() {
		t.key = key // nothing was sent under it
		s.showReturnsOrder(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.ConfirmReturnReceipt(r.Context(), body, gen.ConfirmReturnReceiptParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.ReturnReceiptHeaders); ok {
		http.Redirect(w, r, returnsOrderPath(id)+"?done=received", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "confirmReturnReceipt", res, err)
	if !show {
		return
	}
	for i, fields := range refusedFields(prob, "items", len(sent)) {
		t.errs[sent[i]] = i18n.ReturnsLineRefused
		if k, ok := i18n.ReturnsProblems[fields[0].reason]; ok {
			t.errs[sent[i]] = k
		}
	}
	s.showReturnsOrder(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ReturnsProblems, i18n.ReturnsReceiveRefused, prob, m))
}

// returnsPicksListed holds each batch and each serial number the
// receipt's lines name to the picker's rule (pickedCode, ADR-0087), each
// number read once: a batch that is no entry of the batch numbers' list
// is said on its line, a serial number that is none of the serial
// numbers' of the company the form was drawn for on its own, and
// nothing is sent. A person who may not read a list sends its numbers
// as typed, which the API judges.
func (s *Server) returnsPicksListed(ctx context.Context, m me, company uuid.UUID, t *receiveTyped, body *gen.ReturnReceiptCreate) {
	left, why := maxCodeLookups, map[string]i18n.Key{}
	serial := s.pickedOnce(ctx, m, ui.LookupSerialNumber, company, &left)
	for _, it := range body.Items {
		t.unlisted = !serialsListed(t.serials[it.ItemNo], serial) || t.unlisted
		batch, named := it.BatchNumber.Get()
		if !named {
			continue
		}
		if _, read := why[batch]; !read {
			why[batch] = s.pickedCode(ctx, m, ui.LookupBatch, uuid.Nil, batch, false)
		}
		if why[batch] != "" {
			t.errs[it.ItemNo] = why[batch]
		}
	}
}

// receiptOf is the receipt the form sent: its date and the lines with a
// quantity, each with what else it names, checked before the API is
// called; sent are the item numbers of the body's items, in its order.
func receiptOf(r *http.Request) (*receiveTyped, *gen.ReturnReceiptCreate, []int32) {
	t := &receiveTyped{date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate)), quantity: map[int32]string{}, location: map[int32]string{},
		batch: map[int32]string{}, serials: map[int32][]ui.Picked{}, sent: map[int32]string{}, errs: map[int32]i18n.Key{}}
	body := &gen.ReturnReceiptCreate{}
	body.ReceiptDate, t.dateErr = requiredDate(t.date)
	f := r.PostForm
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	items, units := f[ui.FieldRetItem], f[ui.FieldRetUnit]
	var sent []int32
	for i, v := range items {
		no, err := strconv.ParseInt(v, 10, 32)
		if err != nil || i >= len(units) || i >= len(f[ui.FieldRetQuantity]) || i >= len(f[ui.FieldRetLocation]) || i >= len(f[ui.FieldRetBatch]) ||
			i >= len(f[ui.FieldRetDelivery]) {
			// Not the page's form: its lines are rendered from the order.
			t.linesErr = i18n.ReturnsLinesNone
			return t, body, nil
		}
		item, ok := t.line(int32(no), units[i], f, i, loc.Quantity)
		if ok {
			body.Items = append(body.Items, item)
			sent = append(sent, int32(no))
		}
	}
	if len(body.Items) == 0 && len(t.errs) == 0 {
		t.linesErr = i18n.ReturnsLinesNone
	}
	return t, body, sent
}

// line is the i-th line the form sent, kept as typed; ok is false for a
// line left empty or in error.
func (t *receiveTyped) line(no int32, unit string, f url.Values, i int, parse func(string) (string, bool)) (gen.ReturnReceiptItemCreate, bool) {
	q := strings.TrimSpace(f[ui.FieldRetQuantity][i])
	t.quantity[no], t.location[no], t.batch[no] = q, f[ui.FieldRetLocation][i], strings.TrimSpace(f[ui.FieldRetBatch][i])
	t.serials[no], t.sent[no] = serialsSent(f, no), f[ui.FieldRetDelivery][i]
	// The serial numbers are absent for a material without them.
	item := gen.ReturnReceiptItemCreate{ItemNo: no, Quantity: gen.Quantity{Value: q, Unit: unit}, SerialNumbers: serialNumbers(t.serials[no])}
	location, locOK := idParam(t.location[no])
	delivery, delOK := idParam(t.sent[no])
	v, valid := positive(q, parse)
	switch {
	case q == "":
		return item, false
	case !valid:
		t.errs[no] = i18n.ReturnsQuantityInvalid
		return item, false
	case !locOK || !delOK:
		t.errs[no] = i18n.ReturnsLineRefused
		return item, false
	}
	item.Quantity.Value, item.StorageLocationID, item.DeliveryID = v, location, delivery
	if t.batch[no] != "" {
		item.BatchNumber = gen.NewOptString(t.batch[no])
	}
	return item, true
}
