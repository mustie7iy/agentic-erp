package shipping_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/sales"
	"github.com/mustie7iy/agentic-erp/internal/shipping"
)

// Closing a delivery short (S2b6; ADR-0083 As built S2b6), through the
// API.

// closeShort closes the delivery short at its version and returns it.
func (e env) closeShort(t *testing.T, id, tag string) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":closeShort", "", tag)
}

// TestCloseShort: a delivery of 10 EA, picked in full, is issued in part
// (6 EA); the rest will not be picked. Closing it short is refused while
// the 4 picked are not issued; picked down to the 6 issued, it is closed
// short on the company's date: nothing posted, no stock moved, the 4 it
// held open on the order again, which a new delivery takes; billing bills
// the 6. It is closed once and changes no more, but for its partial goods
// issue's reversal, which gives the 6 back to the order. The event and
// the audit records, the delivery's and the order's, name it.
func TestCloseShort(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	partly, tag := e.partly(t, id, tag, part("1 6 EA", ""))
	m := e.Problem(409, "shipping.picked_not_issued", "POST", deliveries+"/"+id+":closeShort", "", tag)
	if d := fmt.Sprint(m["detail"]); d != "Item 1 of outbound delivery "+fmt.Sprint(partly["number"])+" has 4 EA picked and not issued; its goods issue "+
		"(postOutboundDeliveryGoodsIssue) issues it, or it is picked down to what was issued (pickOutboundDelivery) before the delivery is closed short." {
		t.Errorf("the refusal: got %s, want it naming item 1's 4 EA", d)
	}
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 6 EA"), tag)
	stock, docs := e.stockOf(t, e.bracket), e.documents(t)

	got, tag := e.closeShort(t, id, tag)
	day := rows(t, partly, "partial_goods_issues")[0]["goods_issue_date"]
	if got["status"] != "closed_short" || got["closed_short_date"] != day || opens(t, got) != "0" {
		t.Errorf("the delivery: got %v on %v, open %s; want closed_short on %v, nothing open", got["status"], got["closed_short_date"], opens(t, got), day)
	}
	for _, f := range []string{"goods_issue_date", "material_document_id", "material_document_number", "cost_of_goods_sold"} {
		if v, ok := got[f]; ok {
			t.Errorf("%s: got %v, want it absent: the delivery has no goods issue of its own", f, v)
		}
	}
	if s, d := e.stockOf(t, e.bracket), e.documents(t); s != stock || d != docs {
		t.Errorf("stock and material documents: got %v and %d, want %v and %d, unchanged", s, d, stock, docs)
	}
	if o := e.orderItem(t, order); o != "6 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want 6 delivered and the 4 held open again", o)
	}
	bill, _ := e.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, order), "")
	if its := rows(t, bill, "items"); len(its) != 1 || its[0]["quantity"].(map[string]any)["value"] != "6" {
		t.Errorf("the billing document: got %v, want the 6 EA issued", its)
	}
	ev := e.events(t, id)
	if last := ev[len(ev)-1]; last["status"] != "closed_short" || last["closed_short_date"] != day || last["version"] != got["version"] {
		t.Errorf("the event: got %v on %v at %v, want closed_short on %v at %v", last["status"], last["closed_short_date"], last["version"], day, got["version"])
	}
	a := e.audits(t, id, "shipping.outbound_delivery.close_short")
	if len(a) != 1 || mustJSON(t, a[0]["returned_to_order"]) != `[{"order_item_no":1,"quantity":{"unit":"EA","value":"4"}}]` {
		t.Errorf("the delivery's audit records: got %v, want one naming the 4 EA returned to order item 1", a)
	}
	if s := e.audits(t, order, "sales.sales_order.close_delivery_short"); len(s) != 1 || s[0]["outbound_delivery_number"] != got["number"] {
		t.Errorf("the order's audit records: got %v, want one naming %v", s, got["number"])
	}

	for name, op := range map[string]struct{ path, body string }{
		"pick":                     {":pick", pick("1 7 EA")},
		"post the goods issue":     {":postGoodsIssue", ""},
		"post a partial issue":     {":postPartialGoodsIssue", issueBody(t, part("1 1 EA", ""))},
		"close short again":        {":closeShort", ""},
		"reverse the goods issue":  {":reverseGoodsIssue", ""},
		"release trade compliance": {":releaseTradeComplianceBlock", ""},
	} {
		t.Run(name, func(t *testing.T) {
			e.Problem(409, "shipping.closed_short", "POST", deliveries+"/"+id+op.path, op.body, tag)
		})
	}
	rest, _ := e.Must(201, "POST", deliveries, e.create(order), "")
	if it := items(t, rest); it != "1: 4 EA, picked 0" {
		t.Errorf("a new delivery of the order: got %s, want the 4 EA open again", it)
	}
}

