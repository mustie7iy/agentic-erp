package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The round trips of the stock module's shipping forms (PO 2026-12-16,
// ADR-0052 As built 2026-12-16): an outbound delivery made for an order,
// picked, issued in part and the part reversed, issued and the issue
// reversed, cancelled, released from its trade compliance block, closed
// short and its receipt confirmed. Each form a person types into is sent
// wrong once and then right; a decision with nothing to type (a button)
// has no wrong input, and its ledger row waives the refusal.

// deliveryHeld is the outbound delivery as the API holds it: its status,
// picking status and "picked/quantity open" of each item, then the named
// fields, "name=value" (of an object its status, received_date and
// signed_by), its partial goods issues "issue n of q, reversed or not"
// each.
func deliveryHeld(t *testing.T, s stack, id string, names ...string) string {
	t.Helper()
	code, body := apiRead(t, s, s.ten.Human, "/v1/outbound-deliveries/"+id)
	if code != 200 {
		return fmt.Sprintf("status=%d", code)
	}
	out := []string{fmt.Sprint(body["status"]), fmt.Sprint(body["picking_status"])}
	items, _ := body["items"].([]any) // a delivery delivers its items
	for _, it := range items {
		m, _ := it.(map[string]any)
		q, _ := m["quantity"].(map[string]any)
		p, _ := m["picked_quantity"].(map[string]any)
		o, _ := m["open_quantity"].(map[string]any)
		out = append(out, fmt.Sprintf("%v/%v open %v", p["value"], q["value"], o["value"]))
	}
	for _, n := range names {
		v := body[n]
		if m, ok := v.(map[string]any); ok { // a trade compliance's status, a receipt's day and signature
			var parts []string
			for _, k := range []string{"status", "received_date", "signed_by"} {
				if m[k] != nil {
					parts = append(parts, fmt.Sprint(m[k]))
				}
			}
			v = strings.Join(parts, " ")
		}
		out = append(out, fmt.Sprintf("%s=%v", n, v))
	}
	partials, _ := body["partial_goods_issues"].([]any) // none until one is posted
	for _, pi := range partials {
		m, _ := pi.(map[string]any)
		its, _ := m["items"].([]any) // a partial goods issue issues its items
		for _, it := range its {
			q, _ := it.(map[string]any)["quantity"].(map[string]any)
			out = append(out, fmt.Sprintf("issue %v of %v, reversed %v", m["goods_issue_no"], q["value"], m["reversal_date"] != nil))
		}
	}
	return strings.Join(out, " ")
}

// deliveriesOf are the order's outbound deliveries as the API holds them,
// each as deliveryHeld gives it, in the API's order (the latest first).
func deliveriesOf(t *testing.T, s stack, order uuid.UUID, names ...string) string {
	t.Helper()
	var out []string
	for _, d := range apiItems(t, s, s.ten.Human, "/v1/outbound-deliveries?sales_order_id="+order.String()) {
		out = append(out, deliveryHeld(t, s, fmt.Sprint(d["id"]), names...))
	}
	return strings.Join(out, "; ")
}

// TestRoundTripsOfAnOutboundDelivery: the first order's delivery picked
// (refused first for a quantity that is no number), two of it issued in
// part (refused first the same way) and the part reversed, then issued
// whole and the issue reversed (buttons).
func TestRoundTripsOfAnOutboundDelivery(t *testing.T) {
	endToEnd(t)
	s := newOutbound(t)
	v := visiting(t, s.stack)
	doc := outboundPage(s.doc)
	held := func(names ...string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return deliveryHeld(t, s.stack, s.doc.String(), names...) }
	}
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/pick", page: doc, form: "outbound-pick",
		wrong: map[string]string{"quantity": "five"}, field: "quantity", right: map[string]string{"quantity": "5"},
		read: held(), want: "created picked 5/5 open 5", done: "The picked quantities were recorded.",
		shown: []string{"5 EA"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/partial", page: doc + "/partial", form: "outbound-partial-form", press: "outbound-partial-submit",
		wrong: map[string]string{"quantity": "two"}, field: "quantity", right: map[string]string{"quantity": "2"},
		read: held(), want: "created picked 5/5 open 3 issue 1 of 2, reversed false", done: "The partial goods issue was posted.", detail: doc,
		shown: []string{"3 EA"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/reverse-partial", page: doc, form: "outbound-reverse-partial-1",
		read: held(), want: "created picked 5/5 open 3 issue 1 of 2, reversed true", done: "The partial goods issue was reversed.",
		shown: []string{"Reversal document"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/goods-issue", page: doc, form: "outbound-issue",
		read: held(), want: "goods_issued picked 5/5 open 0 issue 1 of 2, reversed true", done: "The goods issue was posted.",
		shown: []string{"5 EA"}, list: "/outbound-deliveries?status=goods_issued", listed: []string{"Northwind Traders"}})
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/reverse", page: doc, form: "outbound-reverse",
		read: held(), want: "goods_issue_reversed picked 5/5 open 0 issue 1 of 2, reversed true", done: "The goods issue was reversed.",
		shown: []string{"5 EA"}, list: "/outbound-deliveries?status=goods_issue_reversed", listed: []string{"Northwind Traders"}})
}

