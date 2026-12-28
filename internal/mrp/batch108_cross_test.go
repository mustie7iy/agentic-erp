package mrp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 108S's cross-lane checks of the approved S&OP plan as demand
// (S2n3) against the planning changes of batches 99S–107S: a plan month
// is dated demand, planned as an order's is.

// TestPlanningRunSopDemandLotsAndDelivery (batch 108S: S2n3 × S2k2, S2l2,
// S1a5): the bracket, weekly lots with a planned delivery time of 10 days
// at P1, has no order; the approved plan gives it 500 EA in the month of
// the run's day and 300 in the next. Against P1's 200 EA, the month of
// the run's day is short by 300, needed on the run's day, and the next
// month's 300 are needed on its first day: one weekly lot each, as two
// orders on those days would be lotted, the first to be ordered on the
// run's day and late, the second 10 days before its day or on the run's
// day if that is later. A status refusing planning at P1 leaves the
// bracket out of the run, its plan demand with it.
func TestPlanningRunSopDemandLotsAndDelivery(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NM", Description: "Not planned here", Planning: config.BlockRefuse}}
	})
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "0", "account_id": e.stock, "lot_size": "weekly"}), "")
	e.deliverIn(t, 10)
	var today time.Time
	pgtest.Scan(t, `SELECT current_date`, nil, &today)
	e.fixedPlan(t, 1, today, "EA", [3]string{"0", "500", "300"}, split{e.p1, e.bracket, "1"})
	r := e.runSop(t)
	if r["run_date"] != today.Format(time.DateOnly) {
		t.Fatalf("the run's day: got %v, want %s (the test spans midnight: run it again)", r["run_date"], today.Format(time.DateOnly))
	}
	next := time.Date(today.Year(), today.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	late, second := 300, next.AddDate(0, 0, -10)
	if second.Before(today) {
		second, late = today, late+300
	}
	wantSchedule := "300@" + today.Format(time.DateOnly) + " 300@" + next.Format(time.DateOnly)
	wantDating := fmt.Sprintf("10 %s %d %s %s", today.Format(time.DateOnly), late, today.Format(time.DateOnly), second.Format(time.DateOnly))
	// In a month's last days its successor's first day can fall in the
	// ISO week of the run's day (28 December 2026 and 1 January 2027):
	// a weekly lot then holds both months' quantities, on the run's day.
	ty, tw := today.ISOWeek()
	if ny, nw := next.ISOWeek(); ty == ny && tw == nw {
		wantSchedule = "600@" + today.Format(time.DateOnly)
		wantDating = fmt.Sprintf("10 %s 600 %s", today.Format(time.DateOnly), today.Format(time.DateOnly))
	}
	if got := schedule(t, r, e.bracket); got != wantSchedule {
		t.Errorf("the schedule: got %s, want %s", got, wantSchedule)
	}
	if got := dating(t, r, e.bracket); got != wantDating {
		t.Errorf("the line's dating: got %s, want %s", got, wantDating)
	}
	pgtest.Exec(t, `UPDATE materials.plant_data SET status = 'NM' WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1)
	if got := planLine(t, e.runSop(t), e.bracket); got != "none" {
		t.Errorf("planning refused at P1: got %s, want no line", got)
	}
}
