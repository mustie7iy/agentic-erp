package shipping_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
	"github.com/mustie7iy/agentic-erp/internal/shipping"
)

// Cancelling a delivery nothing stands issued of (S2b7; ADR-0083 As built
// S2b7), through the API.

// cancel cancels the delivery for the reason at its version and returns
// it.
func (e env) cancel(t *testing.T, id, tag, reason string) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":cancel", fmt.Sprintf(`{"reason": %q}`, reason), tag)
}

// TestCancel: an order of 10 EA confirmed at P1 against the stock; its
// delivery of the 10, picked 4, is cancelled with a reason. Nothing is
// posted and no stock moves; the delivery is kept, cancelled on the
// company's date with the reason, nothing open, its picked 4 as recorded;
// the 10 are open on the order again, its confirmation and schedule lines
// as before the delivery, and a new delivery takes them, while billing
// bills nothing. Every later operation of the cancelled delivery is
// refused; the open deliveries' list leaves it out. The event and the
// audit records, the delivery's and the order's, name it.
func TestCancel(t *testing.T) {
	e := setup(t)
	order, confirmed := e.confirmedAt(t, e.p1, e.ofMaterial(e.bracket, "10 EA"))
	promise := confirmedOf(t, confirmed) + ": " + linesOf(t, confirmed)
	d, tag := e.Must(201, "POST", deliveries, e.create(order), "")
	id := d["id"].(string)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 4 EA"), tag)
	stock, docs := e.stockOf(t, e.bracket), e.documents(t)

	got, tag := e.cancel(t, id, tag, "The customer moved the delivery to next month")
	if got["status"] != "cancelled" || got["cancellation_reason"] != "The customer moved the delivery to next month" || got["cancelled_date"] == nil {
		t.Errorf("the delivery: got %v, %v on %v; want cancelled with the reason on the company's date", got["status"], got["cancellation_reason"],
			got["cancelled_date"])
	}
	if o, it := opens(t, got), items(t, got); o != "0" || it != "1: 10 EA, picked 4" {
		t.Errorf("its items: got open %s, %s; want nothing open, the 4 picked as recorded", o, it)
	}
	if s, n := e.stockOf(t, e.bracket), e.documents(t); s != stock || n != docs {
		t.Errorf("stock and material documents: got %v and %d, want %v and %d, unchanged", s, n, stock, docs)
	}
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	if got := confirmedOf(t, o) + ": " + linesOf(t, o) + ": " + e.orderItem(t, order); got != promise+": 0 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order: got %s, want %s with nothing delivered or in delivery", got, promise)
	}
	e.Problem(422, "sales.nothing_to_bill", "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, order), "")
	ev := e.events(t, id)
	if last := ev[len(ev)-1]; last["status"] != "cancelled" || last["cancelled_date"] != got["cancelled_date"] ||
		last["cancellation_reason"] != got["cancellation_reason"] || last["version"] != got["version"] {
		t.Errorf("the event: got %v on %v (%v) at %v, want cancelled on %v (%v) at %v", last["status"], last["cancelled_date"],
			last["cancellation_reason"], last["version"], got["cancelled_date"], got["cancellation_reason"], got["version"])
	}
	a := e.audits(t, id, "shipping.outbound_delivery.cancel")
	if len(a) != 1 || a[0]["reason"] != got["cancellation_reason"] ||
		mustJSON(t, a[0]["returned_to_order"]) != `[{"order_item_no":1,"quantity":{"unit":"EA","value":"10"}}]` {
		t.Errorf("the delivery's audit records: got %v, want one with the reason naming the 10 EA returned to order item 1", a)
	}
	if s := e.audits(t, order, "sales.sales_order.cancel_delivery"); len(s) != 1 || s[0]["outbound_delivery_number"] != got["number"] {
		t.Errorf("the order's audit records: got %v, want one naming %v", s, got["number"])
	}
	cancelledRefuses(t, e, id, tag)
	if err := e.inRequest(t, func(ctx context.Context) error {
		_, err := endpoints(t).RecordShipment(ctx, uuid.MustParse(id), shipping.ShipmentInput{Number: "SH-1", Carrier: "NLX", FreightAmount: "10.00",
			Currency: "EUR"})
		return err
	}); err != nil {
		t.Errorf("a transport system's shipment of the cancelled delivery: got %v, want it recorded (freight may be due)", err)
	}
	for status, want := range map[string]int{"created": 0, "cancelled": 1} {
		page, _ := e.Must(200, "GET", deliveries+"?sales_order_id="+order+"&status="+status, "", "")
		if n := len(rows(t, page, "items")); n != want {
			t.Errorf("the order's deliveries %s: got %d, want %d", status, n, want)
		}
	}
	again, _ := e.Must(201, "POST", deliveries, e.create(order), "")
	if it := items(t, again); it != "1: 10 EA, picked 0" {
		t.Errorf("a new delivery of the order: got %s, want the 10 EA open again", it)
	}
}

