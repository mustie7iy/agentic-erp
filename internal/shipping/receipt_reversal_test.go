package shipping_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/sales"
)

// A return receipt reversed (V432; ADR-0083 As built V432), through the
// API: what it received is no longer received, and what it put into
// stock comes out again by a 654 at the value its 653 put in.

// receiptsOf is the path of the returns order's receipts.
func receiptsOf(returns string) string { return returnsOrders + "/" + returns + "/receipts" }

// reversing is the path that reverses the receipt.
func reversing(returns, receipt string) string {
	return receiptsOf(returns) + "/" + receipt + ":reverse"
}

// returnsTag is the returns order's ETag.
func (e env) returnsTag(t *testing.T, returns string) string {
	t.Helper()
	_, tag := e.Must(200, "GET", returnsOrders+"/"+returns, "", "")
	return tag
}

// receivedOf is what is received of each of the returns order's items.
func (e env) receivedOf(t *testing.T, returns string) []string {
	t.Helper()
	r, _ := e.Must(200, "GET", returnsOrders+"/"+returns, "", "")
	var out []string
	for _, it := range rows(t, r, "items") {
		out = append(out, fmt.Sprint(it["received_quantity"].(map[string]any)["value"]))
	}
	return out
}

// TestReturnReceiptReversed: a receipt of 2 boxes of the bracket into S1
// at 80.00 EUR and a free-text item is reversed at the returns order's
// version: a 654 referencing the returns order takes the 2 boxes out at
// 80.00, its WA entry debiting the cost of goods sold again; nothing is
// received any more, and the receipt, its list and ReturnReceiptReversed
// name the reversal. It is reversed once, at the version read, and only
// as a receipt of its own returns order; the 654 is no person's to
// reverse. Received again, the boxes go back at 80.00, the cost the
// reversal gave the goods issue's pool again.
func TestReturnReceiptReversed(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"), e.freeText())
	d, _ := e.shipped(t, order, "1 5 BOX")
	day := d["goods_issue_date"].(string)
	e.Must(201, "POST", "/v1/sales-orders/"+order+"/deliveries", `{"delivery_date": "2026-01-02", "items": [{"item_no": 2, "quantity": {"value": "1", "unit": "EA"}}]}`, "")
	doc := e.posted(t, order)
	ret, number := e.returning(t, doc, "1 2 BOX", "2 1 EA")
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 2 BOX", at(e.s1)), received("2 1 EA", nil)), "")
	id := c["id"].(string)
	tag := e.returnsTag(t, ret)
	e.Problem(412, "request.version_mismatch", "POST", reversing(ret, id), "", `"1"`)
	e.Problem(404, "request.not_found", "POST", reversing(ret, uuid.NewString()), "", tag)

	got, _ := e.Must(200, "POST", reversing(ret, id), "", tag)
	md, mdTag := e.Must(200, "GET", "/v1/material-documents/"+got["reversal_material_document_id"].(string), "", "")
	line := rows(t, md, "lines")[0]
	if g, w := fmt.Sprintf("%v %v %v %v %v %v %s", got["reversal_date"], md["number"], md["movement_type"], md["reference"], md["reversal_of_id"],
		line["quantity"].(map[string]any)["value"], money(line["amount"])),
		fmt.Sprintf("%v %v 654 %s %v -40 -80.00 EUR", md["posting_date"], got["reversal_material_document_number"], number, c["material_document_id"]); g != w {
		t.Errorf("the 654: got %s, want %s", g, w)
	}
	cogs, stock := e.Account(t, "2000", "519000"), e.Account(t, "2000", "150000")
	if g, w := e.entryLines(t, md["journal_entry_id"].(string)), sorted(fmt.Sprintf("%s 80.00 EUR", cogs), fmt.Sprintf("%s -80.00 EUR", stock)); !slices.Equal(g, w) {
		t.Errorf("the 654's entry: got %v, want %v (the cost of goods sold debited, the stock credited)", g, w)
	}
	if v := e.valuationOf(t, e.bracket); v != "100 200.00 EUR" {
		t.Errorf("the bracket's valuation: got %s, want 100 200.00 EUR, as after the goods issue", v)
	}
	if g := e.receivedOf(t, ret); !slices.Equal(g, []string{"0", "0"}) {
		t.Errorf("what is received: got %v, want [0 0]", g)
	}
	page, _ := e.Must(200, "GET", receiptsOf(ret), "", "")
	if listed := rows(t, page, "items")[0]; listed["reversal_material_document_id"] != got["reversal_material_document_id"] {
		t.Errorf("the listed receipt: got %v, want it naming the 654", listed)
	}
	ev := e.reversedEvent(t, id)
	if g, w := fmt.Sprintf("%v %v %v", ev["material_document_number"], ev["reversal_date"], len(ev["items"].([]any))),
		fmt.Sprintf("%v %v 2", got["reversal_material_document_number"], got["reversal_date"]); g != w {
		t.Errorf("ReturnReceiptReversed: got %s, want %s", g, w)
	}

	e.Problem(409, "sales.receipt_reversed", "POST", reversing(ret, id), "", e.returnsTag(t, ret))
	other, _ := e.returning(t, doc, "1 1 BOX")
	e.Problem(404, "request.not_found", "POST", reversing(other, id), "", e.returnsTag(t, other))
	e.Problem(409, "inventory.cannot_reverse_reversal", "POST", "/v1/material-documents/"+md["id"].(string)+":reverse", "", mdTag)
	again, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 2 BOX", at(e.s1))), "")
	if g := money(rows(t, again, "items")[0]["cost"]); g != "80.00 EUR" {
		t.Errorf("the boxes received again: got %s, want 80.00 EUR", g)
	}
}

