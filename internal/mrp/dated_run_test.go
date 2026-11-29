package mrp_test

import (
	"fmt"
	"testing"
	"time"
)

// late is a line's receipts due late, "-" when it reports none.
func late(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == material {
			if q, ok := l["receipts_late"].(map[string]any); ok {
				return fmt.Sprint(q["value"], " ", q["unit"])
			}
			return "-"
		}
	}
	return "none"
}

// TestPlanningRunDatedReceipts (ADR-0084 As built, dated receipts): the
// bracket, reorder point 0 at P1 with 200 EA in stock, is ordered 250
// for a week after the run's day; an open purchase order of 100 is due
// in two weeks. The stock and the receipts less the demand leave 50, but
// the order comes after the demand it would cover, so the run proposes
// the 50 the stock lacks on the demand's day, and the line reports the
// 100 as due late. Ben takes the proposal over, needed in three weeks:
// the next run counts it as a receipt due late too and proposes the 50
// again. Needed by no day, the proposal counts on the run's day and
// covers the 50: nothing is short, so nothing is late. A second order of 60
// due in three days, before the demand,
// covers it: the rerun proposes nothing and reports nothing late.
func TestPlanningRunDatedReceipts(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	today, err := time.Parse(time.DateOnly, e.run(t)["run_date"].(string)) // a run of nothing short: the company's day
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "250", day(7))
	e.orderedBy(t, "PO1", "released", "100", day(14))
	r := e.run(t)
	if got := line(t, r, e.bracket); got != "250 200 100 50 PR100000" {
		t.Errorf("the first run's line: got %s, want 50 short on the demand's day though the receipts would cover it later", got)
	}
	if got := late(t, r, e.bracket); got != "100 EA" {
		t.Errorf("the first run's receipts due late: got %s, want the 100 due after the demand", got)
	}
	proposal := rows(t, r, "lines")[0]["requisition_id"].(string)
	_, rtag := e.requisition(t, proposal)
	e.Must(200, "PATCH", "/v1/requisitions/"+proposal, fmt.Sprintf(`{"needed_by": %q}`, day(21)), rtag)
	again := e.run(t)
	if got := line(t, again, e.bracket); got != "250 200 150 50 PR100001" {
		t.Errorf("the second run's line: got %s, want the proposal taken over counted as a receipt in three weeks, too late, and 50 proposed", got)
	}
	if got := late(t, again, e.bracket); got != "150 EA" {
		t.Errorf("the second run's receipts due late: got %s, want the order's 100 and the proposal's 50", got)
	}
	_, rtag = e.requisition(t, proposal)
	e.Must(200, "PATCH", "/v1/requisitions/"+proposal, `{"needed_by": null}`, rtag)
	undated := e.run(t)
	if got := line(t, undated, e.bracket) + " " + late(t, undated, e.bracket); got != "250 200 150 0 - -" {
		t.Errorf("the proposal needed by no day: got %s, want it counted on the run's day, covering the 50, so nothing is short and nothing late", got)
	}
	e.orderedBy(t, "PO2", "draft", "60", day(3))
	third := e.run(t)
	if got := line(t, third, e.bracket) + " " + late(t, third, e.bracket); got != "250 200 210 0 - -" {
		t.Errorf("the third run's line: got %s, want the order due before the demand to cover it, nothing proposed or late", got)
	}
}
