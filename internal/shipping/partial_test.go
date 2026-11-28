package shipping_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Partial goods issues of a delivery (S2b5; ADR-0083 As built S2b5),
// through the API.

// partly posts a partial goods issue of the entries at the delivery's
// version and returns the delivery.
func (e env) partly(t *testing.T, id, tag string, parts ...map[string]any) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":postPartialGoodsIssue", issueBody(t, parts...), tag)
}

// unpartly reverses partial goods issue no at the delivery's version.
func (e env) unpartly(t *testing.T, id, tag string, no int) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":reversePartialGoodsIssue", fmt.Sprintf(`{"goods_issue_no": %d}`, no), tag)
}

// opens are a delivery's items' open quantities, by item.
func opens(t *testing.T, d map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range rows(t, d, "items") {
		out = append(out, fmt.Sprint(it["open_quantity"].(map[string]any)["value"]))
	}
	return strings.Join(out, ", ")
}

// orderItem is the order's item 1 as "delivered, in delivery, billed".
func (e env) orderItem(t *testing.T, order string) string {
	t.Helper()
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	it := rows(t, o, "items")[0]
	return fmt.Sprintf("%v delivered, %v in delivery, %v billed", it["delivered_quantity"].(map[string]any)["value"],
		it["in_delivery_quantity"].(map[string]any)["value"], it["billed_quantity"].(map[string]any)["value"])
}

// stockOf is the bracket's stock at S1 in EA.
func (e env) stockOf(t *testing.T, material string) any {
	t.Helper()
	page, _ := e.Must(200, "GET", "/v1/stock?material_id="+material, "", "")
	return rows(t, page, "items")[0]["quantity"].(map[string]any)["value"]
}

// TestPartialGoodsIssue: a delivery of 10 EA, picked in full, is issued
// as 6 and then 4. The partial goods issue is a 601 of its own taking 6
// EA at the moving price, the delivery staying created with 4 open; the
// order has 6 delivered and 4 in delivery, and billing bills the 6. The
// goods issue then issues the 4 left by a second 601 and closes the
// delivery; the second bill bills them. Each issue is its own sales
// delivery; the event and the audit record name the partial issue.
func TestPartialGoodsIssue(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	got, tag := e.partly(t, id, tag, part("1 6 EA", ""))
	if got["status"] != "created" || opens(t, got) != "4" || got["material_document_id"] != nil {
		t.Errorf("the delivery after its partial goods issue: got %v, open %s, document %v; want created with 4 open and no goods issue",
			got["status"], opens(t, got), got["material_document_id"])
	}
	issues := rows(t, got, "partial_goods_issues")
	if len(issues) != 1 || issues[0]["goods_issue_no"] != float64(1) || money(issues[0]["cost_of_goods_sold"]) != "12.00 EUR" {
		t.Fatalf("the partial goods issues: got %v, want issue 1 costing 12.00 EUR (6 EA at 2.00)", issues)
	}
	if its := rows(t, issues[0], "items"); len(its) != 1 || its[0]["quantity"].(map[string]any)["value"] != "6" || money(its[0]["cost"]) != "12.00 EUR" {
		t.Errorf("the partial goods issue's items: got %v, want 6 EA costing 12.00 EUR", its)
	}
	first := issues[0]["material_document_id"].(string)
	doc, _ := e.Must(200, "GET", "/v1/material-documents/"+first, "", "")
	if doc["movement_type"] != "601" || doc["reference"] != got["number"] {
		t.Errorf("its material document: got %v referencing %v, want a 601 referencing %v", doc["movement_type"], doc["reference"], got["number"])
	}
	if s := e.stockOf(t, e.bracket); s != "194" {
		t.Errorf("the stock: got %v, want 194 EA", s)
	}
	if o := e.orderItem(t, order); o != "6 delivered, 4 in delivery, 0 billed" {
		t.Errorf("the order's item: got %s, want 6 delivered, 4 in delivery", o)
	}
	bill, _ := e.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, order), "")
	if its := rows(t, bill, "items"); len(its) != 1 || its[0]["quantity"].(map[string]any)["value"] != "6" {
		t.Errorf("the first billing document: got %v, want the 6 EA issued", its)
	}

	closed, _ := e.issued(t, id, tag)
	if closed["status"] != "goods_issued" || opens(t, closed) != "0" || money(closed["cost_of_goods_sold"]) != "8.00 EUR" ||
		closed["material_document_id"] == first {
		t.Errorf("the delivery after its goods issue: got %v, open %s, cost %v, document %v; want goods_issued, 8.00 EUR (4 EA) by a document of its own",
			closed["status"], opens(t, closed), closed["cost_of_goods_sold"], closed["material_document_id"])
	}
	if o := e.orderItem(t, order); o != "10 delivered, 0 in delivery, 6 billed" {
		t.Errorf("the order's item: got %s, want 10 delivered, none in delivery", o)
	}
	bill, _ = e.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, order), "")
	if its := rows(t, bill, "items"); len(its) != 1 || its[0]["quantity"].(map[string]any)["value"] != "4" {
		t.Errorf("the second billing document: got %v, want the 4 EA left", its)
	}
	sd, _ := e.Must(200, "GET", "/v1/sales-orders/"+order+"/deliveries", "", "")
	if n := len(rows(t, sd, "items")); n != 2 {
		t.Errorf("the order's deliveries: got %d, want 2, one per goods issue", n)
	}
	ev := e.events(t, id)
	if p := ev[len(ev)-2]["partial_goods_issues"].([]any); len(p) != 1 {
		t.Errorf("the partial goods issue's event: got %v, want it naming issue 1", p)
	}
	if a := e.audits(t, id, "shipping.outbound_delivery.partial_goods_issue"); len(a) != 1 || a[0]["material_document_number"] != doc["number"] {
		t.Errorf("audits: got %v, want one naming %v", a, doc["number"])
	}
}

