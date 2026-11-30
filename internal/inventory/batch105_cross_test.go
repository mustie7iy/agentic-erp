package inventory_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 105S's cross-lane checks of the expired batch's check at goods
// issue (S2f3) against the movement reasons (S1c2), the transfers between
// stock types (S1c3) and the returns to the supplier (S1e2). A count's
// differences (701, 702) carry no batch yet, so a count refuses a
// batch-managed material whatever its batches' dates; the two types are
// not checked for expiry (TestExpiryMovementTypes), so a count that
// carries batches later is held to the choice.

// TestExpiredStockBetweenStockTypes (batch 105S: S2f3 × S1c2, S1c3): where
// company 2000 checks batch expiry and requires a reason on every issue to
// a cost center, an issue from the expired batch OLD without a reason is
// refused for the reason, which is checked first, and with one for its
// expiry. OLD moves between every pair of stock types (322, 350, 321, 344,
// 349, 343). An issue from OLD held in blocked stock alone is refused for
// its expiry, not its stock: the check reads the batch's dates before the
// posting locks and reads any stock, so an expired batch answers
// inventory.batch_expired whichever stock type holds it, and GOOD, which
// has not expired, held in blocked stock alone answers the stock's
// inventory.insufficient_stock.
func TestExpiredStockBetweenStockTypes(t *testing.T) {
	e := expirySetupWith(t, func(c *config.Config) {
		c.Company("2000").Batches.ExpiryCheck = true
		c.Inventory = config.Inventory{MovementTypes: []config.MovementTypeReasons{{MovementType: "201", ReasonRequired: true,
			Reasons: []config.MovementReason{{Code: "USE", Description: "Consumed"}}}}}
	})
	issue := func(batch string, reason bool) string {
		over := map[string]any{"cost_center_id": e.c1}
		if reason {
			over["reason_code"] = "USE"
		}
		return body(t, "201", e.of(batch, "1", over))
	}
	for _, c := range []struct {
		name, batch string
		reason      bool
		status      int
		code        string
	}{
		{"OLD without a reason", e.old, false, 422, "inventory.movement_reason_required"},
		{"OLD with a reason", e.old, true, 422, "inventory.batch_expired"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.Problem(c.status, c.code, "POST", docs, issue(c.batch, c.reason), "")
		})
	}
	for _, m := range []struct{ movementType, qty string }{{"322", "4"}, {"350", "2"}, {"321", "2"}, {"344", "8"}, {"349", "1"}, {"343", "1"}, {"344", "1"}} {
		e.post(t, m.movementType, e.of(e.old, m.qty, nil))
	}
	e.post(t, "344", e.of(e.good, "10", nil))
	for _, c := range []struct {
		name, batch string
		status      int
		code        string
	}{
		{"OLD in blocked and quality inspection stock alone", e.old, 422, "inventory.batch_expired"},
		{"GOOD in blocked stock alone", e.good, 409, "inventory.insufficient_stock"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e.Problem(c.status, c.code, "POST", docs, issue(c.batch, true), "")
		})
	}
	e.post(t, "343", e.of(e.old, "8", nil))
	if batched, _ := e.byBatch(t); batched != "S1 GOOD 0, S1 L2 5, S1 OLD 8" {
		t.Errorf("unrestricted stock by batch: got %q, want OLD's 8 back from blocked stock, GOOD all blocked", batched)
	}
}

// TestExpiredBatchReturnedToSupplier (batch 105S: S2f3 × S1e2): where
// company 2000 checks batch expiry, a batch received expired is refused
// for an issue to a cost center but goes back to the supplier (122), and
// the return is reversed (123), neither checked for expiry.
func TestExpiredBatchReturnedToSupplier(t *testing.T) {
	e := trackedEnv{orderEnv: setupOrdersWith(t, func(c *config.Config) {
		receiving(c)
		c.Company("2000").Batches.ExpiryCheck = true
	}, "inventory.batch.write", "procurement.order.release")}
	e.sealant, e.gauge = e.batchMaterial(t, "Thread sealant"), e.serialMaterial(t, "Pressure gauge")
	e.po = e.trackedOrder(t)
	e.Must(201, "POST", "/v1/goods-receipts", e.trackedReceipt(t, e.tracked(1, "10", map[string]any{"batch": batchOf("B1", "2020-01-01", "2020-06-01")})), "")
	page, _ := e.Must(200, "GET", batches+"?material_id="+e.sealant, "", "")
	b1 := rows(t, page, "items")[0]["id"]
	e.Problem(422, "inventory.batch_expired", "POST", docs, body(t, "201", e.item("1", "EA", map[string]any{"material_id": e.sealant, "batch_id": b1,
		"cost_center_id": e.c1})), "")
	ret, _ := e.Must(201, "POST", "/v1/goods-receipts", e.trackedReturn(t, e.tracked(1, "4", map[string]any{"batch": map[string]any{"number": "B1"}})), "")
	if batched, _ := e.sealantStock(t); batched != "S1 B1 6" {
		t.Errorf("after the return: got %q, want B1 down to 6", batched)
	}
	e.Must(200, "POST", "/v1/goods-receipts/"+ret["id"].(string)+":reverse", "", e.receiptTag(t, ret))
	if batched, _ := e.sealantStock(t); batched != "S1 B1 10" {
		t.Errorf("after the return's reversal: got %q, want B1 back to 10", batched)
	}
}
