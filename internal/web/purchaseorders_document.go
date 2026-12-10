package web

import (
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An order's page (batch 118, lane orders) reads the order with its
// supplier named, a page of its goods receipts, of its down payment
// requests and of its changes, and its creator's name: with
// getCurrentPrincipal six calls (ADR-0052 §10). A list the person may
// not read is not asked for and not shown. The decisions on it are its
// release, its closing and its cancellation (ADR-0052 §7: the API
// decides each call); each is a real form with the order's ETag as
// If-Match and its own idempotency key.

// The page's lists show poListSize receipts and down payment requests a
// page, each paged by its own token, and the poChangesShown newest
// changes, the rest on the changes' own page (the lane orderchanges').
const (
	poListSize     = 25
	poChangesShown = 10
	poDownPage     = "down_page"
)

// The values of the open enumerations of an order's page the catalog
// names, and the notices of what was just done.
var (
	poValuations   = map[string]i18n.Key{"direct": i18n.POValuationDirect, "gr_ir": i18n.POValuationGRIR}
	poDownStatuses = map[string]i18n.Key{"open": i18n.PODownOpen, "paid": i18n.PODownPaid, "cleared": i18n.PODownCleared,
		"cancelled": i18n.PODownCancelled}
	poEditStatuses = map[string]i18n.Key{"draft": i18n.POEditDraft, "pending_approval": i18n.POEditPending, "applied": i18n.POEditApplied,
		"rejected": i18n.POEditRejected, "cancelled": i18n.POEditCancelled}
	poDone = map[string]i18n.Key{ui.PORelease: i18n.PODoneReleased, poWaits: i18n.PODonePending, ui.POClose: i18n.PODoneClosed,
		ui.POCancel: i18n.PODoneCancelled}
)

// poWaits is what the page says after a release that waits for its
// approval: the API answers the order pending_approval.
const poWaits = "pending"

// poSent is the decision the person sent that was not valid: its verb
// and why its confirmation was refused.
type poSent struct {
	verb       string
	confirmErr i18n.Key
}

// purchaseOrder is an order's page.
func (s *Server) purchaseOrder(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showPurchaseOrder(w, r, p, m, id, http.StatusOK, poSent{}, nil)
}

// readPurchaseOrder reads the order (getPurchaseOrder), its supplier
// named by the read's expansion, and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own.
func (s *Server) readPurchaseOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.PurchaseOrder, string, bool) {
	res, err := s.API.GetPurchaseOrder(r.Context(), gen.GetPurchaseOrderParams{ID: id, Expand: []string{"supplier"}})
	if got, ok := res.(*gen.GetPurchaseOrderOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	if prob, show := s.refusal(w, r, p, "getPurchaseOrder", res, err); show && prob.Status == http.StatusNotFound {
		s.notFound(w, r)
	} else if show {
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.POOne, ui.PurchaseOrdersPath, p, m), i18n.POOneRefusedTitle, ui.PurchaseOrdersPath,
			i18n.PONav, *explainIn(i18n.POProblems, i18n.POOneRefusedTitle, prob, m)))
	}
	return gen.PurchaseOrder{}, "", false
}

