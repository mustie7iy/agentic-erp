package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// goodsData is what goodsStack's tenant holds.
type goodsData struct {
	f        fixture.Env
	order    uuid.UUID
	viewer   pgtest.Actor // may read receipts and orders alone
	outsider pgtest.Actor // may read nothing
}

// goodsStack is the workspace in front of a configured tenant whose
// person receives goods in company 2000: the supplier's released order
// 4500000077 (10 EA of paper, 5 KG of toner) with 4 EA of its paper
// received already as 5000000077; a person who may only read and one who
// may not.
func goodsStack(t *testing.T) (*stack, *goodsData) {
	t.Helper()
	d := &goodsData{}
	permissions := append([]string{permPostReceipts}, fixture.InvoicePermissions...)
	s := newStack(t, stackOptions{permissions: permissions, seed: func(f fixture.Env) {
		d.f = f
		d.order = f.Order(t, f.Supplier, "4500000077")
		f.Receive(t, d.order, 1, "4", "5000000077")
		d.viewer = roleHolder(t, f, "viewer", permReadReceipts, permReadOrders)
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// sendGoods posts the page's form to path with its hidden fields and
// the values given.
func sendGoods(t *testing.T, b *browser, p page, path string, more url.Values) response {
	t.Helper()
	f := formTo(p, path)
	if f == nil {
		t.Fatalf("the form to %s: not on the page", path)
	}
	v := url.Values{"csrf_token": {field(f, "csrf_token")}, "idempotency_key": {field(f, "idempotency_key")}, "if_match": {field(f, "if_match")},
		"posting_date": {field(f, "posting_date")}, "document_date": {field(f, "document_date")}}
	for k, vs := range more {
		v[k] = vs
	}
	return b.do(http.MethodPost, path, v)
}

// TestGoodsReceipts: against the real API, the list shows the receipt
// there is; the receipt's form shows what the order says is received and
// open and offers the open quantity; a quantity beyond the order is
// refused by the API, said in the form's words with the quantity kept;
// the rest is received and the movement's page says so and links to its
// order; some goes back with a reason; the return is reversed, and its
// second reversal refused. Each route calls only what its inventory
// lists.
func TestGoodsReceipts(t *testing.T) {
	t.Parallel()
	s, d := goodsStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	list := b.get(ui.GoodsReceiptsPath + "?order=" + d.order.String())
	status(t, "the list", list, http.StatusOK)
	inventoried(t, "GET /purchasing/receipts", rec.take())
	holds(t, "the list", list.page(t).mainText(), "5000000077 Goods receipt (101) 2026-03-05 Acme GmbH", "One purchase order's movements")

	receive := ui.NewGoodsReceiptFor(d.order.String())
	form := b.get(receive)
	status(t, "the receipt's form", form, http.StatusOK)
	inventoried(t, "GET /purchasing/receipts/new", rec.take())
	fp := form.page(t)
	holds(t, "the receipt's form", fp.mainText(), "Purchase order 4500000077", "Item 1: Paper", "Ordered 10 EA", "Received so far 4 EA", "Still to receive 6 EA",
		"Item 2: Toner", "Ordered 5 KG")
	if got := field(formTo(fp, receive), "quantity_1"); got != "6" {
		t.Errorf("the quantity offered: got %q, want the order's open quantity", got)
	}
	if got := field(formTo(fp, receive), "posting_date"); len(got) != len("2026-03-20") {
		t.Errorf("the posting date: got %q, want the company's today", got)
	}

	dated := url.Values{"posting_date": {"2026-03-20"}, "document_date": {"2026-03-20"}}
	with := func(more url.Values) url.Values {
		for k, vs := range dated {
			more[k] = vs
		}
		return more
	}
	refused := sendGoods(t, b, fp, receive, with(url.Values{"quantity_1": {"100"}}))
	status(t, "beyond the order", refused, http.StatusConflict)
	inventoried(t, "POST /purchasing/receipts/new", rec.take())
	rp := refused.page(t)
	holds(t, "beyond the order", rp.mainText(), "The goods receipt was not posted", "over-delivery tolerance", "procurement.over_delivery")
	if got := field(formTo(rp, receive), "quantity_1"); got != "100" {
		t.Errorf("the quantity after the refusal: got %q, want it kept", got)
	}

	done := sendGoods(t, b, rp, receive, with(url.Values{"quantity_1": {"6"}, "quantity_2": {"1.5"}, "reference": {"DN-7"}}))
	if done.status != http.StatusSeeOther || !strings.HasPrefix(done.location(), ui.GoodsReceiptsPath+"/") || !strings.HasSuffix(done.location(), "?done=posted") {
		t.Fatalf("received: got %d to %q, want the movement's page", done.status, done.location())
	}
	rec.take()
	doc := b.get(done.location())
	status(t, "the receipt", doc, http.StatusOK)
	inventoried(t, "GET /purchasing/receipts/{id}", rec.take())
	dp := doc.page(t)
	holds(t, "the receipt", dp.mainText(), "Goods receipt (101)", "The goods receipt is posted.", "Company Acme GmbH", "Posting date 2026-03-20", "Reference DN-7",
		"1 4500000077 1 6 EA", "2 4500000077 2 1.5 KG", "Reverse this movement")
	if !linked(dp, ui.PurchaseOrderPath(d.order.String())) {
		t.Error("the receipt: got no link to its order")
	}
	holds(t, "the form once all the paper is in", b.get(receive).page(t).mainText(), "Received so far 10 EA", "Delivered completely")
	rec.take()

	giveBack := ui.ReturnGoodsReceiptFor(d.order.String())
	back := b.get(giveBack)
	status(t, "the return's form", back, http.StatusOK)
	inventoried(t, "GET /purchasing/receipts/return", rec.take())
	returned := sendGoods(t, b, back.page(t), giveBack, with(url.Values{"quantity_1": {"2"}, "reason": {"Damaged in transit"}}))
	if returned.status != http.StatusSeeOther || !strings.HasSuffix(returned.location(), "?done=returned") {
		t.Fatalf("returned: got %d to %q, want the movement's page", returned.status, returned.location())
	}
	inventoried(t, "POST /purchasing/receipts/return", rec.take())
	gp := b.get(returned.location()).page(t)
	holds(t, "the return", gp.mainText(), "Return to supplier (122)", "The return to the supplier is posted.", "Reason for the return Damaged in transit",
		"1 4500000077 1 (2) EA")
	rec.take()

	reverse := strings.TrimSuffix(returned.location(), "?done=returned") + "/reverse"
	reversed := sendGoods(t, b, gp, reverse, url.Values{"posting_date": {"2026-03-21"}, "document_date": nil})
	if reversed.status != http.StatusSeeOther || !strings.HasSuffix(reversed.location(), "?done=reversed") {
		t.Fatalf("reversed: got %d to %q, want the reversal's page", reversed.status, reversed.location())
	}
	inventoried(t, "POST /purchasing/receipts/{id}/reverse", rec.take())
	vp := b.get(reversed.location()).page(t)
	holds(t, "the reversal", vp.mainText(), "Reversal of a return (123)", "The movement is reversed: this is its reversal.", "Posting date 2026-03-21",
		"Show the movement this one reverses")
	if formTo(vp, strings.TrimSuffix(reversed.location(), "?done=reversed")+"/reverse") != nil {
		t.Error("a reversal: got its own reversal offered, want none")
	}
	again := sendGoods(t, b, gp, reverse, url.Values{"idempotency_key": {uuid.NewString()}, "posting_date": {""}, "document_date": nil})
	status(t, "the return reversed twice", again, http.StatusConflict)
	holds(t, "the return reversed twice", again.page(t).mainText(), "The movement was not reversed")
}

// TestGoodsReceiptsAsOthers: a person who may only read sees the list
// and a movement without its reversal, and gets no form to receive or
// return by; a person who may read nothing is told why on each page, and
// the row is not in their navigation.
func TestGoodsReceiptsAsOthers(t *testing.T) {
	t.Parallel()
	s, d := goodsStack(t)
	viewer := s.as(d.viewer)
	list := viewer.get(ui.GoodsReceiptsPath)
	status(t, "the viewer's list", list, http.StatusOK)
	var movement string
	for _, a := range list.page(t).all("a", "") {
		if h := attrOf(a, "href"); strings.HasPrefix(h, ui.GoodsReceiptsPath+"/") {
			movement = h
		}
	}
	doc := viewer.get(movement)
	status(t, "the viewer's movement", doc, http.StatusOK)
	holds(t, "the viewer's movement", doc.page(t).mainText(), "5000000077", "1 4500000077 1 4 EA")
	if formTo(doc.page(t), movement+"/reverse") != nil {
		t.Error("the viewer is offered the reversal")
	}
	for name, path := range map[string]string{"receipt": ui.NewGoodsReceiptFor(d.order.String()), "return": ui.ReturnGoodsReceiptFor(d.order.String())} {
		r := viewer.get(path)
		status(t, "the viewer's "+name, r, http.StatusForbidden)
		holds(t, "the viewer's "+name, r.page(t).mainText(), "You cannot post goods movements")
		if formTo(r.page(t), path) != nil {
			t.Errorf("the viewer is offered the %s's form", name)
		}
	}
	outsider := s.as(d.outsider)
	for path, says := range map[string]string{ui.GoodsReceiptsPath: "The goods receipts could not be shown", movement: "The goods movement could not be shown",
		ui.NewGoodsReceiptFor(d.order.String()): "You cannot post goods movements"} {
		r := outsider.get(path)
		status(t, "the outsider's "+path, r, http.StatusForbidden)
		holds(t, "the outsider's "+path, r.page(t).mainText(), says)
		for _, a := range r.page(t).all("a", "erp-sidenav-item") {
			if attrOf(a, "href") == ui.GoodsReceiptsPath {
				t.Error("the outsider's navigation offers the goods receipts")
			}
		}
	}
}
