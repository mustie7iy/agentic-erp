package mrp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// runSop starts a run of P1 counting the approved S&OP plan as demand,
// carries it out and returns it.
func (e env) runSop(t *testing.T) map[string]any {
	t.Helper()
	op, _ := e.Must(202, "POST", runs, mustJSON(t, map[string]any{"plant_id": e.p1, "sop_plan_demand": true}), "")
	in := workflows.MrpInput{TenantID: e.Tenant.ID, RunID: uuid.MustParse(strings.TrimPrefix(op["resource"].(string), runs+"/")),
		OperationID: uuid.MustParse(op["id"].(string))}
	if err := planner(t).Plan(context.Background(), in); err != nil {
		t.Fatalf("plan: %v", err)
	}
	r, _ := e.Must(200, "GET", runs+"/"+in.RunID.String(), "", "")
	return r
}

// planLine is a run's line of the material as "demand plan_quantity
// plan_demand order_demand shortage", "-" for each plan field absent.
func planLine(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == material {
			q := func(f string) any {
				if v, ok := l[f].(map[string]any); ok {
					return v["value"]
				}
				return "-"
			}
			return fmt.Sprintf("%v %v %v %v %v", q("demand"), q("plan_quantity"), q("plan_demand"), q("order_demand"), q("shortage"))
		}
	}
	return "none"
}

// sopOf is a run's S&OP fields as "sop_plan_demand sop_plan_number", "-"
// for no number.
func sopOf(r map[string]any) string {
	n := any("-")
	if v, ok := r["sop_plan_number"]; ok {
		n = v
	}
	return fmt.Sprintf("%v %v", r["sop_plan_demand"], n)
}

// TestPlanningRunSopDemand (ADR-0084 As built, the S&OP plan as demand;
// product owner 2026-11-30): company 2000's approved plan of the brackets
// group, 100 EA in the first month and 30 in the second, is split by the
// review's forecast: the first month all the bracket's (its order of 40
// is the group's whole forecast), the second, with no forecast, evenly
// between the bracket and a second bracket. The order of 40 due now
// consumes 40 of the bracket's 100, so the bracket's demand is the order's
// 40 and the plan's 60 + 15, below its stock of 200 by 85, 65 short of its
// reorder point of 150; the second bracket's demand is the plan's 15. The
// run names the version; a version fixed later changes nothing of it, and
// the next run names that one. A run without the option plans by its
// orders alone, as before.
func TestPlanningRunSopDemand(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "150")
	second := e.material(t, "Second bracket", "raw_material")
	e.plan(t, second, "0")
	e.confirmed(t, "2 BOX")
	p, tag := e.review(t, 2)
	m1, m2, _, _ := months(t, p)
	id := p["id"].(string)
	_, tag = e.Must(200, "PATCH", sops+"/"+id, fmt.Sprintf(`{"consensus": {"BRACKETS/EA/%s": "100", "BRACKETS/EA/%s": "30"}}`, m1, m2), tag)
	e.Must(200, "POST", sops+"/"+id+":fix", "", tag)
	r := e.runSop(t)
	if got := sopOf(r); got != "true 1" || r["sop_plan_id"] != id {
		t.Errorf("the run's plan: got %s %v, want true 1 %s", got, r["sop_plan_id"], id)
	}
	for material, want := range map[string]string{e.bracket: "115 115 75 40 65", second: "15 15 15 0 15"} {
		if got := planLine(t, r, material); got != want {
			t.Errorf("material %s: got %s, want %s", material, got, want)
		}
	}
	next, ntag := e.review(t, 1)
	e.Must(200, "POST", sops+"/"+next["id"].(string)+":fix", "", ntag)
	again, _ := e.Must(200, "GET", runs+"/"+r["id"].(string), "", "")
	if got := sopOf(again) + " " + planLine(t, again, e.bracket); got != "true 1 115 115 75 40 65" {
		t.Errorf("the finished run after version 2 was fixed: got %s, want true 1 115 115 75 40 65", got)
	}
	if got := sopOf(e.runSop(t)); got != "true 2" {
		t.Errorf("the next run's plan: got %s, want true 2", got)
	}
	plain := e.run(t)
	if got := sopOf(plain) + " " + planLine(t, plain, e.bracket); got != "false - 40 - - - 0" {
		t.Errorf("a run without the option: got %s, want false - 40 - - - 0", got)
	}
	var detail string
	pgtest.Scan(t, `SELECT detail::text FROM audit.audit_event WHERE tenant_id = $1 AND action = 'mrp.run.start' AND object_id = $2::uuid`,
		[]any{e.Tenant.ID, r["id"]}, &detail)
	if !strings.Contains(detail, `"sop_plan_id": "`+id+`"`) || !strings.Contains(detail, `"sop_plan_number": 1`) {
		t.Errorf("the run's start audited: got %s, want the plan named", detail)
	}
}