// TestPartialGoodsIssueRefusals: a partial goods issue issues at most
// what is picked and not issued, and not all a delivery holds; it names
// items the delivery has, in their unit, with a quantity; a delivery
// goods-issued takes none. Picking again keeps what the partial goods
// issues took, and counts what is left against the stock.
func TestPartialGoodsIssueRefusals(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 5 EA")
	const at = deliveries + "/"
	for _, c := range []struct {
		name, code string
		part       map[string]any
		field      string
	}{
		{"more than is picked", "shipping.exceeds_picked_quantity", part("1 6 EA", ""), "items[0].quantity.value"},
		{"an item the delivery lacks", "shipping.unknown_item", part("2 1 EA", ""), "items[0].item_no"},
		{"another unit", "shipping.unit_mismatch", part("1 1 BOX", ""), "items[0].quantity.unit"},
		{"no quantity", "shipping.invalid_quantity", part("1 0 EA", ""), "items[0].quantity.value"},
		{"a batch of a material without", "inventory.batch_not_allowed", part("1 1 EA", "L1"), "items[0].batch_number"},
		{"all that is picked", "shipping.issues_whole_delivery", part("1 5 EA", ""), "items"},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := e.Problem(422, c.code, "POST", at+id+":postPartialGoodsIssue", issueBody(t, c.part), tag)
			if f := field(m); f != c.field {
				t.Errorf("the field: got %v, want %s", f, c.field)
			}
		})
	}
	_, tag = e.Must(200, "POST", at+id+":pick", pick("1 10 EA"), tag)
	e.Problem(422, "shipping.issues_whole_delivery", "POST", at+id+":postPartialGoodsIssue", issueBody(t, part("1 10 EA", "")), tag)
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	if m := e.Problem(422, "shipping.below_issued_quantity", "POST", at+id+":pick", pick("1 5 EA"), tag); field(m) != "items[0].quantity.value" {
		t.Errorf("the field: got %v, want items[0].quantity.value", field(m))
	}
	got, tag := e.Must(200, "POST", at+id+":pick", pick("1 7 EA"), tag)
	if items(t, got) != "1: 10 EA, picked 7" || opens(t, got) != "4" {
		t.Errorf("picked again: got %s, open %s; want 7 picked, 4 open", items(t, got), opens(t, got))
	}
	e.Problem(422, "shipping.exceeds_picked_quantity", "POST", at+id+":postPartialGoodsIssue", issueBody(t, part("1 2 EA", "")), tag)
	_, tag = e.issued(t, id, tag)
	e.Problem(409, "shipping.goods_issued", "POST", at+id+":postPartialGoodsIssue", issueBody(t, part("1 1 EA", "")), tag)
	if o := e.orderItem(t, order); o != "7 delivered, 0 in delivery, 0 billed" {
		t.Errorf("the order's item after the goods issue: got %s, want the 7 picked delivered and the 3 not picked open again", o)
	}
}

