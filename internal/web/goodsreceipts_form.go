package web

import (
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forms that post a goods receipt against a purchase order and a
// return to its supplier (postGoodsReceipt, movement types 101 and 122;
// batch 118). The order's page leads to both. The form lists the order's
// items with what the order says is ordered, received and open
// (getPurchaseOrder's own figures: the workspace parses no quantity as a
// number and subtracts none), takes a quantity for each item received or
// returned, and sends those with the document's dates under the form's
// own idempotency key. An item goes into the storage location its order
// item names: the API takes none on a receipt. Every rule is the API's:
// tolerances, what a batch-managed or serial-managed material needs,
// what may go back. Refused, the form says why by the problem's code and
// keeps what was typed.

// The API's limits of a receipt's reference and a return's reason
// (GoodsReceiptCreate), said beside the field rather than by a general
// refusal.
const (
	maxGoodsReference = 40
	maxGoodsReason    = 200
)

// movementReturn is the movement type of a return to the supplier.
const movementReturn = "122"

// goodsSent is what a form sent: whether it returns goods, the order its
// address names, the document's fields as typed and what is wrong with
// them, and the form's values, which hold each item's fields by its
// number. fresh is a form not sent yet: dated its company's today, a
// receipt's quantities the order's open ones.
type goodsSent struct {
	returning                           bool
	order                               string
	docDate, posting, reference, reason string
	docDateErr, postingErr              i18n.Key
	referenceErr, reasonErr, itemsErr   i18n.Key
	form                                map[string][]string
	fresh                               bool
}

// title is the form's title.
func (t *goodsSent) title() i18n.Key {
	if t.returning {
		return i18n.GRReturnTitle
	}
	return i18n.GRNewTitle
}

// typed is an item's field as the form sent it.
func (t *goodsSent) typed(prefix string, item int32) string {
	if v := t.form[ui.GRField(prefix, item)]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// newGoodsReceipt is the receipt's form for the order its address names;
// newGoodsReturn the return's.
func (s *Server) newGoodsReceipt(w http.ResponseWriter, r *http.Request, p *person) {
	s.newGoodsForm(w, r, p, false)
}

func (s *Server) newGoodsReturn(w http.ResponseWriter, r *http.Request, p *person) {
	s.newGoodsForm(w, r, p, true)
}

func (s *Server) newGoodsForm(w http.ResponseWriter, r *http.Request, p *person, returning bool) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := &goodsSent{returning: returning, order: r.URL.Query().Get(ui.GoodsReceiptOrder), fresh: true}
	po, ok := s.goodsOrder(w, r, p, m, t)
	if !ok {
		return
	}
	t.posting = s.today(r.Context(), m, po.LegalEntityID.String())
	t.docDate = t.posting
	s.showGoodsForm(w, r, p, m, http.StatusOK, t, po, nil)
}

// goodsOrder reads the order the form is for, with its supplier named.
// ok is false when the answer is already written: a person who may not
// post goods movements gets no form and nothing is read for them (403);
// an address that names no order is said (400); an order the API refuses
// is not found or refused on a page of its own.
func (s *Server) goodsOrder(w http.ResponseWriter, r *http.Request, p *person, m me, t *goodsSent) (*gen.PurchaseOrder, bool) {
	shell := s.page(t.title(), ui.GoodsReceiptsPath, p, m)
	if !m.may(permPostReceipts) {
		s.render(w, r, http.StatusForbidden, ui.NewGoodsReceipt(shell, ui.GRForm{Return: t.returning, Barred: true}))
		return nil, false
	}
	id, err := uuid.Parse(t.order)
	if err != nil {
		s.render(w, r, http.StatusBadRequest, ui.NewGoodsReceipt(shell, ui.GRForm{Return: t.returning, NoOrder: true}))
		return nil, false
	}
	res, err := s.API.GetPurchaseOrder(r.Context(), gen.GetPurchaseOrderParams{ID: id, Expand: []string{"supplier"}})
	got, ok := res.(*gen.GetPurchaseOrderOKHeaders)
	if !ok {
		s.goodsRefused(w, r, p, m, "getPurchaseOrder", res, err, t.title(), i18n.GROrderRefusedTitle)
		return nil, false
	}
	return &got.Response, true
}

// showGoodsForm renders the form with status: the order's items with
// what was typed, a fresh idempotency key, and the API's refusal of what
// was sent.
func (s *Server) showGoodsForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t *goodsSent, po *gen.PurchaseOrder, refused *ui.Refusal) {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := ui.GRForm{Return: t.returning, OrderID: po.ID.String(), OrderNumber: po.DocumentNumber, Order: ui.PurchaseOrderPath(po.ID.String()),
		CSRF: p.CSRF, Key: uuid.NewString(), DocDate: t.docDate, Posting: t.posting, Reference: t.reference, Reason: t.reason,
		DocDateError: t.docDateErr, PostingError: t.postingErr, ReferenceError: t.referenceErr, ReasonError: t.reasonErr, ItemsError: t.itemsErr,
		Refusal: refused}
	if sup, ok := po.Expanded.Value.Supplier.Get(); ok {
		f.Supplier = sup.Name + " (" + sup.Number + ")"
	}
	for _, it := range po.Items {
		row, _, _ := t.item(loc, po.ID, it)
		f.Items = append(f.Items, row)
	}
	s.render(w, r, status, ui.NewGoodsReceipt(s.page(t.title(), ui.GoodsReceiptsPath, p, m), f))
}

