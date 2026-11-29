package inventory_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestBlockedMaterialReceivedWithinTolerances (batch 103S: S1a5 × S1e3 ×
// stock types): the bracket's item of an order made before its status at
// P1 refused purchasing, 100 EA with the company's tolerances of 10% over
// and 5% under, is still received: 96 EA make it delivered completely with
// nothing open, 14 more reach the over-delivery limit and are taken, and
// one more is refused. Every receipt goes to unrestricted stock, as
// before. A new item of the material at P1, and one an order change
// adds, are refused (TestPlantStatusRefusesPurchasing).
func TestBlockedMaterialReceivedWithinTolerances(t *testing.T) {
	e := setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse}}
		co := c.Company("2000")
		co.OverDeliveryPercent, co.UnderDeliveryPercent = 10, 5
	})
	before := e.stockOrder(t, "PO-1", "EUR")
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_item SET over_delivery_pct = 10, under_delivery_pct = 5
		WHERE tenant_id = $1 AND purchase_order_id = $2 AND item_no = 1`, e.Tenant.ID, before) // as the order took the company's
	pgtest.Exec(t, `UPDATE materials.plant_data SET status = 'NP' WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1)
	path := "/v1/purchase-orders/" + before.String()
	item := func(t *testing.T) string {
		t.Helper()
		o, _ := e.Must(200, "GET", path, "", "")
		it := rows(t, o, "items")[0]
		return fmt.Sprint(it["delivery_completed"], " ", it["open_quantity"].(map[string]any)["value"])
	}
	e.receive(t, before, 1, "96")
	if got := item(t); got != "true 0" {
		t.Errorf("96 of 100 received: got delivered completely and open %s, want true 0", got)
	}
	e.receive(t, before, 1, "14")
	e.Problem(409, "procurement.over_delivery", "POST", "/v1/goods-receipts", e.receipt(t, before, "", 1, "1"), "")
	page, _ := e.Must(200, "GET", "/v1/stock?material_id="+e.bracket, "", "")
	st := rows(t, page, "items")[0]
	if got := fmt.Sprint(st["quantity"].(map[string]any)["value"], " ", st["quality_inspection_quantity"].(map[string]any)["value"], " ",
		st["blocked_quantity"].(map[string]any)["value"]); got != "110 0 0" {
		t.Errorf("the bracket's stock (unrestricted, in quality inspection, blocked): got %s, want 110 0 0", got)
	}
}

// TestCountReasonOfUnrestrictedStock (batch 103S: S2d3 × stock types): of
// the bracket's 10 EA at S1, 3 moved into quality inspection and 2 into
// blocked stock, a count reads the 5 unrestricted as its book quantity
// (ADR-0082 As built S1c3, counts: unrestricted only). Counted 4 with
// MISS, recounted, which keeps MISS as the earlier count's against the
// same book, and counted 3 with DMG, its difference posts a 702 line of
// 2 EA out of unrestricted stock naming DMG, leaving quality inspection
// and blocked stock as they were.
func TestCountReasonOfUnrestrictedStock(t *testing.T) {
	e := setupConfigured(t, withCountReasons, countPerms...)
	e.post(t, "561", e.item("10", "EA", nil))
	e.post(t, "322", e.item("3", "EA", nil))
	e.post(t, "344", e.item("2", "EA", nil))
	id := e.count(t, e.bracket)["id"].(string)
	book := func(d map[string]any) any { return rows(t, d, "items")[0]["book_quantity"].(map[string]any)["value"] }
	e.enterReasons(t, id, 200, [3]string{"1", "4", "MISS"})
	recounted := e.recount(t, id, 200, 1)
	if got := fmt.Sprint(book(recounted), " ", countReasonsOf(t, recounted)); got != "5 1 - [MISS Missing]" {
		t.Errorf("recounted: got %s, want the book of 5 unrestricted and MISS kept as the earlier count's", got)
	}
	e.enterReasons(t, id, 200, [3]string{"1", "3", "DMG"})
	posted := e.postDiffs(t, id, 200)
	doc, _ := e.Must(200, "GET", docs+"/"+rows(t, posted, "items")[0]["material_document_id"].(string), "", "")
	if got := fmt.Sprintf("%v: %s, %s", doc["movement_type"], stockTypes(t, doc), reasons(t, doc)); got != "702: unrestricted -2, DMG Damaged" {
		t.Errorf("the difference's material document: got %s, want 702: unrestricted -2, DMG Damaged", got)
	}
	if got := e.byType(t, e.s1, ""); got != "3 / 3 / 2" {
		t.Errorf("the stock after posting (unrestricted / quality inspection / blocked): got %s, want 3 / 3 / 2", got)
	}
}