// TestPartialGoodsIssueOfOneItem: a partial goods issue of a delivery of
// two items naming one issues nothing of the other, which the goods
// issue then issues whole; one waiting for its trade compliance
// screening is refused as the goods issue is; its reversal is of a
// delivery the caller can find, at the version it read.
func TestPartialGoodsIssueOfOneItem(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "4 EA"), e.ofMaterial(e.bracket, "3 EA"))
	id, tag := e.picked(t, order, "1 4 EA", "2 3 EA")
	got, tag := e.partly(t, id, tag, part("1 1 EA", ""))
	if its := rows(t, rows(t, got, "partial_goods_issues")[0], "items"); len(its) != 1 || its[0]["item_no"] != float64(1) {
		t.Errorf("the partial goods issue's items: got %v, want item 1 alone", its)
	}
	if o := opens(t, got); o != "3, 3" {
		t.Errorf("open: got %s, want 3, 3", o)
	}
	stale := tag
	_, tag = e.unpartly(t, id, tag, 1)
	e.Problem(412, "request.version_mismatch", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 1}`, stale)
	e.Problem(404, "request.not_found", "POST", deliveries+"/"+uuid.NewString()+":reversePartialGoodsIssue", `{"goods_issue_no": 1}`, tag)
	if closed, _ := e.issued(t, id, tag); money(closed["cost_of_goods_sold"]) != "12.00 EUR" {
		t.Errorf("the goods issue: got %v, want 6 EA at 2.00 (3 of item 1, 3 of item 2)", closed["cost_of_goods_sold"])
	}

	e.screenedAtP1(t)
	screened := e.order(t, false, e.ofMaterial(e.bracket, "2 EA"))
	sid, stag := e.picked(t, screened, "1 2 EA")
	e.Problem(409, "shipping.trade_compliance_block", "POST", deliveries+"/"+sid+":postPartialGoodsIssue", issueBody(t, part("1 1 EA", "")), stag)
}

// TestPartialGoodsIssuesExhausted: a delivery takes 999 partial goods
// issues; the next is refused, and its goods issue still issues the rest.
func TestPartialGoodsIssuesExhausted(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	// The other 998 are written as their rows alone: the refusal reads
	// how many there are.
	pgtest.Exec(t, `INSERT INTO shipping.outbound_delivery_partial_issue (tenant_id, outbound_delivery_id, issue_no, goods_issue_date, material_document_id,
		material_document_number, currency, created_by) SELECT tenant_id, outbound_delivery_id, n, goods_issue_date, gen_random_uuid(), 'MD' || n, currency,
		created_by FROM shipping.outbound_delivery_partial_issue, generate_series(2, 999) AS n WHERE outbound_delivery_id = $1`, id)
	e.Problem(409, "shipping.partial_issues_exhausted", "POST", deliveries+"/"+id+":postPartialGoodsIssue", issueBody(t, part("1 1 EA", "")), tag)
	if got, _ := e.issued(t, id, tag); got["status"] != "goods_issued" {
		t.Errorf("the goods issue: got %v, want goods_issued", got["status"])
	}
}

// TestPartialGoodsIssueReversal: a partial goods issue is reversed on its
// own by a 602 naming its 601: the stock comes back, the order's item is
// no longer delivered by it and is open again, while the delivery holds
// what it held; it is reversed once, and a billed one only after its
// bill is cancelled. The goods issue then issues what is picked and the
// partial goods issues did not take, and a partial goods issue is still
// reversed after it; the goods issue's own reversal leaves the partial
// ones as they are.
func TestPartialGoodsIssueReversal(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	_, tag = e.partly(t, id, tag, part("1 1 EA", ""))
	got, tag := e.unpartly(t, id, tag, 1)
	pi := rows(t, got, "partial_goods_issues")[0]
	rev, _ := e.Must(200, "GET", "/v1/material-documents/"+pi["reversal_material_document_id"].(string), "", "")
	if rev["movement_type"] != "602" || rev["reversal_of_id"] != pi["material_document_id"] || pi["reversal_date"] == nil {
		t.Errorf("the reversal: got %v of %v on %v, want a 602 of %v", rev["movement_type"], rev["reversal_of_id"], pi["reversal_date"], pi["material_document_id"])
	}
	if s, o := e.stockOf(t, e.bracket), e.orderItem(t, order); s != "199" || o != "1 delivered, 3 in delivery, 0 billed" || opens(t, got) != "3" {
		t.Errorf("after the reversal: stock %v, order %s, open %s; want 199 EA, 1 delivered and 3 in delivery (6 open on the order), 3 open", s, o,
			opens(t, got))
	}
	e.Problem(409, "shipping.goods_issue_reversed", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 1}`, tag)
	m := e.Problem(422, "shipping.unknown_goods_issue", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 3}`, tag)
	if f := field(m); f != "goods_issue_no" {
		t.Errorf("the field: got %v, want goods_issue_no", f)
	}
	bill, _ := e.Must(201, "POST", "/v1/billing-documents", fmt.Sprintf(`{"sales_order_id": %q}`, order), "")
	e.Problem(409, "sales.delivery_billed", "POST", deliveries+"/"+id+":reversePartialGoodsIssue", `{"goods_issue_no": 2}`, tag)
	_, btag := e.Must(200, "GET", "/v1/billing-documents/"+bill["id"].(string), "", "")
	e.Must(200, "POST", "/v1/billing-documents/"+bill["id"].(string)+":cancel", `{"reason": "Billed before its goods issue was reversed"}`, btag)

	closed, tag := e.issued(t, id, tag)
	if its := rows(t, closed, "items"); its[0]["cost"] == nil || money(its[0]["cost"]) != "6.00 EUR" {
		t.Errorf("the goods issue after the partial ones: got %v, want the 3 EA picked and not issued at 6.00 EUR", its[0]["cost"])
	}
	after, tag := e.unpartly(t, id, tag, 2)
	if after["status"] != "goods_issued" || rows(t, after, "partial_goods_issues")[1]["reversal_date"] == nil {
		t.Errorf("a partial goods issue reversed after the goods issue: got %v, %v", after["status"], rows(t, after, "partial_goods_issues")[1])
	}
	last, _ := e.reverse(t, id, tag)
	if last["status"] != "goods_issue_reversed" || len(rows(t, last, "partial_goods_issues")) != 2 {
		t.Errorf("the goods issue's reversal: got %v with %d partial goods issues, want goods_issue_reversed keeping both", last["status"],
			len(rows(t, last, "partial_goods_issues")))
	}
	if s, o := e.stockOf(t, e.bracket), e.orderItem(t, order); s != "200" || o != "0 delivered, 0 in delivery, 0 billed" {
		t.Errorf("after every reversal: stock %v, order %s; want 200 EA and nothing delivered", s, o)
	}
	ev := e.events(t, id)
	if r := ev[len(ev)-1]["partial_goods_issues"].([]any)[0].(map[string]any)["reversal"]; r == nil {
		t.Errorf("the event's first partial goods issue: got no reversal, want it")
	}
}

// TestPartialGoodsIssueTracked: a partial goods issue of the sealant
// names the batch it leaves from, which its lines keep; the goods issue
// then names batches for what is picked and not issued, and its entries
// must add up to that; the partial one's reversal gives its batch back.
func TestPartialGoodsIssueTracked(t *testing.T) {
	e := setupTracked(t)
	order := e.order(t, false, e.ofMaterial(e.sealant, "6 EA"), e.ofMaterial(e.gauge, "2 EA"))
	id, tag := e.picked(t, order, "1 6 EA", "2 2 EA")
	e.Problem(422, "inventory.batch_required", "POST", deliveries+"/"+id+":postPartialGoodsIssue", issueBody(t, part("1 2 EA", "")), tag)
	got, tag := e.partly(t, id, tag, part("1 2 EA", "L2"), part("2 1 EA", "", "G2"))
	pi := rows(t, got, "partial_goods_issues")[0]
	if lines := issueLines(t, rows(t, pi, "items")[0]) + " | " + issueLines(t, rows(t, pi, "items")[1]); lines != `1 2 L2 null | 2 1 <nil> ["G2"]` {
		t.Errorf("the partial goods issue's lines: got %s", lines)
	}
	if b := e.stockByBatch(t, e.sealant); b != "L1 10, L2 3" {
		t.Errorf("the sealant's batches: got %s, want L1 10, L2 3", b)
	}
	e.Problem(422, "shipping.issue_quantity_mismatch", "POST", deliveries+"/"+id+":postGoodsIssue",
		issueBody(t, part("1 6 EA", "L1"), part("2 1 EA", "", "G1")), tag)
	_, tag = e.issued2(t, id, tag, issueBody(t, part("1 4 EA", "L1"), part("2 1 EA", "", "G1")))
	if b, g := e.stockByBatch(t, e.sealant), e.inStock(t, e.gauge); b != "L1 6, L2 3" || g != "G3" {
		t.Errorf("after the goods issue: batches %s, gauges %s; want L1 6, L2 3 and G3", b, g)
	}
	e.unpartly(t, id, tag, 1)
	if b, g := e.stockByBatch(t, e.sealant), e.inStock(t, e.gauge); b != "L1 6, L2 5" || g != "G2 G3" {
		t.Errorf("after the partial one's reversal: batches %s, gauges %s; want L2 back to 5 and G2 in stock", b, g)
	}
}

// issued2 posts the delivery's goods issue with the body at its version.
func (e env) issued2(t *testing.T, id, tag, body string) (map[string]any, string) {
	t.Helper()
	return e.Must(200, "POST", deliveries+"/"+id+":postGoodsIssue", body, tag)
}

// TestPartialGoodsIssueDatabaseFailures: every statement of a partial
// goods issue and of its reversal fails the request, as does either
// outside a unit of work.
func TestPartialGoodsIssueDatabaseFailures(t *testing.T) {
	e := setupTracked(t)
	h := endpoints(t)
	order := e.order(t, false, e.ofMaterial(e.sealant, "4 EA"))
	id, tag := e.picked(t, order, "1 4 EA")
	body := &gen.OutboundDeliveryPartialGoodsIssue{Items: []gen.OutboundDeliveryGoodsIssueItem{
		{ItemNo: 1, Quantity: gen.Quantity{Value: "1", Unit: "EA"}, BatchNumber: gen.NewOptString("L1")}}}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "post a partial goods issue", func(ctx context.Context) error {
		_, err := h.PostOutboundDeliveryPartialGoodsIssue(ctx, body, gen.PostOutboundDeliveryPartialGoodsIssueParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
	if _, err := h.PostPartialGoodsIssue(context.Background(), uuid.MustParse(id), func(int32) error { return nil }, nil); err == nil {
		t.Error("a partial goods issue outside a unit of work: got nil error, want an error")
	}
	if _, err := h.ReversePartialGoodsIssue(context.Background(), uuid.MustParse(id), func(int32) error { return nil }, 1); err == nil {
		t.Error("a reversal outside a unit of work: got nil error, want an error")
	}
	_, tag = e.partly(t, id, tag, part("1 1 EA", "L1"))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reverse a partial goods issue", func(ctx context.Context) error {
		_, err := h.ReverseOutboundDeliveryPartialGoodsIssue(ctx, &gen.OutboundDeliveryPartialGoodsIssueReversal{GoodsIssueNo: 1},
			gen.ReverseOutboundDeliveryPartialGoodsIssueParams{ID: uuid.MustParse(id), IfMatch: tag})
		return err
	})
}
