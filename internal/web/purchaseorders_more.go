package web

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A purchase order's further actions (lane scrpur; ADR-0052 §2).
//
// An item's delivery-completed indicator set by hand or taken off
// (setPurchaseOrderItemDeliveryCompleted, V381): a button in the item's
// row of a released order's page for a person who may release orders,
// sent at the order's version as If-Match with the form's own
// idempotency key. An item its receipts completed and an intercompany
// order's items take none: the API refuses both. Human-only.
//
// The order's GR/IR clearings (listGrIrClearings), a page of their own
// linked from a closed order valued through GR/IR, with the form that
// proposes one (createGrIrClearing, human-only): the reason, the posting
// date and, left empty for every open position, the items. Every amount
// is the API's; a proposed clearing waits for its approval request,
// which the page links.

// poMoreRoutes routes the indicator and the clearings' page.
func (s *Server) poMoreRoutes(route func(string, http.HandlerFunc)) {
	route("POST "+ui.PurchaseOrdersPath+"/{id}/items/{item}/"+ui.PODeliveryCompleted, s.signedIn(s.csrf(s.poDeliveryCompleted)))
	route("GET "+ui.PurchaseOrdersPath+"/{id}/"+ui.POClearingsVerb, s.signedIn(s.poClearings))
	route("POST "+ui.PurchaseOrdersPath+"/{id}/"+ui.POClearingsVerb, s.signedIn(s.csrf(s.poClear)))
}

// permClearGRIR is createGrIrClearing's x-permission.
const permClearGRIR = "procurement.gr_ir.clear"

// opPOClearings are the clearings' page's reads.
var opPOClearings = []Operation{opMe, opReadOrder, {ID: "listGrIrClearings", HiddenBy: permReadOrders}}

// poMoreScreens are the operations each route calls.
var poMoreScreens = map[string][]Operation{
	"POST /purchasing/orders/{id}/items/{item}/delivery-completed": append([]Operation{{ID: "setPurchaseOrderItemDeliveryCompleted",
		HiddenBy: permReleaseOrders, HumanOnly: true}}, purchaseOrderScreens["GET /purchasing/orders/{id}"]...),
	"GET /purchasing/orders/{id}/gr-ir-clearings": opPOClearings,
	"POST /purchasing/orders/{id}/gr-ir-clearings": append([]Operation{{ID: "createGrIrClearing", HiddenBy: permClearGRIR, HumanOnly: true}},
		opPOClearings...),
}

// The clearings' statuses the catalog names, a page's size, and what
// the order's page says after an item's indicator is set or taken off.
var poClearingStatuses = map[string]i18n.Key{"pending": i18n.POClearingPending, "posted": i18n.POClearingPosted,
	"rejected": i18n.POClearingRejected, "cancelled": i18n.POClearingCancelled}

const (
	poClearingsSize = 25
	poDeliverySet   = "delivery_set"
	poDeliveryOff   = "delivery_off"
)

// poMore puts the further actions on the order's page: on a released
// order that is not an intercompany one, for a person who may release
// orders, each item's indicator (set, or taken off where it was set by
// hand; none where its receipts completed it); on a closed order valued
// through GR/IR, the way to its clearings; on an intercompany order
// released or issued, the way to its goods issue (purchaseorders_issue.go).
func poMore(pp *ui.POPage, po gen.PurchaseOrder, m me, p *person, tag string) {
	if po.Status == "closed" && po.Valuation.Or("") == poValuedGRIR {
		pp.Links.Clearings = ui.PurchaseOrderClearingsPath(po.ID.String())
	}
	if po.SupplyingPlantID.Set && (po.Status == "released" || po.IssueDocumentID.Set) {
		pp.Links.Issue = ui.PurchaseOrderIssuePath(po.ID.String())
	}
	for i, it := range po.Items {
		pp.Items[i].ByHand = it.DeliveryCompletedByHand.Or(false)
	}
	if po.Status != "released" || po.SupplyingPlantID.Set || !m.may(permReleaseOrders) {
		return
	}
	for i := range pp.Items {
		it := &pp.Items[i]
		if it.Completed && !it.ByHand {
			continue
		}
		it.Set = &ui.POItemAction{Action: ui.PurchaseOrderItemDeliveryPath(po.ID.String(), it.No), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Complete: !it.ByHand}
	}
}