// cancelledRefuses checks that every operation of the cancelled delivery
// is refused (409 shipping.cancelled).
func cancelledRefuses(t *testing.T, e env, id, tag string) {
	t.Helper()
	for name, op := range map[string]struct{ path, body string }{
		"pick":                          {":pick", pick("1 5 EA")},
		"post the goods issue":          {":postGoodsIssue", ""},
		"post a partial issue":          {":postPartialGoodsIssue", issueBody(t, part("1 1 EA", ""))},
		"reverse a partial issue":       {":reversePartialGoodsIssue", `{"goods_issue_no": 1}`},
		"close short":                   {":closeShort", ""},
		"cancel again":                  {":cancel", `{"reason": "again"}`},
		"reverse the goods issue":       {":reverseGoodsIssue", ""},
		"release trade compliance":      {":releaseTradeComplianceBlock", ""},
		"confirm its proof of delivery": {":confirmProofOfDelivery", `{"received_date": "2099-01-01"}`},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(409, "shipping.cancelled", "POST", deliveries+"/"+id+op.path, op.body, tag)
		})
	}
}

// TestCancelAfterPartialGoodsIssues: a delivery of 5 EA, picked in full,
// issued 2 by a partial goods issue, is not cancelled while that stands
// issued; billed, it is not reversed either. Another delivery issued 2
// whose partial goods issue is reversed, the 2 open on the order again,
// is cancelled on the company's date: the 3 it still held go back to the
// order, nothing delivered or in delivery, and the reversal stays as
// posted.
func TestCancelAfterPartialGoodsIssues(t *testing.T) {
	e := setup(t)
	billed := e.order(t, false, e.ofMaterial(e.bracket, "5 EA"))
	bid, btag := e.picked(t, billed, "1 5 EA")
	partly, btag := e.partly(t, bid, btag, part("1 2 EA", ""))
	m := e.Problem(409, "shipping.partly_issued", "POST", deliveries+"/"+bid+":cancel", `{"reason": "Not needed"}`, btag)
	issue := rows(t, partly, "partial_goods_issues")[0]
	if d := fmt.Sprint(m["detail"]); d != fmt.Sprintf("Partial goods issue 1 of outbound delivery %v (%v) is not reversed; a delivery is cancelled while "+
		"nothing of it stands issued: its partial goods issues are reversed first (reverseOutboundDeliveryPartialGoodsIssue), or it is closed short at "+
		"what was issued (closeOutboundDeliveryShort).", partly["number"], issue["material_document_number"]) {
		t.Errorf("the refusal: got %s, want it naming partial goods issue 1", d)
	}
	e.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, billed), "")
	e.Problem(409, "sales.delivery_billed", "POST", deliveries+"/"+bid+":reversePartialGoodsIssue", `{"goods_issue_no": 1}`, btag)
	e.Problem(409, "shipping.partly_issued", "POST", deliveries+"/"+bid+":cancel", `{"reason": "Not needed"}`, btag)

	order := e.order(t, false, e.ofMaterial(e.bracket, "5 EA"))
	id, tag := e.picked(t, order, "1 5 EA")
	_, tag = e.partly(t, id, tag, part("1 2 EA", ""))
	reversed, tag := e.unpartly(t, id, tag, 1)
	got, _ := e.cancel(t, id, tag, "Not needed")
	on := rows(t, reversed, "partial_goods_issues")[0]["reversal_date"]
	if got["status"] != "cancelled" || got["cancelled_date"] != on || opens(t, got) != "0" {
		t.Errorf("the delivery: got %v on %v, open %s; want cancelled on %v, nothing open", got["status"], got["cancelled_date"], opens(t, got), on)
	}
	if r := rows(t, got, "partial_goods_issues"); len(r) != 1 || r[0]["reversal_material_document_number"] == nil {
		t.Errorf("its partial goods issues: got %v, want the one reversed, as posted", r)
	}
	if o := e.orderItem(t, order); o != "0 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want nothing delivered or in delivery", o)
	}
	if a := e.audits(t, id, "shipping.outbound_delivery.cancel"); len(a) != 1 ||
		mustJSON(t, a[0]["returned_to_order"]) != `[{"order_item_no":1,"quantity":{"unit":"EA","value":"3"}}]` {
		t.Errorf("the audit record: got %v, want the 3 EA the delivery held returned", a)
	}
}