// documents is how many material documents the tenant has.
func (e env) documents(t *testing.T) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM inventory.material_document WHERE tenant_id = $1`, []any{e.Tenant.ID}, &n)
	return n
}

// TestCloseShortOfOneItem: a delivery of two items whose partial goods
// issue took the first whole, the second then picked down to nothing, is
// closed short: the second item's quantity alone goes back to the order,
// the first holding nothing. Its partial goods issue is then reversed,
// giving its quantity back to the order; the delivery stays closed short.
func TestCloseShortOfOneItem(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "4 EA"), e.ofMaterial(e.bracket, "3 EA"))
	id, tag := e.picked(t, order, "1 4 EA", "2 3 EA")
	_, tag = e.partly(t, id, tag, part("1 4 EA", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("2 0 EA"), tag)
	got, tag := e.closeShort(t, id, tag)
	if got["status"] != "closed_short" || opens(t, got) != "0, 0" {
		t.Errorf("the delivery: got %v, open %s; want closed_short, nothing open", got["status"], opens(t, got))
	}
	if d := e.inDelivery(t, order); d != "0 EA, 0 EA" {
		t.Errorf("the order's items in delivery: got %s, want none", d)
	}
	if a := e.audits(t, id, "shipping.outbound_delivery.close_short"); len(a) != 1 ||
		mustJSON(t, a[0]["returned_to_order"]) != `[{"order_item_no":2,"quantity":{"unit":"EA","value":"3"}}]` {
		t.Errorf("the audit record: got %v, want item 2's 3 EA alone returned", a)
	}
	after, _ := e.unpartly(t, id, tag, 1)
	if after["status"] != "closed_short" || after["closed_short_date"] != got["closed_short_date"] {
		t.Errorf("after its partial goods issue's reversal: got %v on %v, want closed_short on %v", after["status"], after["closed_short_date"],
			got["closed_short_date"])
	}
	if o := e.orderItem(t, order); o != "0 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's first item after the reversal: got %s, want nothing delivered, open again", o)
	}
}

// TestCloseShortRefusals: a delivery nothing is issued of, by no partial
// goods issue or by one reversed since, is not closed short; nor is one
// goods-issued or whose goods issue is reversed, one at another version,
// or one of a company the caller may not act in.
func TestCloseShortRefusals(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 2 EA")
	e.Problem(409, "shipping.nothing_issued", "POST", deliveries+"/"+id+":closeShort", "", tag)
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	stale := tag
	_, tag = e.unpartly(t, id, tag, 1)
	e.Problem(409, "shipping.nothing_issued", "POST", deliveries+"/"+id+":closeShort", "", tag)
	e.Problem(412, "request.version_mismatch", "POST", deliveries+"/"+id+":closeShort", "", stale)
	e.Problem(404, "request.not_found", "POST", deliveries+"/"+uuid.NewString()+":closeShort", "", tag)
	reader := e.Reader(t, "Una US", e.US)
	if status, _, _ := e.As(reader).Do("POST", deliveries+"/"+id+":closeShort", "", tag); status != 404 {
		t.Errorf("a delivery of a company the caller may not act in: got %d, want 404", status)
	}

	issued, itag := e.shipped(t, e.order(t, false, e.ofMaterial(e.bracket, "1 EA")), "1 1 EA")
	iid := issued["id"].(string)
	e.Problem(409, "shipping.goods_issued", "POST", deliveries+"/"+iid+":closeShort", "", itag)
	_, itag = e.reverse(t, iid, itag)
	e.Problem(409, "shipping.goods_issue_reversed", "POST", deliveries+"/"+iid+":closeShort", "", itag)
}

// TestCloseShortProofOfDelivery: the customer's receipt of a delivery
// closed short is confirmed as a goods-issued one's, received from its
// last partial goods issue's day, what its partial goods issues issued
// and were not reversed; once confirmed, they are not reversed.
func TestCloseShortProofOfDelivery(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 EA"))
	id, tag := e.picked(t, order, "1 5 EA")
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	partly, tag := e.partly(t, id, tag, part("1 2 EA", ""))
	_, tag = e.unpartly(t, id, tag, 1)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 3 EA"), tag)
	d, tag := e.closeShort(t, id, tag)
	last := rows(t, partly, "partial_goods_issues")[1]
	issuedOn := map[string]any{"goods_issue_date": last["goods_issue_date"]}
	m := e.Problem(422, "shipping.invalid_received_date", "POST", deliveries+"/"+id+":confirmProofOfDelivery", proofBody(t, day(t, issuedOn, -1), ""), tag)
	if f := field(m); f != "received_date" {
		t.Errorf("the field: got %v, want received_date", f)
	}
	got, tag := e.confirm(t, id, tag, proofBody(t, day(t, issuedOn, 0), "", "1 1 EA short"))
	if r := proofItems(t, got["proof_of_delivery"].(map[string]any)); r != "1: 2, 1, 1 short" || got["status"] != d["status"] {
		t.Errorf("the proof: got %s on a delivery %v, want 2 issued (the reversed 1 not), 1 received, 1 short, still closed_short", r, got["status"])
	}
	e.Problem(409, "shipping.proof_of_delivery_recorded", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 2}`, tag)
}

