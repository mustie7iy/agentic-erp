package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A goods movement's page and its reversal (getGoodsReceipt,
// reverseGoodsReceipt; batch 118). A movement is insert-only: what
// corrects it is the opposite movement, posted at the version the person
// read with the form's own idempotency key. The API does not say on a
// movement whether it was reversed since, so the reversal is offered on
// every movement that is not itself one, and refused by the API's own
// rule when nothing is left to reverse.

// goodsDone is the notice of what was just done, by the address's word.
var goodsDone = map[string]i18n.Key{"posted": i18n.GRDonePosted, "returned": i18n.GRDoneReturned, "reversed": i18n.GRDoneReversed}

// reversalSent is the reversal's form as sent: its posting date as typed
// and what is wrong with it.
type reversalSent struct {
	date    string
	dateErr i18n.Key
}

// goodsReceiptDoc is a movement's page.
func (s *Server) goodsReceiptDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showGoodsReceipt(w, r, p, m, id, http.StatusOK, reversalSent{}, nil)
}

// showGoodsReceipt renders the movement's page with status: the movement
// as it is now, the reversal's form with what was typed, and the API's
// refusal of the reversal.
func (s *Server) showGoodsReceipt(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t reversalSent, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetGoodsReceipt(ctx, gen.GetGoodsReceiptParams{ID: id})
	got, ok := res.(*gen.GetGoodsReceiptOKHeaders)
	if !ok {
		s.goodsRefused(w, r, p, m, "getGoodsReceipt", res, err, i18n.GRDocTitle, i18n.GRDocRefusedTitle)
		return
	}
	g := got.Response
	gp := ui.GRPage{Number: g.DocumentNumber, Movement: labelOf(movementTypes, g.MovementType), Reversal: g.ReversalOfID.Set,
		Company: s.companies(ctx, m)[g.LegalEntityID], DocDate: g.DocumentDate, Posting: g.PostingDate, Reference: g.Reference.Or(""),
		Reason: g.Reason.Or(""), By: s.names(ctx, p, []uuid.UUID{g.CreatedBy})[g.CreatedBy], At: g.CreatedAt,
		MaterialDocument: g.MaterialDocumentNumber.Or(""), Done: goodsDone[r.URL.Query().Get("done")], Refusal: refused}
	if entry, ok := g.JournalEntryID.Get(); ok && m.may(permReadEntries) {
		gp.Entry = entryPath(entry)
	}
	if of, ok := g.ReversalOfID.Get(); ok {
		gp.ReversalOf, gp.ReversalOfNumber = goodsReceiptPath(of), s.goodsReceiptNumber(ctx, of)
	}
	order, number := s.orderOf(ctx, m, g.Items)
	gp.Order = order
	for _, it := range g.Items {
		row := ui.GRItem{No: it.ItemNo.Or(0), OrderNumber: number, OrderItem: it.PoItemNo, Quantity: ui.GRQuantity{Value: it.Quantity.Value, Unit: it.Quantity.Unit},
			Batch: it.BatchNumber.Or(""), Serials: it.SerialNumbers}
		if m.may(permReadOrders) {
			row.Order = ui.PurchaseOrderPath(it.PurchaseOrderID.String())
		}
		if st, ok := it.StockType.Get(); ok {
			l := labelOf(stockTypes, st)
			row.StockType = &l
		}
		gp.Items = append(gp.Items, row)
	}
	if etag, ok := got.ETag.Get(); ok && !g.ReversalOfID.Set && m.may(permPostReceipts) {
		gp.Reverse = &ui.GRReverseForm{Action: goodsReceiptPath(id) + "/" + ui.GoodsReceiptReverse, CSRF: p.CSRF, ETag: etag, Key: uuid.NewString(),
			Date: t.date, DateError: t.dateErr}
	}
	s.render(w, r, status, ui.GoodsReceipt(s.page(i18n.GRDocTitle, ui.GoodsReceiptsPath, p, m), gp))
}

// orderOf is the page of the one purchase order a movement's items are
// all of, and its number: read for a person who may read orders (a
// movement of several orders links each item to its own, unnumbered, as
// a page reads no order per item). A read that fails leaves the number
// out, logged: a number is no reason to refuse the page.
func (s *Server) orderOf(ctx context.Context, m me, items []gen.GoodsReceiptItem) (path, number string) {
	if len(items) == 0 || !m.may(permReadOrders) {
		return "", ""
	}
	id := items[0].PurchaseOrderID
	for _, it := range items {
		if it.PurchaseOrderID != id {
			return "", ""
		}
	}
	res, err := s.API.GetPurchaseOrder(ctx, gen.GetPurchaseOrderParams{ID: id})
	got, ok := res.(*gen.GetPurchaseOrderOKHeaders)
	if !ok {
		s.warnUnread(ctx, "web: a movement's purchase order could not be read", "getPurchaseOrder", res, err)
		return ui.PurchaseOrderPath(id.String()), ""
	}
	return ui.PurchaseOrderPath(id.String()), got.Response.DocumentNumber
}

// goodsRefused answers a page's first read that the API refused: not
// found, or the refusal on a page of its own under the list's row of the
// navigation, with the way back to the list.
func (s *Server) goodsRefused(w http.ResponseWriter, r *http.Request, p *person, m me, operation string, res any, err error, title, heading i18n.Key) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	switch {
	case !show:
	case prob.Status == http.StatusNotFound:
		s.notFound(w, r)
	default:
		s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, ui.GoodsReceiptsPath, p, m), heading, ui.GoodsReceiptsPath, i18n.GRTitle,
			*explainIn(goodsProblems, heading, prob, m)))
	}
}

// reverseGoodsReceipt reverses the movement (reverseGoodsReceipt): done,
// the person goes to the reversal's page, which says so; refused, the
// movement's page says why with the date kept.
func (s *Server) reverseGoodsReceipt(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, goodsReceiptPath(id), i18n.GRDocTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := reversalSent{date: strings.TrimSpace(r.PostForm.Get(ui.FieldPostingDate))}
	day, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.GRDateInvalid
		s.showGoodsReceipt(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	body := gen.OptGoodsReceiptReverse{}
	if day.Set {
		body = gen.NewOptGoodsReceiptReverse(gen.GoodsReceiptReverse{PostingDate: day})
	}
	res, err := s.API.ReverseGoodsReceipt(r.Context(), body,
		gen.ReverseGoodsReceiptParams{ID: id, IfMatch: r.PostForm.Get(ui.FieldIfMatch), IdempotencyKey: key})
	if got, ok := res.(*gen.ReverseGoodsReceiptOKHeaders); ok {
		http.Redirect(w, r, goodsReceiptPath(got.Response.ID)+"?done=reversed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "reverseGoodsReceipt", res, err); show {
		s.showGoodsReceipt(w, r, p, m, id, int(prob.Status), t, explainIn(goodsProblems, i18n.GRReverseRefusedTitle, prob, m))
	}
}

// goodsReceiptNumber is the number of the movement a reversal reverses,
// read with the reversal's own permission; "" when it could not be read
// (logged): the page still links it.
func (s *Server) goodsReceiptNumber(ctx context.Context, id uuid.UUID) string {
	res, err := s.API.GetGoodsReceipt(ctx, gen.GetGoodsReceiptParams{ID: id})
	got, ok := res.(*gen.GetGoodsReceiptOKHeaders)
	if !ok {
		s.warnUnread(ctx, "web: the movement a reversal reverses could not be read", "getGoodsReceipt", res, err)
		return ""
	}
	return got.Response.DocumentNumber
}
