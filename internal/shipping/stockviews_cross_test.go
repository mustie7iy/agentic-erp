package shipping_test

import (
	"fmt"
	"testing"
)

// TestTurnoverOfADeliveryClosedShort (batch 113 S, V553 x S2b6): a
// delivery of 10 EA of the 200 brackets received at 2.00, issued in part
// (6 EA) and closed short, is usage of the 6 it issued: closing it short
// posts nothing, so the issue over the 30 days to today is 6 EA worth
// 12.00. Every movement is posted today, so the stock at the period's
// start is none and its average half the 388.00 left: a turnover of 12.00
// over 194.00, 0.06, and a range of coverage of the 194 EA left at 6 EA
// in 30 days, 970 days (ADR-0044 As built V553).
func TestTurnoverOfADeliveryClosedShort(t *testing.T) {
	e := setupWith(t, valued, "analytics.query.run", "tenancy.org.read")
	order := e.order(t, false, e.ofMaterial(e.bracket, "10 EA"))
	id, tag := e.picked(t, order, "1 10 EA")
	_, tag = e.partly(t, id, tag, part("1 6 EA", ""))
	_, tag = e.Must(200, "POST", deliveries+"/"+id+":pick", pick("1 6 EA"), tag)
	if got, _ := e.closeShort(t, id, tag); got["status"] != "closed_short" {
		t.Fatalf("the delivery: got %v, want closed_short", got["status"])
	}
	res, _ := e.Must(200, "POST", "/v1/analytics-queries", `{"measures": ["period_issue_quantity", "period_issue_value", "average_stock_value",
		"stock_turnover", "range_of_coverage"], "by": ["material_description"], "companies": ["2000"], "lookback_days": 30}`, "")
	var got []string
	for _, r := range res["rows"].([]any) {
		for _, c := range r.([]any) {
			got = append(got, fmt.Sprint(c.(map[string]any)["value"]))
		}
	}
	if g, w := fmt.Sprint(got), "[Machined bracket M10 6.000000 12.00 194.00 0.06 970.00]"; g != w {
		t.Errorf("the bracket's turnover over 30 days: got %s, want %s", g, w)
	}
}