// TestCancelRefusals: a reason of white space alone, or none, is refused;
// so is a delivery goods-issued, one whose goods issue is reversed (its
// quantities went back to the order then), one closed short, one at
// another version, one not found and one of a company the caller may not
// act in.
func TestCancelRefusals(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 2 EA")
	m := e.Problem(422, "request.validation_failed", "POST", deliveries+"/"+id+":cancel", `{"reason": "  "}`, tag)
	if f := field(m); f != "reason" {
		t.Errorf("the field: got %v, want reason", f)
	}
	e.Problem(400, "request.invalid_body", "POST", deliveries+"/"+id+":cancel", `{}`, tag)
	e.Problem(412, "request.version_mismatch", "POST", deliveries+"/"+id+":cancel", `{"reason": "x"}`, `"1"`)
	e.Problem(404, "request.not_found", "POST", deliveries+"/"+uuid.NewString()+":cancel", `{"reason": "x"}`, tag)
	reader := e.Reader(t, "Una US", e.US)
	if status, _, _ := e.As(reader).Do("POST", deliveries+"/"+id+":cancel", `{"reason": "x"}`, tag); status != 404 {
		t.Errorf("a delivery of a company the caller may not act in: got %d, want 404", status)
	}

	issued, itag := e.shipped(t, e.order(t, false, e.ofMaterial(e.bracket, "1 EA")), "1 1 EA")
	iid := issued["id"].(string)
	e.Problem(409, "shipping.goods_issued", "POST", deliveries+"/"+iid+":cancel", `{"reason": "x"}`, itag)
	_, itag = e.reverse(t, iid, itag)
	e.Problem(409, "shipping.goods_issue_reversed", "POST", deliveries+"/"+iid+":cancel", `{"reason": "x"}`, itag)

	short := e.order(t, false, e.ofMaterial(e.bracket, "4 EA"))
	sid, stag := e.picked(t, short, "1 4 EA")
	_, stag = e.partly(t, sid, stag, part("1 1 EA", ""))
	_, stag = e.Must(200, "POST", deliveries+"/"+sid+":pick", pick("1 1 EA"), stag)
	_, stag = e.closeShort(t, sid, stag)
	e.Problem(409, "shipping.closed_short", "POST", deliveries+"/"+sid+":cancel", `{"reason": "x"}`, stag)
}