// orderItemRow is an order item as the form shows it: what the order
// says of it, as the API computed it.
func orderItemRow(it gen.PurchaseOrderItem) ui.GRFormItem {
	row := ui.GRFormItem{No: it.ItemNo.Or(0), Description: it.Description, Unit: it.Quantity.Unit,
		Ordered: ui.GRQuantity{Value: it.Quantity.Value, Unit: it.Quantity.Unit}, Completed: it.DeliveryCompleted.Or(false), Stock: it.StorageLocationID.Set,
		Location: strings.TrimSpace(it.StorageLocationCode.Or("") + " " + it.StorageLocationName.Or(""))}
	if q, ok := it.ReceivedQuantity.Get(); ok {
		row.Received = &ui.GRQuantity{Value: q.Value, Unit: q.Unit}
	}
	if q, ok := it.OpenQuantity.Get(); ok {
		row.Open = &ui.GRQuantity{Value: q.Value, Unit: q.Unit}
	}
	return row
}

// item is an order item in the form and, when a quantity was typed for
// it, the item the API is sent (send). A fresh receipt offers the open
// quantity the order gives for an item not yet delivered completely; a
// fresh return offers none. valid is false when what was typed cannot be
// sent, said on the row: a quantity that is no positive number in the
// person's locale, a batch's date that is no date.
func (t *goodsSent) item(loc i18n.Locale, order uuid.UUID, it gen.PurchaseOrderItem) (row ui.GRFormItem, send *gen.GoodsReceiptItemInput, valid bool) {
	row = orderItemRow(it)
	if t.fresh {
		if !t.returning && row.Open != nil && !row.Completed {
			row.Quantity = loc.AmountInput(row.Open.Value)
		}
		return row, nil, true
	}
	row.Quantity = t.typed(ui.FieldGRQuantity, row.No)
	if row.Stock {
		row.StockType, row.Batch, row.Serials = t.typed(ui.FieldGRStockType, row.No), t.typed(ui.FieldGRBatch, row.No), t.typed(ui.FieldGRSerials, row.No)
		row.Made, row.Expires = t.typed(ui.FieldGRMade, row.No), t.typed(ui.FieldGRExpires, row.No)
	}
	if row.Quantity == "" {
		return row, nil, true // left empty: not received, whatever else was typed for it
	}
	q, ok := loc.Quantity(row.Quantity)
	if !ok || strings.HasPrefix(q, "-") {
		row.QuantityError = i18n.GRQuantityInvalid
		return row, nil, false
	}
	in := gen.GoodsReceiptItemInput{PurchaseOrderID: order, PoItemNo: row.No, Quantity: gen.Quantity{Value: q, Unit: row.Unit}}
	if row.Stock && !t.stockFields(&row, &in) {
		return row, nil, false
	}
	return row, &in, true
}

// stockFields puts what was typed for a stock item into the item sent:
// its batch by number, its serial numbers apart at spaces, commas and
// line ends, and on a receipt the stock type and a new batch's dates (a
// return names neither: the API refuses them). ok is false when a date
// is none, said on the row.
func (t *goodsSent) stockFields(row *ui.GRFormItem, in *gen.GoodsReceiptItemInput) bool {
	if serials := strings.FieldsFunc(row.Serials, func(c rune) bool { return c == ',' || unicode.IsSpace(c) }); len(serials) > 0 {
		in.SerialNumbers = serials
	}
	batch := gen.GoodsReceiptBatch{Number: row.Batch}
	if !t.returning {
		if row.StockType != "" {
			in.StockType = gen.NewOptString(row.StockType)
		}
		if batch.ManufactureDate, row.MadeError = dateParam(row.Made); row.MadeError != "" {
			row.MadeError = i18n.GRDateInvalid
		}
		if batch.ExpiryDate, row.ExpiresError = dateParam(row.Expires); row.ExpiresError != "" {
			row.ExpiresError = i18n.GRDateInvalid
		}
	}
	if row.Batch != "" || batch.ManufactureDate.Set || batch.ExpiryDate.Set {
		in.Batch = gen.NewOptGoodsReceiptBatch(batch)
	}
	return row.MadeError == "" && row.ExpiresError == ""
}

