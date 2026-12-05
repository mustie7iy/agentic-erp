package shipping_test

import (
	"testing"
)

// Batch 111S's cross-lane check of a delivery closed short with a reason
// (S2b8) against serial numbers (S2g2, S2g3): what is not issued of a
// serial-managed item stays in stock under its serial numbers.

// TestCloseShortOfSerialUnits (batch 111S: S2b8 × S2g2): a delivery of
// three gauges (G1, G2 and G3 in stock) issued in part, G2 alone, and
// picked down to it, is closed short with a reason: G2 is out of stock,
// G1 and G3 stay in stock at S1, unnamed by the delivery, and a new
// delivery of the order's two gauges issues them.
func TestCloseShortOfSerialUnits(t *testing.T) {
	e := setupWith(t, shortfallReasons)
	gauge := e.trackedMaterial(t, "Pressure gauge", false, true)
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "561", "items": []any{
		e.stockItem(gauge, "3", map[string]any{"serial_numbers": []string{"G1", "G2", "G3"}})}}), "")
	order := e.order(t, false, e.ofMaterial(gauge, "3 EA"))
	id, tag := e.picked(t, order, "1 3 EA")
	partial, tag := e.partly(t, id, tag, part("1 1 EA", "", "G2"))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 1 EA"), tag)

	got, _ := e.Must(200, "POST", deliveries+"/"+id+":closeShort", `{"reason_code": "NOSTOCK"}`, tag)
	if s := shortfallOf(got); s != "closed_short NOSTOCK Not in stock: <nil>" {
		t.Errorf("the delivery: got %s, want closed_short for NOSTOCK", s)
	}
	if l := issueLines(t, rows(t, rows(t, partial, "partial_goods_issues")[0], "items")[0]); l != `1 1 <nil> ["G2"]` {
		t.Errorf("the partial goods issue's lines: got %s, want G2 alone", l)
	}
	if s := e.inStock(t, gauge); s != "G1 G3" {
		t.Errorf("the gauge's serial numbers in stock: got %s, want G1 and G3, which the delivery did not issue", s)
	}

	rest, restTag := e.picked(t, order, "1 2 EA")
	done, _ := e.Must(200, "POST", deliveries+"/"+rest+":postGoodsIssue", issueBody(t, part("1 2 EA", "", "G1", "G3")), restTag)
	if done["status"] != "goods_issued" {
		t.Errorf("the order's next delivery: got %v, want goods_issued with G1 and G3", done["status"])
	}
	if s := e.inStock(t, gauge); s != "" {
		t.Errorf("the gauge's serial numbers in stock after it: got %q, want none", s)
	}
}