// reversedEvent is the ReturnReceiptReversed payload of the receipt,
// conforming to the event contract.
func (e env) reversedEvent(t *testing.T, receipt string) map[string]any {
	t.Helper()
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: "return_receipt_reversed"}) {
		if p["receipt_id"] == receipt {
			return p
		}
	}
	t.Fatalf("no ReturnReceiptReversed of receipt %s", receipt)
	return nil
}

// creditable is valued with the credit memos' journal range, so a credit
// memo request posts (and, cancelled, is reversed).
func creditable(c *config.Config) {
	valued(c)
	for _, y := range fixture.Years() {
		c.NumberRanges = append(c.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_dg", FiscalYear: y, First: 100000, Last: 999999})
	}
}

// TestReturnReceiptReversalRefused: a receipt whose boxes a credit memo
// request credits is not reversed until the request is declined, or once
// posted cancelled (V307: a cancelled request holds nothing back); one
// whose oil left the stock since is refused by inventory, and nothing
// moves; a receipt of a free-text item alone posts nothing, its
// reversal neither.
func TestReturnReceiptReversalRefused(t *testing.T) {
	e := setupWith(t, creditable, "sales.credit_memo_request.write", "sales.credit_memo_request.approve")
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"), e.freeText())
	d, _ := e.shipped(t, order, "1 5 BOX")
	day := d["goods_issue_date"].(string)
	e.Must(201, "POST", "/v1/sales-orders/"+order+"/deliveries", `{"delivery_date": "2026-01-02", "items": [{"item_no": 2, "quantity": {"value": "1", "unit": "EA"}}]}`, "")
	doc := e.posted(t, order)
	ret, _ := e.returning(t, doc, "1 2 BOX", "2 1 EA")
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 2 BOX", at(e.s1))), "")
	free, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("2 1 EA", nil)), "")

	request, requestTag := e.Must(201, "POST", "/v1/credit-memo-requests", mustJSON(t, map[string]any{"billing_document_id": doc, "returns_order_id": ret}), "")
	m := e.Problem(409, "sales.receipt_credited", "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))
	if !strings.Contains(fmt.Sprint(m["detail"]), "leaves 0 BOX received") {
		t.Errorf("the refusal: got %v, want it naming what stays received", m["detail"])
	}
	e.Must(200, "POST", "/v1/credit-memo-requests/"+request["id"].(string)+":decline", `{"reason": "Received in error"}`, requestTag)
	posted, tag := e.Must(201, "POST", "/v1/credit-memo-requests", mustJSON(t, map[string]any{"billing_document_id": doc, "returns_order_id": ret}), "")
	path := "/v1/credit-memo-requests/" + posted["id"].(string)
	_, tag = e.Must(200, "POST", path+":release", "", tag)
	_, tag = e.Must(200, "POST", path+":post", "", tag)
	e.Problem(409, "sales.receipt_credited", "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))
	e.Must(200, "POST", path+":cancel", `{"reason": "Received in error"}`, tag)
	e.Must(200, "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))

	got, _ := e.Must(200, "POST", reversing(ret, free["id"].(string)), "", e.returnsTag(t, ret))
	if _, ok := got["reversal_material_document_id"]; ok || got["reversal_date"] == nil {
		t.Errorf("the free-text receipt's reversal: got %v, want a date and no material document", got)
	}
	if g := e.receivedOf(t, ret); !slices.Equal(g, []string{"0", "0"}) {
		t.Errorf("what is received: got %v, want [0 0]", g)
	}

	oil := e.material(t, "Cutting oil", "trading_good")
	e.value(t, oil, "3000", "moving_average", "0.01")
	e.stocked(t, oil, "3", "3.00")
	sold := e.order(t, false, e.ofMaterial(oil, "3 EA"))
	shipped, _ := e.shipped(t, sold, "1 3 EA")
	back, _ := e.returning(t, e.posted(t, sold), "1 3 EA")
	r, _ := e.Must(201, "POST", receiptsOf(back), receipt(t, shipped["goods_issue_date"].(string), received("1 3 EA", at(e.s1))), "")
	e.shipped(t, e.order(t, false, e.ofMaterial(oil, "2 EA")), "1 2 EA")
	before := e.valuationOf(t, oil)
	e.Problem(409, "inventory.insufficient_stock", "POST", reversing(back, r["id"].(string)), "", e.returnsTag(t, back))
	if v := e.valuationOf(t, oil); v != before || !slices.Equal(e.receivedOf(t, back), []string{"3"}) {
		t.Errorf("after the refusal: got %s and %v received, want %s and 3", v, e.receivedOf(t, back), before)
	}
}

// TestReturnReceiptOfADeliveryReversed: a receipt naming the delivery it
// returns (V433), reversed, no longer counts against what the delivery
// delivered or its cost: the delivery's 3 cans go back again, at its
// 3.00.
func TestReturnReceiptOfADeliveryReversed(t *testing.T) {
	e := setup(t)
	oil := e.material(t, "Cutting oil", "trading_good")
	e.value(t, oil, "3000", "moving_average", "0.01")
	e.stocked(t, oil, "3", "3.00")
	order := e.order(t, false, e.ofMaterial(oil, "6 EA"))
	first, _ := e.shipped(t, order, "1 3 EA")
	e.stocked(t, oil, "3", "6.00")
	e.shipped(t, order, "1 3 EA")
	day := first["goods_issue_date"].(string)
	ret, _ := e.returning(t, e.posted(t, order), "1 6 EA")
	d1 := e.salesDeliveries(t, order)[first["id"]]
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 2 EA", naming(d1, at(e.s1)))), "")
	e.Must(200, "POST", reversing(ret, c["id"].(string)), "", e.returnsTag(t, ret))
	got, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, day, received("1 3 EA", naming(d1, at(e.s1)))), "")
	if g := money(rows(t, got, "items")[0]["cost"]); g != "3.00 EUR" {
		t.Errorf("the delivery's 3 cans: got %s, want 3.00 EUR, all its goods issue took", g)
	}
}

