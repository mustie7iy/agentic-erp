package mrp_test

import (
	"fmt"
	"testing"
	"time"
)

// Batch 106S's cross-lane checks of the planned delivery time (S2l2)
// against stock received into quality inspection (S1c4, which the
// planning run does not count: TestPlanningRunUnrestrictedStock) and the
// period lot dated at the period's start (S2k4, batch 104S).

// TestPlanningRunInspectionStockWithPlannedDelivery (batch 106S: S2l2 ×
// S1c4): with all of P1's 200 EA of the bracket in quality inspection and
// a planned delivery time of 3 days, an order of 50 due in a week is
// short by 50, and the proposal still carries its dating: lot for lot,
// the shortage is needed on the run's day (TestPlanningRunPlannedDelivery),
// so it is to be ordered that day and all 50 of it is late.
func TestPlanningRunInspectionStockWithPlannedDelivery(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	day := e.runDay(t)
	e.Must(201, "POST", "/v1/material-documents", mustJSON(t, map[string]any{"movement_type": "322", "items": []any{map[string]any{
		"material_id": e.bracket, "plant_id": e.p1, "storage_location_id": e.s1, "quantity": map[string]any{"value": "200", "unit": "EA"}}}}), "")
	e.deliverIn(t, 3)
	e.confirmedOn(t, "50", day(7))
	r := e.run(t)
	if got := line(t, r, e.bracket); got != "50 0 0 50 PR100000" {
		t.Errorf("all in quality inspection: got %s, want no stock and 50 short", got)
	}
	if got, want := dating(t, r, e.bracket), "3 "+day(0)+" 50"; got != want {
		t.Errorf("the line's dating: got %s, want %s", got, want)
	}
}

// TestPlanningRunPeriodStartPlannedDelivery (batch 106S: S2l2 × S2k4):
// the weekly lots of TestPlanningRunPeriodLotsAtStart, dated at their
// weeks' Mondays, with a planned delivery time of 10 days: each lot is to
// be ordered 10 days before its Monday, never before the run's day, and
// what is to be ordered on the run's day for a Monday less than 10 days
// on is late. The line's order-by day is its first lot's.
func TestPlanningRunPeriodStartPlannedDelivery(t *testing.T) {
	e := setup(t)
	first := e.confirmedOn(t, "150", "")
	today, err := time.Parse(time.DateOnly, first["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	week, fortnight := monday(today.AddDate(0, 0, 7)), monday(today.AddDate(0, 0, 14))
	e.confirmedOn(t, "30", today.AddDate(0, 0, 7).Format(time.DateOnly))
	e.confirmedOn(t, "25", today.AddDate(0, 0, 14).Format(time.DateOnly))
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10", "period_lot_date": "period_start"}), "")
	e.deliverIn(t, 10)
	late := 0
	orderBy := func(needed time.Time) string {
		d := needed.AddDate(0, 0, -10)
		if d.Before(today) {
			d, late = today, late+30
		}
		return d.Format(time.DateOnly)
	}
	firstBy, second := orderBy(week), orderBy(fortnight)
	r := e.run(t)
	if got, want := schedule(t, r, e.bracket), "30@"+week.Format(time.DateOnly)+" 30@"+fortnight.Format(time.DateOnly); got != want {
		t.Errorf("the schedule: got %s, want the lots on their Mondays as without a planned delivery time, %s", got, want)
	}
	if got, want := dating(t, r, e.bracket), fmt.Sprintf("10 %s %d %s %s", firstBy, late, firstBy, second); got != want {
		t.Errorf("the line's dating: got %s, want %s", got, want)
	}
}
