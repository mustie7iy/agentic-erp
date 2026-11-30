package shipping_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestDateRecheckOfABlockedMaterial (batch 105S: S2j4 × S1a5): a material
// status refusing sales at the plant refuses new items alone (an item an
// order change keeps is not judged, plantStatus), so an item confirmed
// before the status, its requested date moved past the lead time, is
// checked again and confirmed in full on the new date, as a change of its
// quantity would be; a new item of the material is still refused.
func TestDateRecheckOfABlockedMaterial(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NS", Description: "Not sold from here", Sales: config.BlockRefuse}}
	})
	e.leadTime(t, e.bracket, 10)
	id := e.askedFor(t, "2099-01-05", e.ofMaterial(e.bracket, "12 BOX"))
	if got := confirmedOf(t, e.confirmedOn(t, id)); got != "10 BOX" {
		t.Fatalf("confirmed: got %s, want the stock alone, 10 BOX", got)
	}
	pgtest.Exec(t, `UPDATE materials.plant_data SET status = 'NS' WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1)
	o := e.changedOn(t, id, redated(t, "2099-01-20"))
	if got, want := confirmedOf(t, o)+": "+onLeadOf(t, o)+": "+linesOf(t, o), "12 BOX: 2 BOX until 2099-01-11: 1:2099-01-20 12 BOX"; got != want {
		t.Errorf("the date moved past the lead time: got %s, want %s", got, want)
	}
	_, tag := e.Must(200, "GET", "/v1/sales-orders/"+id.String(), "", "")
	e.Problem(422, "sales.material_blocked_at_plant", "POST", "/v1/sales-orders/"+id.String()+":change",
		`{"reason": "More", "new_items": [`+e.ofMaterial(e.bracket, "1 BOX")+`]}`, tag)
}

// TestPromiseOnExpiredStock (batch 105S: S2j × S2f3): the availability
// check counts a batch-managed material's stock whatever its batches'
// expiry dates, so an order is confirmed from an expired batch's stock;
// where the company checks batch expiry, the delivery's goods issue from
// that batch is then refused. Leaving expired batches out of the check
// is an ATP variant (later: ATP variants), not built.
func TestPromiseOnExpiredStock(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Batches.ExpiryCheck = true
	})
	sealant := e.trackedMaterial(t, "Thread sealant", true, false)
	b, _ := e.Must(201, "POST", "/v1/batches", mustJSON(t, map[string]any{"material_id": sealant, "number": "OLD", "manufacture_date": "2020-01-01",
		"expiry_date": "2020-06-01"}), "")
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
		e.stockItem(sealant, "10", map[string]any{"batch_id": b["id"]})}}), "")
	order, o := e.confirmedAt(t, e.p1, e.ofMaterial(sealant, "7 EA"))
	if got := confirmedOf(t, o); got != "7 EA" {
		t.Errorf("confirmed: got %s, want 7 EA, from the expired batch's stock", got)
	}
	id, tag := e.picked(t, order, "1 7 EA")
	e.Problem(422, "inventory.batch_expired", "POST", deliveries+"/"+id+":postGoodsIssue", issueBody(t, part("1 7 EA", "OLD")), tag)
}
