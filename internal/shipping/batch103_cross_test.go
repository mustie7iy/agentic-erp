package shipping_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlantStatusBeforeScheduleLines (batch 103S: S1a5 × S2j3): where
// company 2000 confirms later, the bracket with a status at P1 refusing
// purchasing alone is still confirmed in two schedule lines, the stock
// on the requested date and the rest when its lead time ends. With a
// status refusing sales, a new item of it is refused before any item, and
// so any availability check or schedule line, exists: typed, added by an
// order change, or taken from a quotation accepted before the status;
// the order confirmed before keeps its two lines.
func TestPlantStatusBeforeScheduleLines(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.LaterConfirmation = true
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse},
			{Code: "NS", Description: "Not sold from here", Sales: config.BlockRefuse}}
	}, "sales.quotation.write")
	e.leadTime(t, e.bracket, 10)
	status := func(code string) {
		pgtest.Exec(t, `UPDATE materials.plant_data SET status = $3 WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1, code)
	}
	status("NP")
	order := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got, want := linesOf(t, e.confirmedOn(t, order)), "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX"; got != want {
		t.Errorf("confirmed with a status refusing purchasing: got %s, want %s", got, want)
	}
	q, _ := e.Must(201, "POST", "/v1/quotations", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "valid_until": "2099-12-31", "currency": "EUR",
		"items": [%s]}`, e.DE, e.customer, e.ofMaterial(e.bracket, "1 BOX")), "")
	e.Must(200, "POST", "/v1/quotations/"+q["id"].(string)+":accept", "", `"1"`)
	status("NS")
	var items int
	itemCount := func() int {
		pgtest.Scan(t, `SELECT count(*) FROM sales.sales_order_item WHERE tenant_id = $1`, []any{e.Tenant.ID}, &items)
		return items
	}
	before := itemCount()
	o, tag := e.Must(200, "GET", "/v1/sales-orders/"+order.String(), "", "")
	for _, c := range []struct{ name, method, path, body, tag, field string }{
		{"typed", "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "plant_id": %q,
			"requested_delivery_date": "2099-01-05", "items": [%s]}`, e.DE, e.customer, e.p1, e.ofMaterial(e.bracket, "1 BOX")), "", "items[0].material_id"},
		{"added by a change", "POST", "/v1/sales-orders/" + order.String() + ":change", fmt.Sprintf(`{"reason": "More", "new_items": [%s]}`,
			e.ofMaterial(e.bracket, "1 BOX")), tag, "new_items[0].material_id"},
		{"from the quotation", "POST", "/v1/sales-orders", fmt.Sprintf(`{"quotation_id": %q, "plant_id": %q}`, q["id"], e.p1), "", "quotation_id"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := e.Problem(422, "sales.material_blocked_at_plant", c.method, c.path, c.body, c.tag)
			if f := got["errors"].([]any)[0].(map[string]any)["field"]; f != c.field {
				t.Errorf("field: got %v, want %s", f, c.field)
			}
		})
	}
	if got := itemCount(); got != before {
		t.Errorf("order items after the refusals: got %d, want the %d before", got, before)
	}
	if got, want := linesOf(t, o), "1:2099-01-05 10 BOX + 2:2099-01-11 2 BOX"; got != want {
		t.Errorf("the order confirmed before: got %s, want %s", got, want)
	}
}