// TestReturnReceiptReversalRacesACredit: a receipt's reversal and a
// credit memo request for its returns order wait for one another on the
// returns order's lock, so one of them wins and the other is refused: a
// request for goods the reversal took back, or a reversal of goods the
// request credits.
func TestReturnReceiptReversalRacesACredit(t *testing.T) {
	e := setupWith(t, valued, "sales.credit_memo_request.write")
	order := e.order(t, false, e.ofMaterial(e.bracket, "2 BOX"))
	d, _ := e.shipped(t, order, "1 2 BOX")
	doc := e.posted(t, order)
	ret, _ := e.returning(t, doc, "1 2 BOX")
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, d["goods_issue_date"].(string), received("1 2 BOX", at(e.s1))), "")
	h := salesEndpoints(t)
	returns, id := uuid.MustParse(ret), uuid.MustParse(c["id"].(string))
	a, b := apitest.Race(t, e.Tenant, e.Tenant.Human, e.Tenant.Human, func(ctx context.Context) error {
		_, _, err := h.ReverseReceipt(ctx, returns, id, func(int32) error { return nil })
		return err
	}, func(ctx context.Context) error {
		billing := uuid.MustParse(doc)
		_, err := h.RequestCredit(ctx, sales.CreditInput{Kind: sales.CreditRequest, BillingDocumentID: &billing, ReturnsOrderID: &returns})
		return err
	})
	switch {
	case a == nil && problem.From(b).Code == "sales.nothing_to_credit", b == nil && problem.From(a).Code == "sales.receipt_credited":
	default:
		t.Errorf("the reversal and the request: got %v and %v, want one done and the other refused", a, b)
	}
}

// TestReturnReceiptReversalDatabaseFailures: every database statement of
// a receipt's reversal that fails fails it; sales' ReverseReceipt and
// inventory's ReverseForReturn run in a request, and the latter reverses
// a 653 alone.
func TestReturnReceiptReversalDatabaseFailures(t *testing.T) {
	e := setup(t)
	order := e.order(t, false, e.ofMaterial(e.bracket, "2 BOX"))
	d, _ := e.shipped(t, order, "1 2 BOX")
	ret, _ := e.returning(t, e.posted(t, order), "1 2 BOX")
	c, _ := e.Must(201, "POST", receiptsOf(ret), receipt(t, d["goods_issue_date"].(string), received("1 2 BOX", at(e.s1))), "")
	h := salesEndpoints(t)
	returns, id := uuid.MustParse(ret), uuid.MustParse(c["id"].(string))
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "reverse a return receipt", func(ctx context.Context) error {
		_, _, err := h.ReverseReceipt(ctx, returns, id, func(int32) error { return nil })
		return err
	})
	if _, _, err := h.ReverseReceipt(context.Background(), returns, id, func(int32) error { return nil }); err == nil {
		t.Error("ReverseReceipt outside a request: got no error, want one")
	}

	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	inv := app.Inventory(app.Config{Pages: pages, Now: time.Now})
	if _, err := inv.ReverseForReturn(context.Background(), uuid.MustParse(c["material_document_id"].(string)), "RO1"); err == nil {
		t.Error("outside a request: got no error, want one")
	}
	err = e.inRequest(t, func(ctx context.Context) error {
		_, err := inv.ReverseForReturn(ctx, uuid.MustParse(d["material_document_id"].(string)), "RO1")
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "no customer's return to reverse") {
		t.Errorf("a goods issue: got %v, want it refused", err)
	}
}