// TestCancelRacesGoodsIssue (ADR-0008): a cancellation and a goods issue
// of one delivery in two transactions at once, either first: the second
// waits for the first's lock on the delivery and is refused on what the
// first left, so the delivery is cancelled or issued, never both.
func TestCancelRacesGoodsIssue(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	anyVersion := func(int32) error { return nil }
	for _, c := range []struct {
		name        string
		cancelFirst bool
		code, item  string
	}{
		{"cancelled first", true, "shipping.cancelled", "0 delivered, 0 in delivery, 0 billed"},
		{"issued first", false, "shipping.goods_issued", "1 delivered, 0 in delivery, 0 billed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			order := e.order(t, false, e.ofMaterial(e.bracket, "1 EA"))
			d, _ := e.picked(t, order, "1 1 EA")
			id := uuid.MustParse(d)
			cancel := func(ctx context.Context) error { _, err := h.Cancel(ctx, id, anyVersion, "Not needed"); return err }
			issue := func(ctx context.Context) error { _, err := h.PostGoodsIssue(ctx, id, anyVersion, nil); return err }
			first, second := issue, cancel
			if c.cancelFirst {
				first, second = cancel, issue
			}
			errA, errB := apitest.Serialized(t, e.Tenant, e.Tenant.Human, first, second)
			if errA != nil {
				t.Fatalf("the first: got %v, want it done", errA)
			}
			if p := problem.From(errB); p.Code != c.code {
				t.Errorf("the second: got %v, want %s", errB, c.code)
			}
			if o := e.orderItem(t, order); o != c.item {
				t.Errorf("the order's item: got %s, want %s", o, c.item)
			}
		})
	}
}

// TestCancelDatabaseFailures: every statement of cancelling a delivery
// fails the request, as do it and sales' part outside a unit of work;
// sales' part refuses an order it cannot find and fails without an audit
// buffer.
func TestCancelDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "4 EA"))
	id, tag := e.picked(t, order, "1 1 EA")
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "cancel a delivery", func(ctx context.Context) error {
		_, err := h.CancelOutboundDelivery(ctx, &gen.ReasonInput{Reason: "Not needed"}, gen.CancelOutboundDeliveryParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	back := sales.DeliveryCancellation{OrderID: uuid.MustParse(order), DeliveryID: uuid.MustParse(id), DeliveryNumber: "OD9", PlantID: e.p1,
		Items: []sales.ItemQuantity{{ItemNo: 1, Quantity: "4", Unit: "EA"}}}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "sales' cancel delivery", func(ctx context.Context) error { return h.Shipments.CancelDelivery(ctx, back) })
	if _, err := h.Cancel(context.Background(), uuid.MustParse(id), func(int32) error { return nil }, "Not needed"); err == nil {
		t.Error("cancelling outside a unit of work: got nil error, want an error")
	}
	if err := h.Shipments.CancelDelivery(context.Background(), back); err == nil {
		t.Error("sales' cancel delivery outside a unit of work: got nil error, want an error")
	}
	unknown := back
	unknown.OrderID = uuid.New()
	if err := e.inRequest(t, func(ctx context.Context) error { return h.Shipments.CancelDelivery(ctx, unknown) }); err == nil {
		t.Error("sales' cancel delivery of an order not found: got nil error, want an error")
	}
	ctx := context.Background()
	tx, err := pgtest.Pool(t).Begin(ctx, database.Scope{Role: "erp_app", TenantID: e.Tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := database.SetActor(ctx, tx, e.Tenant.Human.ID); err != nil {
		t.Fatal(err)
	}
	bare := reqctx.WithPrincipal(reqctx.WithTx(ctx, tx), reqctx.Principal{ID: e.Tenant.Human.ID, Kind: e.Tenant.Human.Kind, TenantID: e.Tenant.ID})
	if err := h.Shipments.CancelDelivery(bare, back); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("sales' cancel delivery without an audit buffer: got %v, want %v", err, audit.ErrNoBuffer)
	}
}
