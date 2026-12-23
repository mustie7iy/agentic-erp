package shipping_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
)

// limitOf sets Northwind's credit limit in company 2000 to the amount in
// EUR, approved by the controller, and returns the limit's id.
func (e env) limitOf(t *testing.T, amount string) string {
	t.Helper()
	l, _ := e.Must(201, "POST", "/v1/credit-limits", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "limit": {"amount": %q, "currency": "EUR"}}`,
		e.DE, e.customer, amount), "")
	e.Controller(t)
	e.Approve(t, l["pending_change_id"].(string))
	return l["id"].(string)
}

// lowered lowers the limit to the amount, which holds at once (ADR-0066,
// As built T77d).
func (e env) lowered(t *testing.T, limit, amount string) {
	t.Helper()
	_, tag := e.Must(200, "GET", "/v1/credit-limits/"+limit, "", "")
	e.Must(200, "PATCH", "/v1/credit-limits/"+limit, fmt.Sprintf(`{"limit": {"amount": %q, "currency": "EUR"}}`, amount), tag)
}

// blockedEvents are the SalesOrderCreditBlocked payloads of the order,
// each conforming to the event contract.
func (e env) blockedEvents(t *testing.T, order string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "sales", Name: "sales_order_credit_blocked"}) {
		if p["sales_order_id"] == order {
			out = append(out, p)
		}
	}
	return out
}

// shipCheck is the credit check the order's last shipping audit record
// holds, as "occasion has_limit amount limit exposure"; "-" for none.
func (e env) shipCheck(t *testing.T, order string) string {
	t.Helper()
	records := e.audits(t, order, "sales.sales_order.ship")
	c, ok := records[len(records)-1]["credit_check"].(map[string]any)
	if !ok {
		return "-"
	}
	return fmt.Sprintf("%v %v %s %s %s", c["occasion"], c["has_limit"], money(c["amount"]), money(c["limit"]), money(c["exposure"]))
}

// TestCreditCheckedAtDelivery (V063; ADR-0066, As built V063): creating
// an outbound delivery checks Northwind's credit again. Without a limit,
// and within one, the delivery is made and the order stays unblocked,
// the shipping's audit record saying what was checked. Once the limit is
// lowered below the 5.00 EUR the order still owes, the next delivery is
// created all the same and the order is blocked: audited, published as
// SalesOrderCreditBlocked at the delivery with what is open of it, and
// on the credit manager's worklist; its goods issue and a further
// delivery are refused until the block is released, after which the
// order is not checked again at a delivery.
func TestCreditCheckedAtDelivery(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.read", "credit.limit.write", "sales.order.credit_release")
	order := e.order(t, false, e.ofMaterial(e.bracket, "5 BOX"))
	e.Must(201, "POST", deliveries, e.create(order, "1 1 BOX"), "")
	if got, want := e.shipCheck(t, order), "delivery false 0.00 EUR <nil> <nil> <nil> <nil>"; got != want {
		t.Errorf("without a limit: got %s, want %s", got, want)
	}
	limit := e.limitOf(t, "10.00")
	if within, _ := e.Must(201, "POST", deliveries, e.create(order, "1 1 BOX"), ""); within["sales_order_credit_blocked"] != nil {
		t.Errorf("sales_order_credit_blocked within the limit: got %v, want absent", within["sales_order_credit_blocked"])
	}
	if got, want := e.shipCheck(t, order), "delivery true 5.00 EUR 10.00 EUR 0.00 EUR"; got != want {
		t.Errorf("within the limit: got %s, want %s (the 5 BOX not billed, the exposure without them)", got, want)
	}
	e.lowered(t, limit, "4.00")
	d, tag := e.Must(201, "POST", deliveries, e.create(order, "1 1 BOX"), "")
	if d["sales_order_credit_blocked"] != true {
		t.Errorf("sales_order_credit_blocked in the answer: got %v, want true", d["sales_order_credit_blocked"])
	}
	if got, _ := e.Must(200, "GET", deliveries+"/"+d["id"].(string), "", ""); got["sales_order_credit_blocked"] != nil {
		t.Errorf("sales_order_credit_blocked read later: got %v, want absent", got["sales_order_credit_blocked"])
	}
	o, otag := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	if o["credit_block"] != "blocked" {
		t.Fatalf("over the limit: got credit_block %v, want blocked", o["credit_block"])
	}
	events := e.blockedEvents(t, order)
	if len(events) != 1 {
		t.Fatalf("SalesOrderCreditBlocked: got %d, want 1", len(events))
	}
	ev := events[0]
	if got, want := fmt.Sprint(ev["occasion"], " ", money(ev["checked_amount"]), " ", money(ev["limit"]), " ", money(ev["exposure"]), " ",
		money(ev["gross_amount"])), "delivery 5.00 EUR 4.00 EUR 0.00 EUR 5.00 EUR"; got != want {
		t.Errorf("the event: got %s, want %s", got, want)
	}
	checks := e.audits(t, order, "sales.sales_order.check_credit")
	if len(checks) != 1 || checks[0]["outbound_delivery_id"] != d["id"] || checks[0]["credit_block"] != "blocked" {
		t.Errorf("the block's audit record: got %v, want one naming delivery %v, blocked", checks, d["id"])
	}
	page, _ := e.Must(200, "GET", "/v1/credit-block-worklist?legal_entity_id="+e.DE.String(), "", "")
	if items := rows(t, page, "items"); len(items) != 1 || items[0]["sales_order_id"] != order || money(items[0]["gross_amount"]) != "5.00 EUR" {
		t.Errorf("the worklist: got %v, want the order at 5.00 EUR", items)
	}
	id := d["id"].(string)
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 1 BOX"), tag)
	e.Problem(409, "sales.order_credit_blocked", "POST", deliveries+"/"+id+":postGoodsIssue", "", tag)
	e.Problem(409, "sales.order_credit_blocked", "POST", deliveries, e.create(order, "1 1 BOX"), "")
	e.Must(200, "POST", "/v1/sales-orders/"+order+":releaseCreditBlock", "", otag)
	e.issued(t, id, tag)
	e.Must(201, "POST", deliveries, e.create(order, "1 1 BOX"), "")
	if got := e.shipCheck(t, order); got != "-" {
		t.Errorf("a released order's delivery: got the check %s, want none", got)
	}
	after, _ := e.Must(200, "GET", "/v1/sales-orders/"+order, "", "")
	if after["credit_block"] != "released" || len(e.blockedEvents(t, order)) != 1 {
		t.Errorf("after the release: got %v with %d events, want released and the one event", after["credit_block"], len(e.blockedEvents(t, order)))
	}
}

// TestCreditCheckAtDeliveryFailures: a delivery that blocks its order
// over Northwind's limit fails with each of its database statements
// failing in turn, the check's and the block's among them; each call's
// transaction is rolled back, so nothing is left behind.
func TestCreditCheckAtDeliveryFailures(t *testing.T) {
	e := setupWith(t, valued, "credit.limit.write")
	order := uuid.MustParse(e.order(t, false, e.ofMaterial(e.bracket, "5 BOX")))
	e.limitOf(t, "1.00")
	h := endpoints(t)
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "create a delivery that blocks", func(ctx context.Context) error {
		_, err := h.CreateOutboundDelivery(ctx, &gen.OutboundDeliveryCreate{SalesOrderID: order, PlantID: e.p1, StorageLocationID: e.s1},
			gen.CreateOutboundDeliveryParams{})
		return err
	})
	o, _ := e.Must(200, "GET", "/v1/sales-orders/"+order.String(), "", "")
	if o["credit_block"] != "none" || len(e.blockedEvents(t, order.String())) != 0 {
		t.Errorf("after the calls, each rolled back: got %v with %d events, want none and none", o["credit_block"], len(e.blockedEvents(t, order.String())))
	}
}
