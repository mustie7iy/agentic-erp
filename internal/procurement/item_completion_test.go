package procurement_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
)

// A purchase order item's delivery-completed indicator set by hand (V381;
// ADR-0082 As built V381).

// completing is the path that sets the order's item delivery completed.
func completing(path, item string) string { return path + "/items/" + item + ":setDeliveryCompleted" }

// TestDeliveryCompletedByHand: of a released order's 10 office chairs, 4
// received, a buyer sets the item delivery completed by hand: nothing is
// open, the order is delivery completed and still released; a receipt of
// 2 more is still taken in, completed or not. Taken off, the item is
// open again for what was not received. A setting that changes nothing,
// an item the order does not have, a version not read and a draft are
// refused; each setting is published.
func TestDeliveryCompletedByHand(t *testing.T) {
	e := setup(t)
	path := e.releasedOrder(t)
	o, tag := e.Must(200, "GET", path, "", "")
	e.Problem(412, "request.version_mismatch", "POST", completing(path, "1"), `{"delivery_completed": true}`, `"99"`)
	e.Problem(404, "request.not_found", "POST", completing(path, "9"), `{"delivery_completed": true}`, tag)
	e.Problem(409, "procurement.delivery_completed_unchanged", "POST", completing(path, "1"), `{"delivery_completed": false}`, tag)

	set, tag := e.Must(200, "POST", completing(path, "1"), `{"delivery_completed": true}`, tag)
	want(t, "the item set", orderItem(t, set, 0), map[string]any{"delivery_completed": true, "delivery_completed_by_hand": true})
	want(t, "its open quantity", orderItem(t, set, 0)["open_quantity"].(map[string]any), map[string]any{"value": "0"})
	want(t, "the order", set, map[string]any{"delivery_completed": true, "status": "released", "version": o["version"].(float64) + 1})
	e.Problem(409, "procurement.delivery_completed_unchanged", "POST", completing(path, "1"), `{"delivery_completed": true}`, tag)
	if code, gr := e.receipt(t, id(o), "1:2:EA"); code != 201 {
		t.Fatalf("a receipt after the setting: got %d %v, want 201", code, gr)
	}

	_, tag = e.Must(200, "GET", path, "", "")
	off, _ := e.Must(200, "POST", completing(path, "1"), `{"delivery_completed": false}`, tag)
	want(t, "the item taken off", orderItem(t, off, 0), map[string]any{"delivery_completed": false, "delivery_completed_by_hand": false})
	want(t, "its open quantity", orderItem(t, off, 0)["open_quantity"].(map[string]any), map[string]any{"value": "4"})
	var settings []bool
	for _, p := range apitest.Published(t, e.Tenant, outbox.Event{Context: "procurement", Name: "purchase_order_item_delivery_completed"}) {
		settings = append(settings, p["delivery_completed_by_hand"].(bool))
	}
	if len(settings) != 2 || !settings[0] || settings[1] {
		t.Errorf("PurchaseOrderItemDeliveryCompleted: got %v, want [true false]", settings)
	}

	draft := e.order(t, items(item(e.office, "1", "EA", "2.50", "EUR", "")), "")
	_, tag = e.Must(200, "GET", "/v1/purchase-orders/"+id(draft), "", "")
	e.Problem(409, "procurement.invalid_status", "POST", completing("/v1/purchase-orders/"+id(draft), "1"), `{"delivery_completed": true}`, tag)
}

// TestDeliveryCompletedByHandRemoved: an order change removing an item
// set delivery completed by hand takes the setting off, so the item a
// later change adds back under its number is open for its quantity.
func TestDeliveryCompletedByHandRemoved(t *testing.T) {
	e := setup(t)
	o := e.order(t, items(item(e.office, "1", "EA", "2.50", "EUR", ""), item(e.office, "1", "EA", "1.00", "EUR", "")), "")
	path := "/v1/purchase-orders/" + id(o)
	e.act(t, path, "release", "")
	_, tag := e.Must(200, "GET", path, "", "")
	e.Must(200, "POST", completing(path, "2"), `{"delivery_completed": true}`, tag)
	if got := e.submitted(t, path, items(item(e.office, "1", "EA", "2.50", "EUR", ""))); got["status"] != "applied" {
		t.Fatalf("change removing item 2: got %v, want applied", got["status"])
	}
	if got := e.submitted(t, path, items(item(e.office, "1", "EA", "2.50", "EUR", ""), item(e.office, "3", "EA", "1.00", "EUR", ""))); got["status"] != "applied" {
		t.Fatalf("change adding item 2 back: got %v, want applied", got["status"])
	}
	order, _ := e.Must(200, "GET", path, "", "")
	want(t, "item 2 added back", orderItem(t, order, 1), map[string]any{"delivery_completed": false, "delivery_completed_by_hand": false})
	want(t, "its open quantity", orderItem(t, order, 1)["open_quantity"].(map[string]any), map[string]any{"value": "3"})
}

// TestDeliveryCompletedByHandFailures: every database error of a setting
// fails it, and outside a request it fails.
func TestDeliveryCompletedByHandFailures(t *testing.T) {
	e := setup(t)
	order := uuid.MustParse(strings.TrimPrefix(e.releasedOrder(t), "/v1/purchase-orders/"))
	h := app.Procurement(app.Config{})
	set := func(ctx context.Context) error {
		_, err := h.SetDeliveryCompleted(ctx, order, 1, true, func(int32) error { return nil })
		return err
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "set an item delivery completed", set)
	if err := set(context.Background()); err == nil {
		t.Error("outside a request: got no error, want one")
	}
}