// TestPlanningRunSopDemandWithoutPlan: a run counting the approved plan
// where company 2000 has fixed none (a draft is no approved plan) plans
// exactly as a run without the option, naming no plan.
func TestPlanningRunSopDemandWithoutPlan(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "250")
	e.confirmed(t, "2 BOX")
	e.review(t, 1) // a draft
	without := strings.Fields(line(t, e.run(t), e.bracket))
	r := e.runSop(t)
	with := strings.Fields(line(t, r, e.bracket))
	if got, want := strings.Join(with[:4], " "), strings.Join(without[:4], " "); got != want || got != "40 200 0 90" {
		t.Errorf("with the option and no plan: got %s, want %s as without it (40 200 0 90)", got, want)
	}
	if got := sopOf(r) + " " + planLine(t, r, e.bracket); got != "true - 40 - - - 90" {
		t.Errorf("the run: got %s, want true - 40 - - - 90", got)
	}
	var today time.Time
	pgtest.Scan(t, `SELECT current_date`, nil, &today)
	e.fixedPlan(t, 2, today.AddDate(0, 0, 1), "EA", [3]string{"5", "5", "5"}, split{uuid.New(), e.bracket, "1"}) // all of it another plant's
	other := e.runSop(t)
	if got := sopOf(other) + " " + planLine(t, other, e.bracket); got != "true 2 40 0 0 40 90" {
		t.Errorf("a plan of another plant: got %s, want true 2 40 0 0 40 90", got)
	}
}

// TestSopDemandDatabaseFailures: starting a run that counts the approved
// plan, of a company with none (P9's), and carrying one out that reads a
// plan whose month of the run's day has begun, outside a unit of work and
// with each of their database statements failing in turn.
func TestSopDemandDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	e.plan(t, e.bracket, "0")
	e.issue(t, "1")
	var day time.Time
	pgtest.Scan(t, `SELECT posting_date FROM inventory.material_document WHERE tenant_id = $1 AND movement_type = '201'`, []any{e.Tenant.ID}, &day)
	e.fixedPlan(t, 1, day, "EA", [3]string{"1", "1", "1"}, split{e.p1, e.bracket, "1"})
	op, _ := e.Must(202, "POST", runs, mustJSON(t, map[string]any{"plant_id": e.p1, "sop_plan_demand": true}), "")
	queued := uuid.MustParse(strings.TrimPrefix(op["resource"].(string), runs+"/"))
	for name, call := range map[string]func(ctx context.Context) error{
		"start": func(ctx context.Context) error {
			_, err := h.StartMrpRun(ctx, &gen.MrpRunStart{PlantID: e.p9, SopPlanDemand: gen.NewOptBool(true)}, gen.StartMrpRunParams{})
			return err
		},
		"plan": func(ctx context.Context) error { return h.PlanRun(ctx, queued) },
	} {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got nil error, want an error")
			}
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}

