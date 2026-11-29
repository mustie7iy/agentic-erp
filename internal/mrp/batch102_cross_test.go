package mrp_test

import (
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
)

// Batch 102S's stock types (S1c3) and confirmation on a later date
// (S2j3) with batch 101S's receipts by their delivery dates in the
// planning run (ADR-0084 As built, dated receipts).

// runDay is the planning run's day, the company's date today, read from
// a run of nothing short, and the day n days after it.
func (e env) runDay(t *testing.T) func(n int) string {
	t.Helper()
	today, err := time.Parse(time.DateOnly, e.run(t)["run_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
}

// TestPlanningRunUnrestrictedStock: the planning run's stock is
// unrestricted stock alone. With all of P1's 200 EA in quality
// inspection, an order of 50 is short by 50; once 150 are released the
// stock covers it.
func TestPlanningRunUnrestrictedStock(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	day := e.runDay(t)
	move := func(movementType, qty string) {
		e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": movementType, "items": []any{map[string]any{
			"material_id": e.bracket, "plant_id": e.p1, "storage_location_id": e.s1, "quantity": map[string]any{"value": qty, "unit": "EA"}}}}), "")
	}
	move("322", "200")
	e.confirmedOn(t, "50", day(7))
	if got := line(t, e.run(t), e.bracket); got != "50 0 0 50 PR100000" {
		t.Errorf("all in quality inspection: got %s, want no stock and 50 short", got)
	}
	move("321", "150")
	if got := line(t, e.run(t), e.bracket); got != "50 150 0 0 -" {
		t.Errorf("150 released: got %s, want the stock to cover the order, nothing proposed", got)
	}
}

// TestPlanningRunLaterLine: where the company confirms later, an order
// of 250 EA asked for in three days is confirmed as P1's 200 on that day
// and 50 on the day the lead time of 10 days ends; the planning run's
// demand is due by line, so a purchase order of 50 due after the later
// line's day leaves it short and is reported late, and one due before
// it covers it.
func TestPlanningRunLaterLine(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.LaterConfirmation = true
	})
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point", "reorder_point": "0",
		"replenishment_lead_time_days": 10, "account_id": e.stock}), "")
	day := e.runDay(t)
	o := e.confirmedOn(t, "250", day(3))
	got, _ := e.Must(200, "GET", "/v1/sales-orders/"+o["id"].(string), "", "")
	lines := rows(t, rows(t, got, "items")[0], "schedule_lines")
	if len(lines) != 2 || lines[1]["date"] != day(10) {
		t.Fatalf("the order's schedule lines: got %v, want two, the later on %s", lines, day(10))
	}
	e.orderedBy(t, "PO1", "released", "50", day(12))
	r := e.run(t)
	if got := line(t, r, e.bracket) + " " + late(t, r, e.bracket); got != "250 200 50 50 PR100000 50 EA" {
		t.Errorf("a receipt due after the later line's day: got %s, want 50 short and the 50 due late", got)
	}
	e.orderedBy(t, "PO2", "released", "50", day(8))
	r = e.run(t)
	if got := line(t, r, e.bracket) + " " + late(t, r, e.bracket); got != "250 200 100 0 - -" {
		t.Errorf("a receipt due before the later line's day: got %s, want both orders counted and the one before the line covering it, nothing short or late", got)
	}
}