// check checks what was sent before the API is called, so it stays on
// the form: both dates, the reference's and the reason's lengths, a
// return's reason, and a quantity for at least one item. body is nil
// when anything is wrong.
func (t *goodsSent) check(loc i18n.Locale, po *gen.PurchaseOrder) *gen.GoodsReceiptCreate {
	body := gen.GoodsReceiptCreate{LegalEntityID: po.LegalEntityID}
	if body.PostingDate, t.postingErr = requiredDate(t.posting); t.postingErr != "" {
		t.postingErr = i18n.GRDateInvalid
	}
	if body.DocumentDate, t.docDateErr = requiredDate(t.docDate); t.docDateErr != "" {
		t.docDateErr = i18n.GRDateInvalid
	}
	if utf8.RuneCountInString(t.reference) > maxGoodsReference {
		t.referenceErr = i18n.GRReferenceLong
	} else if t.reference != "" {
		body.Reference = gen.NewOptString(t.reference)
	}
	if t.returning {
		reason := strings.TrimSpace(t.reason)
		body.MovementType, body.Reason = gen.NewOptString(movementReturn), gen.NewOptString(reason)
		switch {
		case reason == "":
			t.reasonErr = i18n.GRReasonNeeded
		case utf8.RuneCountInString(reason) > maxGoodsReason:
			t.reasonErr = i18n.GRReasonLong
		}
	}
	valid := t.postingErr == "" && t.docDateErr == "" && t.referenceErr == "" && t.reasonErr == ""
	for _, it := range po.Items {
		_, in, ok := t.item(loc, po.ID, it)
		valid = valid && ok
		if in != nil {
			body.Items = append(body.Items, *in)
		}
	}
	if valid && len(body.Items) == 0 {
		t.itemsErr = i18n.GRItemsNeeded
	}
	if !valid || t.itemsErr != "" {
		return nil
	}
	return &body
}

// postGoodsReceipt posts the receipt the form holds; postGoodsReturn the
// return.
func (s *Server) postGoodsReceipt(w http.ResponseWriter, r *http.Request, p *person) {
	s.postGoodsForm(w, r, p, false)
}

func (s *Server) postGoodsReturn(w http.ResponseWriter, r *http.Request, p *person) {
	s.postGoodsForm(w, r, p, true)
}

// postGoodsForm posts the movement (postGoodsReceipt): done, the person
// goes to the movement's page, which says so; refused (beyond the
// tolerance, a batch missing, more than was received), the form says why
// with what was typed kept.
func (s *Server) postGoodsForm(w http.ResponseWriter, r *http.Request, p *person, returning bool) {
	t := &goodsSent{returning: returning, order: r.URL.Query().Get(ui.GoodsReceiptOrder)}
	key, ok := s.formKey(w, r, ui.GoodsReceiptsPath, i18n.GRTitle)
	if !ok {
		return
	}
	f := r.PostForm
	t.form = f
	t.docDate, t.posting = strings.TrimSpace(f.Get(ui.FieldDocDate)), strings.TrimSpace(f.Get(ui.FieldPostingDate))
	// The reason is kept as typed, so the form shown again holds it even
	// when it is spaces alone; check sends it trimmed.
	t.reference, t.reason = strings.TrimSpace(f.Get(ui.FieldReference)), f.Get(ui.FieldGRReason)
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	po, ok := s.goodsOrder(w, r, p, m, t)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	body := t.check(loc, po)
	if body == nil {
		s.showGoodsForm(w, r, p, m, http.StatusUnprocessableEntity, t, po, nil)
		return
	}
	res, err := s.API.PostGoodsReceipt(r.Context(), body, gen.PostGoodsReceiptParams{IdempotencyKey: key})
	if got, ok := res.(*gen.GoodsReceiptHeaders); ok {
		done := "posted"
		if returning {
			done = "returned"
		}
		http.Redirect(w, r, goodsReceiptPath(got.Response.ID)+"?done="+done, http.StatusSeeOther)
		return
	}
	refusedTitle := i18n.GRPostRefusedTitle
	if returning {
		refusedTitle = i18n.GRReturnRefusedTitle
	}
	if prob, show := s.refusal(w, r, p, "postGoodsReceipt", res, err); show {
		s.showGoodsForm(w, r, p, m, int(prob.Status), t, po, explainIn(goodsProblems, refusedTitle, prob, m))
	}
}