// fixedPlan writes version n of company 2000's S&OP plan straight into
// the database, fixed: reviewed the day before the first of the month
// before day's, for three months; a line of the brackets group in the
// unit per month with its consensus, and the splits given per month as
// plant, material and forecast. Its review is the one the run reads: the
// test writes what no review can, a horizon whose first month has ended.
func (e env) fixedPlan(t *testing.T, n int, day time.Time, unit string, consensus [3]string, splits ...split) string {
	t.Helper()
	first := time.Date(day.Year(), day.Month()-1, 1, 0, 0, 0, 0, time.UTC)
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO mrp.sop_plan (tenant_id, id, legal_entity_id, number, as_of, first_day, last_day, months, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 3, $8, $8)`, e.Tenant.ID, id, e.DE, n, first.AddDate(0, 0, -1), first, first.AddDate(0, 3, -1),
		e.Tenant.Human.ID)
	for i, c := range consensus {
		month := first.AddDate(0, i, 0)
		pgtest.Exec(t, `INSERT INTO mrp.sop_plan_line (tenant_id, plan_id, material_group, uom_code, month, first_day, last_day, materials, forecast, orders,
			stock, purchase_orders, stock_transports, proposals, consensus) VALUES ($1, $2, 'BRACKETS', $3, $4, $4, $5, 1, 0, 0, 0, 0, 0, 0, $6::numeric)`,
			e.Tenant.ID, id, unit, month, month.AddDate(0, 1, -1), c)
		for _, s := range splits {
			pgtest.Exec(t, `INSERT INTO mrp.sop_plan_split (tenant_id, plan_id, material_group, uom_code, month, plant_id, material_id, forecast)
				VALUES ($1, $2, 'BRACKETS', $3, $4, $5, $6, $7::numeric)`, e.Tenant.ID, id, unit, month, s.plant, s.material, s.forecast)
		}
	}
	pgtest.Exec(t, `UPDATE mrp.sop_plan SET status = 'fixed', fixed_at = now(), fixed_by = $2, version = version + 1 WHERE id = $1`, id, e.Tenant.Human.ID)
	return id.String()
}

// split is a version's forecast of a material at a plant in each month.
type split struct {
	plant    uuid.UUID
	material string
	forecast string
}

// TestPlanningRunSopDemandConsumption: a plan whose first month has ended
// counts it no more; the bracket's quarter of the month of the run's day
// (the plan's forecast is 1 at P1 and 3 at another plant: 100 of 400) is
// consumed by its order of 20 due now and the 30 issued at P1 today, 50
// left; its quarter of the next month (5 of 20) is consumed by nothing.
// The bracket's demand is the order's 20 and the plan's 55, of 105.
func TestPlanningRunSopDemandConsumption(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	e.issue(t, "30")
	e.confirmed(t, "1 BOX")
	var day time.Time
	pgtest.Scan(t, `SELECT posting_date FROM inventory.material_document WHERE tenant_id = $1 AND movement_type = '201'`, []any{e.Tenant.ID}, &day)
	e.fixedPlan(t, 1, day, "EA", [3]string{"1000", "400", "20"}, split{e.p1, e.bracket, "1"}, split{uuid.New(), e.bracket, "3"})
	r := e.runSop(t)
	if r["run_date"] != day.Format(time.DateOnly) {
		t.Fatalf("the run's day: got %v, want the issue's %s (the test spans midnight: run it again)", r["run_date"], day.Format(time.DateOnly))
	}
	if got := planLine(t, r, e.bracket); got != "75 105 55 20 0" {
		t.Errorf("the bracket: got %s, want 75 105 55 20 0", got)
	}
}

// TestPlanningRunSopDemandRefused: the approved plan reviewed before
// reviews kept their splits is refused at the start (409
// mrp.sop_plan_not_split), nothing queued; one whose split is in a unit
// the material no longer has fails the run (mrp.unit_not_convertible).
func TestPlanningRunSopDemandRefused(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	day := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC) // the plan's months need not hold the run's day: it is refused before
	e.fixedPlan(t, 1, day, "EA", [3]string{"1", "1", "1"})
	e.Problem(409, "mrp.sop_plan_not_split", "POST", runs, mustJSON(t, map[string]any{"plant_id": e.p1, "sop_plan_demand": true}), "")
	var queued int
	pgtest.Scan(t, `SELECT count(*) FROM mrp.run WHERE tenant_id = $1`, []any{e.Tenant.ID}, &queued)
	if queued != 0 {
		t.Errorf("runs after the refusal: got %d, want none", queued)
	}
	var today time.Time
	pgtest.Scan(t, `SELECT current_date`, nil, &today)
	e.fixedPlan(t, 2, today.AddDate(0, 0, 1), "KG", [3]string{"1", "1", "1"}, split{e.p1, e.bracket, "1"}) // the month of today or tomorrow is in it
	if got := failure(e.runSop(t)); got != "failed mrp.unit_not_convertible" {
		t.Errorf("a split in a unit the bracket has not: got %s, want failed mrp.unit_not_convertible", got)
	}
}

// TestTransportDueInARemovedUnit: a stock transport order the plant
// supplies in a unit the material no longer has cannot be counted as its
// demand (counted apart from the orders, which consume a plan's months),
// so the run fails rather than plan with less than is ordered.
func TestTransportDueInARemovedUnit(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO procurement.stock_transport_order (tenant_id, id, legal_entity_id, fiscal_year, number, supplying_plant_id,
		receiving_plant_id, order_date, status, created_by, updated_by) VALUES ($1, $2, $3, 2026, 'ST1', $4, gen_random_uuid(), '2026-11-01', 'open', $5, $5)`,
		e.Tenant.ID, id, e.DE, e.p1, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO procurement.stock_transport_order_item (tenant_id, order_id, item_no, material_id, quantity, uom_code, base_quantity,
		supplying_storage_location_id, receiving_storage_location_id) VALUES ($1, $2, 1, $3, 2, 'BOX', 40, gen_random_uuid(), gen_random_uuid())`,
		e.Tenant.ID, id, e.bracket)
	pgtest.Exec(t, `DELETE FROM materials.unit_conversion WHERE material_id = $1`, e.bracket)
	if got := failure(e.run(t)); got != "failed mrp.unit_not_convertible" {
		t.Errorf("got %s, want failed mrp.unit_not_convertible", got)
	}
}

// failure is a run's status and its error's code, "<status> <nil>" for a
// run without an error rather than a panic on the missing object.
func failure(r map[string]any) string {
	failed, _ := r["error"].(map[string]any) // a run without an error reads as <nil>, which no want holds
	return fmt.Sprint(r["status"], " ", failed["code"])
}
