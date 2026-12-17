package mrp_test

import (
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 104S's cross-lane checks of the planning run: a period lot dated
// at its period's start (S2k5) against confirmation on a later date
// (S2j3) and the dated receipts (ADR-0084 As built), a material's status
// at a plant (S1a5), the run's read of its lines and lots in one
// statement, and delivery tolerances (S1e3).

// lotDay is the day the run's line of the bracket says its lots were
// dated by and its schedule, as "period_lot_date | schedule".
func (e env) lotDay(t *testing.T, r map[string]any) string {
	t.Helper()
	return lotDate(t, r, e.bracket) + " | " + schedule(t, r, e.bracket)
}

// TestPlanningRunLaterLineAtPeriodStart: where the company confirms
// later, an order of 250 EA asked for in three days is confirmed as P1's
// 200 on that day and 50 on the day the lead time of 10 days ends. In
// weekly lots dated at the period's start the later line's 50 are one
// lot needed by the Monday of its own week, after the run's day; dated by
// the first requirement, by the later line's day. A purchase order of 50
// due before the later line's day covers it either way. A status refusing
// planning leaves the material out, its lots and their day with it. The
// run is read with the lines, their day and their lots of one statement.
func TestPlanningRunLaterLineAtPeriodStart(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Company("2000").Availability.LaterConfirmation = true
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NM", Description: "Not planned here", Planning: config.BlockRefuse}}
	})
	plan, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "0", "replenishment_lead_time_days": 10, "account_id": e.stock, "lot_size": "weekly", "period_lot_date": "period_start"}), "")
	day := e.runDay(t)
	e.confirmedOn(t, "250", day(3))
	later, err := time.Parse(time.DateOnly, day(10))
	if err != nil {
		t.Fatal(err)
	}
	r := e.run(t)
	if got, want := line(t, r, e.bracket)+" "+e.lotDay(t, r), "250 200 0 50 "+pr(0)+" period_start | 50@"+monday(later).Format(time.DateOnly); got != want {
		t.Errorf("at the period's start: got %s, want %s", got, want)
	}
	e.Must(200, "PATCH", plans+"/"+apitest.String(t, plan, "id"), `{"period_lot_date": "first_requirement"}`, tag)
	if got, want := e.lotDay(t, e.run(t)), "first_requirement | 50@"+day(10); got != want {
		t.Errorf("by the first requirement: got %s, want %s", got, want)
	}
	e.orderedBy(t, "PO1", "released", "50", day(8))
	for _, c := range []struct{ name, set, want string }{
		{"a receipt before the later line, by the first requirement", "", "250 200 50 0 - first_requirement | -"},
		{"a receipt before the later line, at the period's start", `{"period_lot_date": "period_start"}`, "250 200 50 0 - period_start | -"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.set != "" {
				_, now := e.Must(200, "GET", plans+"/"+apitest.String(t, plan, "id"), "", "")
				e.Must(200, "PATCH", plans+"/"+apitest.String(t, plan, "id"), c.set, now)
			}
			r := e.run(t)
			if got := line(t, r, e.bracket) + " " + e.lotDay(t, r); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
	pgtest.Exec(t, `UPDATE materials.plant_data SET status = 'NM' WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1)
	if got := line(t, e.run(t), e.bracket); got != "none" {
		t.Errorf("refused for planning, at the period's start: got %s, want no line", got)
	}
}

// TestPlanningRunUnderDeliveryToleranceAtPeriodStart (S1e3 × S2k5): the
// bracket in weekly lots, ordered 300 for a week after the run's day
// against 200 in stock, with PO1 of 100 due in three days delivered
// completely within its under-delivery tolerance of 5% (96 received): its
// rest is no open receipt, and the run proposes the 100 the stock lacks
// whether the lot is dated by its first requirement or at its period's
// start; only the lot's day differs.
func TestPlanningRunUnderDeliveryToleranceAtPeriodStart(t *testing.T) {
	e := setup(t)
	plan, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "0", "account_id": e.stock, "lot_size": "weekly"}), "")
	day := e.runDay(t)
	e.confirmedOn(t, "300", day(7))
	po1 := e.orderedBy(t, "PO1", "released", "100", day(3))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_item SET under_delivery_pct = 5 WHERE tenant_id = $1 AND purchase_order_id = $2`, e.Tenant.ID, po1)
	e.movedOn(t, po1, "101", "96")
	week, err := time.Parse(time.DateOnly, day(7))
	if err != nil {
		t.Fatal(err)
	}
	r := e.run(t)
	if got, want := line(t, r, e.bracket)+" "+e.lotDay(t, r), "300 200 0 100 "+pr(0)+" first_requirement | 100@"+day(7); got != want {
		t.Errorf("by the first requirement: got %s, want %s", got, want)
	}
	e.Must(200, "PATCH", plans+"/"+apitest.String(t, plan, "id"), `{"period_lot_date": "period_start"}`, tag)
	r = e.run(t)
	if got, want := line(t, r, e.bracket)+" "+e.lotDay(t, r), "300 200 0 100 "+pr(1)+" period_start | 100@"+monday(week).Format(time.DateOnly); got != want {
		t.Errorf("at the period's start: got %s, want %s", got, want)
	}
}
