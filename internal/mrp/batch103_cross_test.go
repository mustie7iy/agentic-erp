package mrp_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 103S's cross-lane checks of the planning run: delivery tolerances
// (S1e3) against the dated receipts (ADR-0084 As built), and a material's
// status at a plant (S1a5) against the dated receipts and lot sizes.

// movedOn writes a goods movement of the order's item straight into
// procurement: a receipt (101) of the quantity, or a return to the
// supplier (122) of it, entered negative. It moves no stock: the stock the
// run counts is setup's.
func (e env) movedOn(t *testing.T, order uuid.UUID, movementType, qty string) {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO procurement.goods_movement (tenant_id, id, document_number, legal_entity_id, plant_id, movement_type, document_date,
		posting_date, reason, posted_by) VALUES ($1, $2, $3, $4, $5, $6, '2026-11-02', '2026-11-02', CASE WHEN $6 = '122' THEN 'damaged' END, $7)`,
		e.Tenant.ID, id, "GM"+id.String()[24:], e.DE, e.p1, movementType, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.goods_movement_item (tenant_id, goods_movement_id, item_no, purchase_order_id, po_item_no, quantity, uom_code)
		VALUES ($1, $2, 1, $3, 1, CASE WHEN $4 = '122' THEN -$5::numeric ELSE $5::numeric END, 'EA')`, e.Tenant.ID, id, order, movementType, qty)
}

// TestPlanningRunUnderDeliveryTolerance (S1e3 × dated receipts): the
// bracket, reorder point 0 at P1 with 200 EA in stock, is ordered 300
// for a week after the run's day; PO1 of 100, due in three days with an
// under-delivery tolerance of 5%, has received 96. The item is delivered
// completely, so its rest of 4 is no open receipt and the run proposes
// the 100 the stock lacks. A return of 10 to the supplier leaves 86
// received, below the tolerance: the item is open again, and the run
// counts its rest of 14 and proposes 86. Without a tolerance (PO2, due
// the same day, 50 ordered, 49 received) the rest of 1 counts, as
// before, until a buyer sets PO2's item delivery completed by hand
// (V381, migration 000599): then its rest is no open receipt either.
func TestPlanningRunUnderDeliveryTolerance(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	today, err := time.Parse(time.DateOnly, e.run(t)["run_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "300", day(7))
	po1 := e.orderedBy(t, "PO1", "released", "100", day(3))
	pgtest.Unguarded(t, `UPDATE procurement.purchase_order_item SET under_delivery_pct = 5 WHERE tenant_id = $1 AND purchase_order_id = $2`, e.Tenant.ID, po1)
	e.movedOn(t, po1, "101", "96")
	for _, c := range []struct{ name, move, want string }{
		{"delivered completely within the tolerance", "", "300 200 0 100 " + pr(0)},
		{"a return taking it below the tolerance", "10", "300 200 14 86 " + pr(1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.move != "" {
				e.movedOn(t, po1, "122", c.move)
			}
			if got := line(t, e.run(t), e.bracket); got != c.want {
				t.Errorf("the run's line: got %s, want %s", got, c.want)
			}
		})
	}
	po2 := e.orderedBy(t, "PO2", "released", "50", day(3))
	e.movedOn(t, po2, "101", "49")
	if got := line(t, e.run(t), e.bracket); got != "300 200 15 85 "+pr(2) {
		t.Errorf("an item without a tolerance: got %s, want its rest of 1 counted beside PO1's 14", got)
	}
	pgtest.Unguarded(t, `INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
		VALUES ($1, $2, 1, 1, true, $1)`, e.Tenant.ID, po2)
	if got := line(t, e.run(t), e.bracket); got != "300 200 14 86 "+pr(3) {
		t.Errorf("PO2's item completed by hand: got %s, want its rest of 1 no longer counted", got)
	}
}

// TestPlanningRunPlantStatusDated (S1a5 × dated receipts and period lots):
// the bracket in weekly lots rounded to 10, with orders due today, in a
// week and in a fortnight and a purchase order of 10 due in ten days, is
// planned in two weekly lots, 20 and 30, against a shortage of 45. A
// status refusing purchasing alone leaves the run planning it the same,
// lots and days unchanged (its requisition is proposed; a purchase order
// of it is what the status refuses); one refusing planning leaves it out
// whatever its receipts and lots.
func TestPlanningRunPlantStatusDated(t *testing.T) {
	e := setupWith(t, func(c *config.Config) {
		valued(c)
		c.Materials.PlantStatuses = []config.PlantStatus{{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse},
			{Code: "NM", Description: "Not planned here", Planning: config.BlockRefuse}}
	})
	today, err := time.Parse(time.DateOnly, e.confirmedOn(t, "150", "")["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "30", day(7))
	e.confirmedOn(t, "25", day(14))
	e.orderedBy(t, "PO1", "released", "10", day(10))
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10"}), "")
	planned := func(t *testing.T) string {
		t.Helper()
		r := e.run(t)
		l := line(t, r, e.bracket)
		if i := strings.LastIndex(l, " PR"); i >= 0 {
			l = l[:i] // each run's proposal takes the next number
		}
		return l + " | " + schedule(t, r, e.bracket)
	}
	unblocked := planned(t)
	if want := "205 200 10 45 | 20@" + day(7) + " 30@" + day(14); unblocked != want {
		t.Fatalf("without a status: got %s, want %s", unblocked, want)
	}
	for _, c := range []struct{ name, code, want string }{
		{"refusing purchasing alone", "NP", unblocked},
		{"refusing planning", "NM", "none | none"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pgtest.Exec(t, `UPDATE materials.plant_data SET status = $3 WHERE material_id = $1 AND plant_id = $2`, e.bracket, e.p1, c.code)
			if got := planned(t); got != c.want {
				t.Errorf("the run: got %s, want %s", got, c.want)
			}
		})
	}
}
