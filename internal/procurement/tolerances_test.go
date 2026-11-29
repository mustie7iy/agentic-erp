package procurement_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Delivery tolerances on a purchase order item (S1e3, ADR-0082 As built
// S1e3): the over-delivery tolerance bounds its receipts, and received to
// within the under-delivery tolerance the item is delivered completely,
// nothing of it open, while the order stays released for its invoices.

// setupTolerances is setup with company 2000's default tolerances: 10%
// over and 5% under.
func setupTolerances(t *testing.T) env {
	t.Helper()
	return setupWith(t, func(doc *config.Config) {
		co := doc.Company("2000")
		co.OverDeliveryPercent, co.UnderDeliveryPercent = 10, 5
	})
}

// deliveryOf is an order item's tolerances and delivery as the order's
// read gives them.
func deliveryOf(t *testing.T, order map[string]any, i int) map[string]any {
	t.Helper()
	it := orderItem(t, order, i)
	return map[string]any{"over_delivery_pct": it["over_delivery_pct"], "under_delivery_pct": it["under_delivery_pct"],
		"delivery_completed": it["delivery_completed"], "open_quantity": it["open_quantity"].(map[string]any)["value"],
		"received_quantity": it["received_quantity"].(map[string]any)["value"]}
}

func TestDeliveryTolerances(t *testing.T) {
	e := setupTolerances(t)
	o := e.order(t, items(item(e.office, "10", "EA", "2.50", "EUR", ""),
		item(e.office, "10", "EA", "2.50", "EUR", `, "over_delivery_pct": "0", "under_delivery_pct": "0"`)), "")
	path := "/v1/purchase-orders/" + id(o)
	want(t, "an item taking the company's tolerances", deliveryOf(t, o, 0), map[string]any{"over_delivery_pct": "10", "under_delivery_pct": "5",
		"delivery_completed": false, "open_quantity": "10", "received_quantity": "0"})
	want(t, "an item giving its own", deliveryOf(t, o, 1), map[string]any{"over_delivery_pct": "0", "under_delivery_pct": "0",
		"delivery_completed": false, "open_quantity": "10"})
	e.act(t, path, "release", "")
	steps := []struct {
		name, receipt string
		first, second map[string]any // the items after it
		completed     bool           // the order's delivery_completed
	}{
		{"short of the tolerance", "1:9:EA", map[string]any{"delivery_completed": false, "open_quantity": "1", "received_quantity": "9"},
			map[string]any{"delivery_completed": false, "open_quantity": "10"}, false},
		{"within the tolerance", "1:0.5:EA", map[string]any{"delivery_completed": true, "open_quantity": "0", "received_quantity": "9.5"},
			map[string]any{"delivery_completed": false}, false},
		{"the other in full", "2:10:EA", map[string]any{"delivery_completed": true}, map[string]any{"delivery_completed": true, "open_quantity": "0"}, true},
		{"over, within its tolerance", "1:1.5:EA", map[string]any{"delivery_completed": true, "open_quantity": "0", "received_quantity": "11"},
			map[string]any{"delivery_completed": true}, true},
	}
	var last map[string]any
	for _, s := range steps {
		code, gr := e.receipt(t, id(o), s.receipt)
		if code != 201 {
			t.Fatalf("%s: receipt status: got %d %v, want 201", s.name, code, gr)
		}
		last = gr
		order, _ := e.Must(200, "GET", path, "", "")
		want(t, s.name+": the first item", deliveryOf(t, order, 0), s.first)
		want(t, s.name+": the second item", deliveryOf(t, order, 1), s.second)
		want(t, s.name+": the order", order, map[string]any{"delivery_completed": s.completed, "status": "released"})
	}
	// Beyond the over-delivery tolerance nothing is received, completed
	// or not.
	for name, line := range map[string]string{"the first beyond its 10%": "1:0.000001:EA", "the second beyond its 0%": "2:0.000001:EA"} {
		t.Run(name, func(t *testing.T) {
			code, m := e.receipt(t, id(o), line)
			if code != 409 || m["code"] != "procurement.over_delivery" {
				t.Errorf("receipt: got %d %v, want 409 procurement.over_delivery", code, m)
			}
		})
	}
	// Completion is read from what is received: reversing the 1.5 and
	// the 0.5 opens the first item again, and the order with it.
	gr, tag := e.Must(200, "GET", "/v1/goods-receipts/"+id(last), "", "")
	e.Must(200, "POST", "/v1/goods-receipts/"+id(gr)+":reverse", `{"posting_date": "2026-03-16"}`, tag)
	order, _ := e.Must(200, "GET", path, "", "")
	want(t, "the 1.5 reversed", deliveryOf(t, order, 0), map[string]any{"delivery_completed": true, "received_quantity": "9.5"})
	var half string
	pgtest.Scan(t, `SELECT m.id::text FROM procurement.goods_movement m JOIN procurement.goods_movement_item i ON i.tenant_id = m.tenant_id
		AND i.goods_movement_id = m.id WHERE i.purchase_order_id = $1 AND i.quantity = 0.5`, []any{id(o)}, &half)
	gr, tag = e.Must(200, "GET", "/v1/goods-receipts/"+half, "", "")
	e.Must(200, "POST", "/v1/goods-receipts/"+id(gr)+":reverse", `{"posting_date": "2026-03-16"}`, tag)
	order, _ = e.Must(200, "GET", path, "", "")
	want(t, "the 0.5 reversed", deliveryOf(t, order, 0), map[string]any{"delivery_completed": false, "open_quantity": "1", "received_quantity": "9"})
	want(t, "the order opened again", order, map[string]any{"delivery_completed": false})
}

// TestDeliveryToleranceWrites: a person sets the tolerances on the
// order's write, a draft's update or a released order's change (If-Match
// on both), each 0 to 100.
func TestDeliveryToleranceWrites(t *testing.T) {
	e := setup(t)
	for name, pct := range map[string]string{"above 100": "100.5", "below 0": "-1", "seven decimals": "5.0000001"} {
		t.Run(name, func(t *testing.T) {
			e := e.in(t)
			m := e.Problem(422, "procurement.invalid_tolerance", "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q,
				"currency": "EUR", "order_date": "2026-03-10", "items": %s}`, e.DE, e.Supplier,
				items(item(e.office, "1", "EA", "1.00", "EUR", `, "under_delivery_pct": "`+pct+`"`))), "")
			if fields := m["errors"].([]any); fields[0].(map[string]any)["field"] != "items[0].under_delivery_pct" {
				t.Errorf("field: got %v, want items[0].under_delivery_pct", fields)
			}
		})
	}
	o := e.order(t, items(item(e.office, "10", "EA", "2.50", "EUR", "")), "")
	path := "/v1/purchase-orders/" + id(o)
	want(t, "the company's default, none configured", orderItem(t, o, 0), map[string]any{"under_delivery_pct": "0", "over_delivery_pct": "0"})
	_, tag := e.Must(200, "GET", path, "", "")
	upd, _ := e.Must(200, "PATCH", path, `{"items": `+items(item(e.office, "10", "EA", "2.50", "EUR", `, "item_no": 1, "under_delivery_pct": "2.5"`))+`}`, tag)
	want(t, "the draft updated", orderItem(t, upd, 0), map[string]any{"under_delivery_pct": "2.5"})
	e.act(t, path, "release", "")
	// A change that leaves the tolerance out keeps the item's; one that
	// gives it sets it.
	kept := e.submitted(t, path, items(item(e.office, "10", "EA", "2.40", "EUR", "")))
	want(t, "the change keeping it", orderItem(t, kept, 0), map[string]any{"under_delivery_pct": "2.5"})
	set := e.submitted(t, path, items(item(e.office, "10", "EA", "2.40", "EUR", `, "under_delivery_pct": "20"`)))
	want(t, "the change setting it", set, map[string]any{"status": "applied"})
	order, _ := e.Must(200, "GET", path, "", "")
	want(t, "the order changed", orderItem(t, order, 0), map[string]any{"under_delivery_pct": "20"})
	if code, gr := e.receipt(t, id(o), "1:8:EA"); code != 201 {
		t.Fatalf("receipt: got %d %v, want 201", code, gr)
	}
	order, _ = e.Must(200, "GET", path, "", "")
	want(t, "8 of 10 within 20%", deliveryOf(t, order, 0), map[string]any{"delivery_completed": true, "open_quantity": "0"})
}

// TestChangeProposedBeforeTolerance: an order change whose items were
// proposed before the under-delivery tolerance existed shows none on its
// items and, applied, keeps the order item's.
func TestChangeProposedBeforeTolerance(t *testing.T) {
	e := setupTolerances(t) // the company's 5%: the added item takes none, not the default
	o := e.order(t, items(item(e.office, "10", "EA", "2.50", "EUR", `, "under_delivery_pct": "2"`)), "")
	path := "/v1/purchase-orders/" + id(o)
	e.act(t, path, "release", "")
	cpath, _ := e.draftChange(t, path, items(item(e.office, "9", "EA", "2.50", "EUR", ""), item(e.office, "1", "EA", "1.00", "EUR", "")))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_change SET proposed = jsonb_set(proposed, '{items}',
		(SELECT jsonb_agg(i - 'under_delivery_pct' ORDER BY (i->>'item_no')::int) FROM jsonb_array_elements(proposed->'items') i)),
		version = version + 1 WHERE id = $1`, cpath[len(path+"/changes/"):])
	ch, tag := e.Must(200, "GET", cpath, "", "")
	if _, ok := orderItem(t, ch, 0)["under_delivery_pct"]; ok {
		t.Errorf("the proposed item: got %v, want no under-delivery tolerance", orderItem(t, ch, 0))
	}
	applied, _ := e.Must(200, "POST", cpath+":submit", "", tag)
	want(t, "the change", applied, map[string]any{"status": "applied"})
	order, _ := e.Must(200, "GET", path, "", "")
	want(t, "the kept item", orderItem(t, order, 0), map[string]any{"under_delivery_pct": "2"})
	want(t, "the kept item's quantity", orderItem(t, order, 0)["quantity"].(map[string]any), map[string]any{"value": "9"})
	want(t, "the added item", orderItem(t, order, 1), map[string]any{"under_delivery_pct": "0"})
}