// poDeliveryCompleted sets the item delivery completed by hand, or takes
// the setting off, as the row's button says, at the order's version the
// page was read at: done, the order's page says so; refused, it says
// why.
func (s *Server) poDeliveryCompleted(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	item, itemErr := strconv.ParseInt(r.PathValue("item"), 10, 32)
	if err != nil || itemErr != nil || item < 1 {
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
	set := r.PostForm.Get(ui.FieldDeliveryCompleted) == "true"
	res, err := s.API.SetPurchaseOrderItemDeliveryCompleted(r.Context(), &gen.DeliveryCompletedSetting{DeliveryCompleted: set},
		gen.SetPurchaseOrderItemDeliveryCompletedParams{ID: id, ItemNo: int32(item), IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePurchaseOrderOKHeaders); ok {
		done := poDeliveryOff
		if set {
			done = poDeliverySet
		}
		http.Redirect(w, r, purchaseOrderPath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "setPurchaseOrderItemDeliveryCompleted", res, err); show {
		s.showPurchaseOrder(w, r, p, m, id, int(prob.Status), explainIn(i18n.POProblems, i18n.PODeliveryRefusedTitle, prob, m))
	}
}

// grirTyped is a clearing as typed, with what is wrong with it and
// the key it was sent with while nothing went to the API under it.
type grirTyped struct {
	reason, date, items, key     string
	reasonErr, dateErr, itemsErr i18n.Key
}

// poClearings is the order's GR/IR clearings' page.
func (s *Server) poClearings(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showPOClearings(w, r, p, m, id, http.StatusOK, grirTyped{}, nil)
}

// showPOClearings reads the order and a page of its clearings, the
// newest first, and renders the page with status: the form that proposes
// one, for a person who may on a closed order, holding what was typed
// and what is wrong with it, and the API's refusal.
func (s *Server) showPOClearings(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t grirTyped, refused *ui.Refusal) {
	po, _, ok := s.readPurchaseOrder(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	base := ui.PurchaseOrderClearingsPath(id.String())
	cp := ui.POClearingsPage{Order: purchaseOrderPath(id), Number: po.DocumentNumber, Status: labelOf(poStatuses, po.Status), Refusal: refused}
	if q.Get("done") == "proposed" {
		cp.Done = i18n.POClearingDone
	}
	params := gen.ListGrIrClearingsParams{ID: id, PageSize: gen.NewOptInt32(poClearingsSize), OrderBy: gen.NewOptString("created_at desc")}
	if token := q.Get("page"); token != "" {
		params.PageToken = gen.NewOptString(token)
	}
	res, err := s.API.ListGrIrClearings(r.Context(), params)
	page, ok := res.(*gen.GrIrClearingPage)
	if !ok {
		var shown bool
		if cp.Unread, shown = s.inPlace(w, r, p, m, i18n.POProblems, "listGrIrClearings", res, err, i18n.POClearingsTitle, "clearings-refusal"); !shown {
			return
		}
		status = max(status, refusalStatus(res))
	} else {
		cp.Rows = poClearingRows(page.Items, m)
		cp.More = poNext(base, q, "page", page.NextPageToken)
	}
	if po.Status == "closed" && m.may(permClearGRIR) {
		cp.Form = &ui.POClearingForm{Action: base, CSRF: p.CSRF, Key: keptOrNew(t.key), Reason: t.reason, Date: t.date, Items: t.items,
			ReasonError: t.reasonErr, DateError: t.dateErr, ItemsError: t.itemsErr}
	}
	s.render(w, r, status, ui.POClearings(s.page(i18n.POClearingsTitle, ui.PurchaseOrdersPath, p, m), cp))
}

// poClearingRows are a page of clearings as the API answers them, each
// with its approval request linked for a person who may read approvals.
func poClearingRows(items []gen.GrIrClearing, m me) []ui.POClearingRow {
	out := make([]ui.POClearingRow, 0, len(items))
	for _, c := range items {
		row := ui.POClearingRow{Created: c.CreatedAt, Status: labelOf(poClearingStatuses, c.Status), Reason: c.Reason, Posting: c.PostingDate,
			Total: moneyOf(c.Total), Comment: c.DecisionComment.Or("")}
		for _, it := range c.Items {
			row.Items = append(row.Items, ui.POClearingItem{No: it.PoItemNo, Quantity: it.Quantity.Value, Unit: it.Quantity.Unit, Amount: moneyOf(it.Amount),
				Account: joined(it.OffsetAccount.Number, it.OffsetAccount.Name)})
		}
		if e, ok := c.JournalEntry.Get(); ok {
			row.Entry = e.DocumentNumber
		}
		if m.may(permReadApprovals) {
			row.Approval = ui.ApprovalsPath + "/" + c.ApprovalRequestID.String()
		}
		out = append(out, row)
	}
	return out
}

// clearingItems are the item numbers typed, separated by commas or
// spaces: none for every open position; ok is false when one is no
// number of 1 or more.
func clearingItems(typed string) ([]int32, bool) {
	var out []int32
	for _, f := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.ParseInt(f, 10, 32)
		if err != nil || n < 1 {
			return nil, false
		}
		out = append(out, int32(n))
	}
	return out, true
}

// poClear proposes the clearing typed (createGrIrClearing): done, the
// page says so and lists it, pending its approval; a reason, a date or
// an item number that is none is said beside its field, sending nothing;
// refused (the order not closed, nothing to clear, one pending already),
// the page says why and keeps what was typed.
func (s *Server) poClear(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	base := ui.PurchaseOrderClearingsPath(id.String())
	key, ok := s.formKey(w, r, base, i18n.POBackOrder)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := grirTyped{reason: r.PostForm.Get(ui.FieldComment), date: strings.TrimSpace(r.PostForm.Get(ui.FieldPostingDate)),
		items: strings.TrimSpace(r.PostForm.Get(ui.FieldClearingItems)), key: key}
	body := gen.GrIrClearingCreate{Reason: strings.TrimSpace(t.reason)}
	t.reasonErr = reasonError(t.reason, true) // at most maxComment characters, the API's limit of a clearing's reason too
	body.PostingDate, t.dateErr = requiredDate(t.date)
	var valid bool
	if body.PoItemNos, valid = clearingItems(t.items); !valid {
		t.itemsErr = i18n.POClearingItemsInvalid
	}
	if t.reasonErr != "" || t.dateErr != "" || t.itemsErr != "" {
		s.showPOClearings(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateGrIrClearing(r.Context(), &body, gen.CreateGrIrClearingParams{ID: id, IdempotencyKey: key})
	if _, ok := res.(*gen.CreateGrIrClearingCreatedHeaders); ok {
		http.Redirect(w, r, base+"?done=proposed", http.StatusSeeOther)
		return
	}
	t.key = "" // sent: a resubmit after the refusal is a new request
	if prob, show := s.refusal(w, r, p, "createGrIrClearing", res, err); show {
		s.showPOClearings(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.POProblems, i18n.POClearingRefusedTitle, prob, m))
	}
}