// TestRoundTripsOfOutboundDecisions: a delivery made for the second order
// (refused first for a quantity that is no number), cancelled (refused
// first without its reason); another made at a plant a trade compliance
// service screens, released from its block (a button), picked and issued
// in part, closed short (refused first for a reason that is no code) and
// its receipt confirmed (refused first without the day received).
func TestRoundTripsOfOutboundDecisions(t *testing.T) {
	endToEnd(t)
	s := newOutbound(t)
	v := visiting(t, s.stack)
	held := func(names ...string) func(t *testing.T) string {
		return func(t *testing.T) string { t.Helper(); return deliveriesOf(t, s.stack, s.fresh, names...) }
	}
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/new", page: deliverOrder(s.fresh), form: "outbound-form", press: "outbound-submit",
		wrong: map[string]string{"quantity": "two"}, field: "quantity", right: map[string]string{"quantity": "2"},
		read: held(), want: "created not_picked 0/2 open 2", done: "The outbound delivery was created.",
		shown: []string{"2 EA"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
	made := apiItems(t, s.stack, s.ten.Human, "/v1/outbound-deliveries?sales_order_id="+s.fresh.String())
	if len(made) != 1 {
		t.Fatalf("the second order's deliveries: got %d, want the one made", len(made))
	}
	first := "/outbound-deliveries/" + fmt.Sprint(made[0]["id"])
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/cancel", page: first, form: "outbound-cancel",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Customer collects"},
		read: held("cancellation_reason"), want: "cancelled not_picked 0/2 open 0 cancellation_reason=Customer collects", done: "The delivery was cancelled.",
		shown: []string{"Customer collects"}, list: "/outbound-deliveries?status=cancelled", listed: []string{"Northwind Traders"}})

	pgtest.Exec(t, `INSERT INTO integration.connector (tenant_id, id, kind, name, settings, status, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), 'gts', 'Trade compliance', '{"adapter": "standin", "base_url": "https://gts.example", "plants": {"2000": ["P100"]}}',
		'active', $2, $2)`, s.ten.ID, s.ten.Human.ID)
	o := fmt.Sprintf(`{"sales_order_id": %q, "plant_id": %q, "storage_location_id": %q}`, s.fresh, made[0]["plant_id"], made[0]["storage_location_id"])
	second := apiSend(t, s.stack, s.ten.Human, 201, "/v1/outbound-deliveries", o, "")
	id := fmt.Sprint(second["id"])
	page, path := "/outbound-deliveries/"+id, "/v1/outbound-deliveries/"+id
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/release", page: page, form: "outbound-release",
		read: held("trade_compliance"),
		want: "created not_picked 0/5 open 5 trade_compliance=released; cancelled not_picked 0/2 open 0 trade_compliance=<nil>", done: "The trade compliance block was released.",
		shown: []string{"5 EA"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
	// Five picked, three of them issued, and the picking recorded down to
	// those three: the delivery is closed short at what was issued.
	for _, step := range []struct{ action, quantity string }{{"pick", "5"}, {"postPartialGoodsIssue", "3"}, {"pick", "3"}} {
		apiSend(t, s.stack, s.ten.Human, 200, path+":"+step.action, `{"items": [{"item_no": 1, "quantity": {"value": "`+step.quantity+`", "unit": "EA"}}]}`,
			versionOf(t, s.stack, s.ten.Human, path))
	}
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/close-short", page: page, form: "outbound-close-short",
		wrong: map[string]string{"reason_code": "NO WAY", "comment": "Two went missing"}, field: "reason_code", right: map[string]string{"reason_code": "TRUCK"},
		read: held("shortfall_reason_code", "shortfall_note"),
		want: "closed_short partly_picked 3/5 open 0 shortfall_reason_code=TRUCK shortfall_note=Two went missing issue 1 of 3, reversed false; " +
			"cancelled not_picked 0/2 open 0 shortfall_reason_code=<nil> shortfall_note=<nil>", done: "The delivery was closed short.",
		shown: []string{"Truck full", "Two went missing"}, list: "/outbound-deliveries?status=closed_short", listed: []string{"Northwind Traders"}})
	// Received on its goods issue's day, the company's today, which the
	// API takes as the earliest and the latest day (never the UTC day).
	_, d := apiRead(t, s.stack, s.ten.Human, path)
	partials, _ := d["partial_goods_issues"].([]any) // the closure kept its partial goods issue
	if len(partials) != 1 {
		t.Fatalf("the delivery closed short: got partial goods issues %v, want the one posted", d["partial_goods_issues"])
	}
	partial, _ := partials[0].(map[string]any) // a partial goods issue is an object
	issued := fmt.Sprint(partial["goods_issue_date"])
	roundTrip(t, v, trip{route: "POST /outbound-deliveries/{id}/proof-of-delivery", page: page, form: "outbound-proof",
		wrong: map[string]string{"date": "", "signed_by": "Jo Receiver"}, field: "date", right: map[string]string{"date": issued},
		read: held("proof_of_delivery"),
		want: "closed_short partly_picked 3/5 open 0 proof_of_delivery=" + issued + " Jo Receiver issue 1 of 3, reversed false; " +
			"cancelled not_picked 0/2 open 0 proof_of_delivery=<nil>", done: "The customer's receipt was recorded.",
		shown: []string{"Jo Receiver"}, list: "/outbound-deliveries", listed: []string{"Northwind Traders"}})
}
