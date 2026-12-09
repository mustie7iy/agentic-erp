package leases_test

import (
	"fmt"
	"testing"
)

// TestSplitOfACorrectedLease (V092 x V103, batch 114 F's cross check): a
// draft whose payment was corrected from 1,000.00 to 1,200.00 a month
// (its first payments kept as a superseded revision), activated and then
// moved to another cost center, is split at a key date on its corrected
// schedule, and reconciles to the lease liability account to the cent
// once January's run and the lessor's invoice for the one payment due,
// 1,200.00, are posted: the superseded payments count nowhere.
func TestSplitOfACorrectedLease(t *testing.T) {
	e := splitEnv(t)
	id := e.create(t, office)["id"].(string)
	_, tag := e.correct(t, id, `"1"`, map[string]any{"payment_amount": map[string]any{"amount": "1200.00", "currency": "EUR"},
		"reason": "Entered from the offer, not the signed contract."})
	_, tag = e.Must(200, "POST", contracts+"/"+id+":activate", "", tag)
	sales := e.CostCenterFrom(t, e.DE, "CC-SALES", "2026-01-01", nil)
	e.correct(t, id, tag, map[string]any{"cost_center_id": sales, "reason": "The space is the sales team's."})
	if n := e.count(t, `SELECT count(*) FROM leases.payment WHERE tenant_id = $1 AND contract_id = $2`, id); n != 72 {
		t.Fatalf("payments kept: got %d, want 72 (36 superseded and 36)", n)
	}

	e.Must(201, "POST", runs, e.runBody(2026, 1), "")
	e.payLessor(t, "2026-01-01", "1200.00")
	got := e.splitAt(t, "2026-01-31", "")
	items := rows(t, got, "items")
	if len(items) != 1 {
		t.Fatalf("items: got %d, want the one contract", len(items))
	}
	fields(t, items[0], map[string]any{"lease_contract_id": id, "cost_center_code": "CC-SALES"})
	liability := minor(e.closingAt(t, id, "2026-01-31"))
	if got, want := splitSums(t, got), fmt.Sprintf("%s %s %s 0.00 EUR | %s %s 0.00 EUR", liability, amount(t, items[0], "current"),
		amount(t, items[0], "non_current"), liability, liability); got != want {
		t.Errorf("split and reconciliation: got %s, want %s", got, want)
	}
}
