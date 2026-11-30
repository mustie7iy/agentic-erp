package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// TestIntercompanyOrderTolerances (S1e3, ADR-0082 As built S1e3): an
// intercompany order's items take neither of the company's delivery
// tolerances, as its receipt takes what the goods issue issued; another
// order of the company takes both.
func TestIntercompanyOrderTolerances(t *testing.T) {
	e := setupIntercompanyWith(t, func(c *config.Config) {
		intercompany(c)
		co := c.Company("2000")
		co.OverDeliveryPercent, co.UnderDeliveryPercent = 10, 5
	})
	ic, _ := e.Must(201, "POST", orders, e.icOrder(t, e.sister, e.p3, e.icItem(nil)), "")
	item := ic["items"].([]any)[0].(map[string]any)
	if got := item["under_delivery_pct"]; got != "0" {
		t.Errorf("the intercompany item's under-delivery tolerance: got %v, want 0", got)
	}
	if got := item["over_delivery_pct"]; got != "0" {
		t.Errorf("the intercompany item's over-delivery tolerance: got %v, want 0", got)
	}
	other, _ := e.Must(201, "POST", orders, mustJSON(t, map[string]any{"legal_entity_id": e.DE, "supplier_id": e.supplier, "currency": "EUR",
		"order_date": e.day, "items": []any{e.icItem(nil)}}), "")
	item = other["items"].([]any)[0].(map[string]any)
	if got := item["under_delivery_pct"]; got != "5" {
		t.Errorf("another order's under-delivery tolerance: got %v, want the company's 5", got)
	}
}