// showPurchaseOrder reads the order and renders its page with status:
// its decisions' forms fresh (the order's current ETag, a new
// idempotency key each), what was wrong with the one the person sent,
// and the API's refusal of what they asked.
func (s *Server) showPurchaseOrder(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, sent poSent, refused *ui.Refusal) {
	po, tag, ok := s.readPurchaseOrder(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	pp := ui.POPage{Items: poItems(po), Links: poLinks(po, m), Actions: poActions(po, m, p, tag, sent), Done: poDone[q.Get("done")], Refusal: refused}
	if pp.Receipts, pp.ReceiptsList, ok = s.poReceipts(w, r, p, m, id, purchaseOrderPath(id)); !ok {
		return
	}
	if !s.poDownPayments(w, r, p, m, id, &pp) || !s.poChanges(w, r, p, m, id, &pp) {
		return
	}
	pp.Header = poHeader(po, m, s.names(r.Context(), p, []uuid.UUID{po.CreatedBy}))
	s.render(w, r, status, ui.PODocument(s.page(i18n.POOne, ui.PurchaseOrdersPath, p, m), pp))
}

// poHeader is the order's summary as the API answers it, each page it
// names offered to a person who may read it.
func poHeader(po gen.PurchaseOrder, m me, names map[uuid.UUID]ui.Name) ui.POHeader {
	h := ui.POHeader{Number: po.DocumentNumber, Currency: po.Currency, Term: po.PaymentTermCode, Status: labelOf(poStatuses, po.Status),
		Supplier: poSupplierOf(po, m.may(permReadSuppliers)), Date: po.OrderDate, Created: po.CreatedAt, Total: moneyOf(po.TotalAmount),
		Revision: po.Revision.Or(1), Delivered: po.DeliveryCompleted.Or(false), CreatedBy: names[po.CreatedBy],
		PlantCompany: po.SupplyingCompanyCode.Or(""), Issue: po.IssueDocumentNumber.Or("")}
	if v, ok := po.Valuation.Get(); ok {
		l := labelOf(poValuations, v)
		h.Valuation = &l
	}
	if req, ok := po.RequisitionID.Get(); ok && m.may(permPOReadRequisitions) {
		h.Requisition = ui.RequisitionPath(req.String())
	}
	if c, ok := po.ContractID.Get(); ok && m.may(permPOReadContracts) {
		h.Contract = ui.ContractPath(c.String())
	}
	if req, ok := po.ReleaseRequestID.Get(); ok && m.may(permReadApprovals) {
		h.Approval = ui.ApprovalsPath + "/" + req.String()
	}
	if po.SupplyingPlantID.Set {
		h.Plant = joined(po.SupplyingPlantCode.Or(""), po.SupplyingPlantName.Or(""))
	}
	h.IssueDate = poDay(po.IssueDate)
	return h
}

// joined is a code and a name as one text, either alone when the other
// is missing.
func joined(code, name string) string {
	if code == "" || name == "" {
		return code + name
	}
	return code + " " + name
}

// poItems are the order's items as the API answers them; an item without
// a number is numbered by its place, as the API numbers it.
func poItems(po gen.PurchaseOrder) []ui.POItem {
	out := make([]ui.POItem, 0, len(po.Items))
	for i, it := range po.Items {
		out = append(out, ui.POItem{No: it.ItemNo.Or(int32(i + 1)), Per: it.PriceUnit.Or(1), Description: it.Description, Quantity: it.Quantity.Value,
			Unit: it.Quantity.Unit, TaxCode: it.TaxCode.Or(""), Price: moneyOf(it.UnitPrice), Plant: it.PlantCode.Or(""),
			Storage: it.StorageLocationCode.Or(""), Received: it.ReceivedQuantity.Or(gen.Quantity{}).Value, Open: it.OpenQuantity.Or(gen.Quantity{}).Value,
			Completed: it.DeliveryCompleted.Or(false), Delivery: poDay(it.DeliveryDate)})
	}
	return out
}

// poLinks are the pages the order leads to in its status, each for a
// person who holds the permission its page needs (advisory, ADR-0052 §7:
// the page itself decides); the pages are other lanes' and are linked
// whether or not they have landed.
func poLinks(po gen.PurchaseOrder, m me) ui.POLinks {
	id := po.ID.String()
	l := ui.POLinks{Match: ui.PurchaseOrderMatchPath(id), Changes: ui.PurchaseOrderChangesPath(id)}
	if m.may(permReadInvoices) {
		l.Invoices = l.Match + "#" + ui.POInvoicesAnchor
	}
	switch po.Status {
	case "draft":
		if m.may(permPOCreate) {
			l.Edit = ui.PurchaseOrderEditPath(id)
		}
	case "released":
		l.Document = ui.PurchaseOrderDocumentPath(id)
		if m.may(permPOCreate) {
			l.NewChange = ui.NewPurchaseOrderChangePath(id)
		}
		if m.may(permPOPostReceipts) {
			l.Receive, l.Return = ui.NewGoodsReceiptFor(id), ui.ReturnGoodsReceiptFor(id)
		}
	case "closed":
		l.Document = ui.PurchaseOrderDocumentPath(id)
	}
	return l
}

// poVerbs are the decisions an order's status takes, in the page's
// order: a draft is released or cancelled, an order waiting for its
// release's approval cancelled, a released one closed or cancelled.
var poVerbs = map[string][]string{"draft": {ui.PORelease, ui.POCancel}, "pending_approval": {ui.POCancel}, "released": {ui.POClose, ui.POCancel}}

// poActions are the decisions the page offers a person who holds each
// one's permission (advisory, ADR-0052 §7: the API decides each call),
// each a fresh form; the one the person sent holds what was wrong with
// it.
func poActions(po gen.PurchaseOrder, m me, p *person, tag string, sent poSent) []ui.POAction {
	var out []ui.POAction
	for _, verb := range poVerbs[po.Status] {
		if !m.may(purchaseOrderOps[verb].HiddenBy) {
			continue
		}
		a := ui.POAction{Verb: verb, Action: purchaseOrderPath(po.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if sent.verb == verb {
			a.ConfirmError = sent.confirmErr
		}
		out = append(out, a)
	}
	return out
}

// poNext is the page's address with one of its lists on its next page,
// "" on the last; what was just done is not said again there.
func poNext(base string, q url.Values, key string, token gen.OptString) string {
	next := token.Or("")
	if next == "" {
		return ""
	}
	return base + "?" + with(without(q, "done"), key, next).Encode()
}

// poReceipts reads a page of the goods movements against the order, the
// latest first, for a person who may read receipts: a row per item moved
// of this order (a receipt may name several orders). ok is false when
// the answer is already written; a refusal is shown in the list's place.
func (s *Server) poReceipts(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, base string) ([]ui.POReceipt, ui.POSection, bool) {
	if !m.may(permReadReceipts) {
		return nil, ui.POSection{}, true
	}
	q := r.URL.Query()
	params := gen.ListGoodsReceiptsParams{PurchaseOrderID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(poListSize),
		OrderBy: gen.NewOptString("posting_date desc")}
	if v := q.Get(ui.FieldPOReceipts); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	sec := ui.POSection{Shown: true}
	res, err := s.API.ListGoodsReceipts(r.Context(), params)
	page, ok := res.(*gen.GoodsReceiptPage)
	if !ok {
		sec.Error, ok = s.inPlace(w, r, p, m, i18n.POProblems, "listGoodsReceipts", res, err, i18n.POReceiptsTitle, "receipts-refusal")
		return nil, sec, ok
	}
	sec.More = poNext(base, q, ui.FieldPOReceipts, page.NextPageToken)
	var out []ui.POReceipt
	for _, gr := range page.Items {
		for _, it := range gr.Items {
			if it.PurchaseOrderID == id {
				out = append(out, ui.POReceipt{Path: ui.GoodsReceiptPath(gr.ID.String()), Number: gr.DocumentNumber, Movement: gr.MovementType,
					Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Date: gr.PostingDate, Item: it.PoItemNo})
			}
		}
	}
	return out, sec, true
}

// poDownPayments reads a page of the order's down payment requests, the
// first due first, for a person who may read invoices. ok is false when
// the answer is already written; a refusal is shown in the list's place.
func (s *Server) poDownPayments(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, pp *ui.POPage) bool {
	if !m.may(permReadInvoices) {
		return true
	}
	q := r.URL.Query()
	params := gen.ListDownPaymentRequestsParams{PurchaseOrderID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(poListSize),
		OrderBy: gen.NewOptString("due_date")}
	if v := q.Get(poDownPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	pp.DownList.Shown = true
	res, err := s.API.ListDownPaymentRequests(r.Context(), params)
	page, ok := res.(*gen.DownPaymentRequestPage)
	if !ok {
		pp.DownList.Error, ok = s.inPlace(w, r, p, m, i18n.POProblems, "listDownPaymentRequests", res, err, i18n.PODownTitle, "down-refusal")
		return ok
	}
	pp.DownList.More = poNext(purchaseOrderPath(id), q, poDownPage, page.NextPageToken)
	for _, d := range page.Items {
		pp.DownPayments = append(pp.DownPayments, ui.PODownPayment{Number: d.DocumentNumber, Reference: d.Reference.Or(""),
			Status: labelOf(poDownStatuses, d.Status), Amount: moneyOf(d.Amount), Due: d.DueDate})
	}
	return true
}

// poChanges reads the order's newest changes, each linked to its page.
// ok is false when the answer is already written; a refusal is shown in
// the list's place.
func (s *Server) poChanges(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, pp *ui.POPage) bool {
	pp.ChangesList.Shown = true
	res, err := s.API.ListPurchaseOrderChanges(r.Context(), gen.ListPurchaseOrderChangesParams{ID: id, PageSize: gen.NewOptInt32(poChangesShown),
		OrderBy: gen.NewOptString("created_at desc")})
	page, ok := res.(*gen.PurchaseOrderChangePage)
	if !ok {
		pp.ChangesList.Error, ok = s.inPlace(w, r, p, m, i18n.POProblems, "listPurchaseOrderChanges", res, err, i18n.POEditsTitle, "changes-refusal")
		return ok
	}
	for _, c := range page.Items {
		pp.Changes = append(pp.Changes, ui.POChangeRow{Path: ui.PurchaseOrderChangePath(id.String(), c.ID.String()), Reason: c.Reason,
			Status: labelOf(poEditStatuses, c.Status), Base: c.BaseRevision, Revision: c.Revision.Or(0), Before: moneyOf(c.TotalBefore),
			After: moneyOf(c.TotalAfter), Created: c.CreatedAt})
	}
	return true
}

// decidePurchaseOrder takes the decision verb on the order: its release
// (releasePurchaseOrder), its closing (closePurchaseOrder) or its
// cancellation (cancelPurchaseOrder). A closing or a cancellation whose
// box is not ticked is not sent. Done, the order's page says so (a
// release that waits for its approval says that); refused, the page is
// rendered again, fresh from the API, with the refusal.
func (s *Server) decidePurchaseOrder(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, purchaseOrderPath(id), i18n.POBackOrder)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		if ui.POConfirms(verb) && r.PostForm.Get(ui.FieldPOConfirm) != "true" {
			s.showPurchaseOrder(w, r, p, m, id, http.StatusUnprocessableEntity, poSent{verb: verb, confirmErr: i18n.POConfirmRequired}, nil)
			return
		}
		res, err := s.sendPurchaseOrder(r, verb, id, ifMatch, key)
		if done, ok := res.(*gen.UpdatePurchaseOrderOKHeaders); ok {
			said := verb
			if verb == ui.PORelease && done.Response.Status == "pending_approval" {
				said = poWaits
			}
			http.Redirect(w, r, purchaseOrderPath(id)+"?done="+said, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, purchaseOrderOps[verb].ID, res, err); show {
			s.showPurchaseOrder(w, r, p, m, id, int(prob.Status), poSent{}, explainIn(i18n.POProblems, i18n.PODecisionRefusedTitle, prob, m))
		}
	}
}

// sendPurchaseOrder sends the decision at the version the person read,
// once (the form's idempotency key).
func (s *Server) sendPurchaseOrder(r *http.Request, verb string, id uuid.UUID, ifMatch, key string) (any, error) {
	switch verb {
	case ui.PORelease:
		return s.API.ReleasePurchaseOrder(r.Context(), gen.ReleasePurchaseOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.POClose:
		return s.API.ClosePurchaseOrder(r.Context(), gen.ClosePurchaseOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	default: // ui.POCancel: the routes are the verbs of purchaseOrderOps
		return s.API.CancelPurchaseOrder(r.Context(), gen.CancelPurchaseOrderParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
}

// poDay is an optional date of the API, nil without one.
func poDay(d gen.OptDate) *time.Time {
	if v, ok := d.Get(); ok {
		return &v
	}
	return nil
}