// TestCloseShortProofOfIssuesOnTwoDays: the customer's receipt of a
// delivery closed short is received from its last partial goods issue's
// day not reversed: a later issue reversed does not move it, as its goods
// came back. Once every partial goods issue of one is reversed, nothing
// issued of it is received (409 shipping.nothing_issued).
func TestCloseShortProofOfIssuesOnTwoDays(t *testing.T) {
	e := setup(t)
	// The two days fall in one year, which the fixture's number ranges
	// cover: two days back from now near the year's end, else two on;
	// the year of UTC's day, the fixture's companies' (not the machine's).
	early := time.Now().UTC().Truncate(time.Microsecond)
	if early.Add(72*time.Hour).Year() != early.Year() {
		early = early.Add(-48 * time.Hour)
	}
	first, later := endpointsAt(t, func() time.Time { return early }), endpointsAt(t, func() time.Time { return early.Add(48 * time.Hour) })
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, _ := e.picked(t, order, "1 10 EA")
	d, match := uuid.MustParse(id), func(int32) error { return nil }
	if err := apitest.Committed(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
		if _, err := first.PostPartialGoodsIssue(ctx, d, match, []shipping.IssueInput{{ItemNo: 1, Quantity: "2", Unit: "EA"}}); err != nil {
			return err
		}
		if _, err := later.PostPartialGoodsIssue(ctx, d, match, []shipping.IssueInput{{ItemNo: 1, Quantity: "3", Unit: "EA"}}); err != nil {
			return err
		}
		if _, err := later.ReversePartialGoodsIssue(ctx, d, match, 2); err != nil {
			return err
		}
		if _, err := later.Pick(ctx, d, match, []shipping.PickInput{{ItemNo: 1, Quantity: "5", Unit: "EA"}}); err != nil {
			return err
		}
		_, err := later.CloseShort(ctx, d, match, shipping.ShortfallInput{})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	closed, tag := e.Must(200, "GET", deliveries+"/"+id, "", "")
	day0 := rows(t, closed, "partial_goods_issues")[0]["goods_issue_date"]
	if issues := rows(t, closed, "partial_goods_issues"); len(issues) != 2 || issues[1]["goods_issue_date"] == day0 {
		t.Fatalf("the partial goods issues: got %v, want the second on a later day than %v", issues, day0)
	}
	got, _ := e.confirm(t, id, tag, proofBody(t, day0.(string), ""))
	if r := proofItems(t, got["proof_of_delivery"].(map[string]any)); r != "1: 2, 2, 0 <nil>" {
		t.Errorf("the proof on the kept issue's day: got %s, want the 2 EA issued and received", r)
	}

	other := e.order(t, false, e.ofMaterial(e.bracket, "3 EA"))
	oid, otag := e.picked(t, other, "1 3 EA")
	_, otag = e.partly(t, oid, otag, part("1 1 EA", ""))
	_, otag = e.Must(200, "POST", deliveries+"/"+oid+":pick", pick("1 1 EA"), otag)
	_, otag = e.closeShort(t, oid, otag)
	_, otag = e.unpartly(t, oid, otag, 1)
	e.Problem(409, "shipping.nothing_issued", "POST", deliveries+"/"+oid+":confirmProofOfDelivery", proofBody(t, day0.(string), ""), otag)
}

// TestCloseShortDatabaseFailures: every statement of closing a delivery
// short fails the request, as do it and sales' part outside a unit of
// work; sales' part refuses an order it cannot find and fails without an
// audit buffer.
func TestCloseShortDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "4 EA"))
	id, tag := e.picked(t, order, "1 4 EA")
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 1 EA"), tag)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "close a delivery short", func(ctx context.Context) error {
		_, err := h.CloseOutboundDeliveryShort(ctx, gen.OptOutboundDeliveryShortClosureInput{}, gen.CloseOutboundDeliveryShortParams{ID: uuid.MustParse(id),
			IfMatch: tag})
		return err
	})
	back := sales.ShortClosure{OrderID: uuid.MustParse(order), DeliveryID: uuid.MustParse(id), DeliveryNumber: "OD9", PlantID: e.p1,
		Items: []sales.ItemQuantity{{ItemNo: 1, Quantity: "3", Unit: "EA"}}}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "sales' close short", func(ctx context.Context) error { return h.Shipments.CloseShort(ctx, back) })
	if _, err := h.CloseShort(context.Background(), uuid.MustParse(id), func(int32) error { return nil }, shipping.ShortfallInput{}); err == nil {
		t.Error("closing short outside a unit of work: got nil error, want an error")
	}
	if err := h.Shipments.CloseShort(context.Background(), back); err == nil {
		t.Error("sales' close short outside a unit of work: got nil error, want an error")
	}
	unknown := back
	unknown.OrderID = uuid.New()
	if err := e.inRequest(t, func(ctx context.Context) error { return h.Shipments.CloseShort(ctx, unknown) }); err == nil {
		t.Error("sales' close short of an order not found: got nil error, want an error")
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
	if err := h.Shipments.CloseShort(bare, back); !errors.Is(err, audit.ErrNoBuffer) {
		t.Errorf("sales' close short without an audit buffer: got %v, want %v", err, audit.ErrNoBuffer)
	}
}
