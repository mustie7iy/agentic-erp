package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlantStatusRefusesPurchasing (ADR-0082 As built S1a5): a new
// purchase order item of a material whose status at the item's plant
// refuses purchasing, in force on the company's day, is refused naming the
// item's plant; at another plant, before the status's valid-from day, or
// with a status that refuses only sales, it is ordered. An order made
// before keeps its item through a change and is still received, while an
// item the change adds is refused.
func TestPlantStatusRefusesPurchasing(t *testing.T) {
	e := setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse},
			{Code: "NS", Description: "Not sold here", Sales: config.BlockRefuse}}
	})
	before := e.stockOrder(t, "PO-1", "EUR")
	status := func(code, from string) {
		pgtest.Exec(t, `UPDATE materials.plant_data SET status = nullif($3, ''), status_valid_from = nullif($4, '')::date
			WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1, code, from)
	}
	status("NP", "")
	got := e.Problem(422, "procurement.material_blocked_at_plant", "POST", "/v1/purchase-orders", e.order(t, "EUR", e.orderItem(nil)), "")
	if field(got) != "items[0].plant_id" {
		t.Errorf("field: got %v, want items[0].plant_id", field(got))
	}
	for name, c := range map[string]struct {
		code, from string
		over       map[string]any
	}{
		"at another plant":           {"NP", "", map[string]any{"plant_id": e.p2, "storage_location_id": e.s3}},
		"before its valid-from day":  {"NP", "2099-01-01", nil},
		"a status refusing no order": {"NS", "", nil},
	} {
		t.Run(name, func(t *testing.T) {
			status(c.code, c.from)
			e.Must(201, "POST", "/v1/purchase-orders", e.order(t, "EUR", e.orderItem(c.over)), "")
		})
	}
	status("NP", "")
	kept := []any{
		e.orderItem(map[string]any{"quantity": map[string]any{"value": "100", "unit": "EA"}}),
		e.orderItem(map[string]any{"material_id": e.bolt, "description": "Bolt", "unit_price": amount("1.20")}),
		e.orderItem(map[string]any{"material_id": nil, "description": "Paper", "quantity": map[string]any{"value": "5", "unit": "EA"},
			"unit_price": amount("2.00"), "plant_id": nil, "storage_location_id": nil}),
		e.orderItem(map[string]any{"material_id": e.nut, "description": "Nut", "unit_price": amount("0.10"), "quantity": map[string]any{"value": "5", "unit": "EA"}}),
	}
	changes := "/v1/purchase-orders/" + before.String() + "/changes"
	added := e.Problem(422, "procurement.material_blocked_at_plant", "POST", changes,
		mustJSON(t, map[string]any{"reason": "More brackets", "items": append(kept, e.orderItem(nil))}), "")
	if field(added) != "items[4].plant_id" {
		t.Errorf("the added item's field: got %v, want items[4].plant_id", field(added))
	}
	e.Must(201, "POST", changes, mustJSON(t, map[string]any{"reason": "Fewer nuts", "items": kept}), "")
	gr := e.receive(t, before, 1, "10")
	if gr["id"] == nil {
		t.Errorf("the receipt of the order made before: got %v, want it posted", gr)
	}
}
