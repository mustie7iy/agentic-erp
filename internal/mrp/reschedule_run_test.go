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
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// rescheduling is a line's rescheduling proposals as "action kind number
// item quantity unit present>proposed requirement; ..." with the days
// from the run's day ("-" for no item), led by the line's tolerance in
// days ("-" for none); "none" for no line.
func rescheduling(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	today, err := time.Parse(time.DateOnly, r["run_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	days := func(v any) int {
		d, err := time.Parse(time.DateOnly, v.(string))
		if err != nil {
			t.Fatal(err)
		}
		return int(d.Sub(today).Hours() / 24)
	}
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] != material {
			continue
		}
		out := []string{fmt.Sprint(orDash(l["push_out_tolerance_days"]))}
		if _, ok := l["rescheduling"]; !ok {
			return out[0]
		}
		for _, p := range rows(t, l, "rescheduling") {
			q := p["quantity"].(map[string]any)
			out = append(out, fmt.Sprintf("%v %v %v %v %v %v %d>%d %v", p["action"], p["receipt_kind"], p["document_number"], orDash(p["item_no"]),
				q["value"], q["unit"], days(p["present_date"]), days(p["proposed_date"]), p["requirement_kind"]))
		}
		return strings.Join(out, "; ")
	}
	return "none"
}

// orDash is v, "-" for an absent field.
func orDash(v any) any {
	if v == nil {
		return "-"
	}
	return v
}

// TestPlanningRunRescheduling (V462; ADR-0084 As built V462): the
// bracket, reorder point 0 at P1 with 200 EA in stock, is ordered 250 for
// a week after the run's day; an open purchase order of 30 is due in two
// weeks. The run proposes the 50 the stock lacks and proposes bringing
// the order forward to the demand's day, naming it. Ben takes the
// proposal over, needed in three weeks: the next run proposes bringing
// both forward, the requisition as one document without an item, and
// changes neither. Needed by no day, the requisition has no date to
// move, counts on the run's day and covers the demand, so nothing is
// proposed for it or for the order nothing needs any more. The proposals
// are the run's record: the earlier runs still read theirs.
func TestPlanningRunRescheduling(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "0")
	today, err := time.Parse(time.DateOnly, e.run(t)["run_date"].(string)) // a run of nothing short: the company's day
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "250", day(7))
	order := e.orderedBy(t, "PO1", "released", "30", day(14))
	first := e.run(t)
	if got, want := rescheduling(t, first, e.bracket), "-; bring_forward purchase_order PO1 1 30 EA 14>7 sales_order"; got != want {
		t.Errorf("the first run: got %s, want %s", got, want)
	}
	if got := rows(t, rows(t, first, "lines")[0], "rescheduling")[0]["document_id"]; got != order.String() {
		t.Errorf("the proposal's document: got %v, want the order %s", got, order)
	}
	proposal := rows(t, first, "lines")[0]["requisition_id"].(string)
	_, rtag := e.requisition(t, proposal)
	e.Must(200, "PATCH", "/v1/requisitions/"+proposal, fmt.Sprintf(`{"needed_by": %q}`, day(21)), rtag)
	second := e.run(t)
	want := "-; bring_forward purchase_order PO1 1 30 EA 14>7 sales_order; bring_forward requisition " + pr(0) + " - 50 EA 21>7 sales_order"
	if got := rescheduling(t, second, e.bracket); got != want {
		t.Errorf("the second run: got %s, want %s", got, want)
	}
	if got := rows(t, rows(t, second, "lines")[0], "rescheduling")[1]["document_id"]; got != proposal {
		t.Errorf("the second proposal's document: got %v, want the requisition %s", got, proposal)
	}
	var delivery time.Time
	pgtest.Scan(t, `SELECT delivery_date FROM procurement.purchase_order_item WHERE purchase_order_id = $1`, []any{order}, &delivery)
	if got := delivery.Format(time.DateOnly); got != day(14) {
		t.Errorf("the order after the proposals: got due %s, want it unchanged, %s", got, day(14))
	}
	if state, _ := e.requisition(t, proposal); !strings.Contains(state, day(21)) {
		t.Errorf("the requisition after the proposals: got %s, want it unchanged, needed by %s", state, day(21))
	}
	_, rtag = e.requisition(t, proposal)
	e.Must(200, "PATCH", "/v1/requisitions/"+proposal, `{"needed_by": null}`, rtag)
	if got := rescheduling(t, e.run(t), e.bracket); got != "-" {
		t.Errorf("the requisition needed by no day: got %s, want no proposal", got)
	}
	again, _ := e.Must(200, "GET", runs+"/"+second["id"].(string), "", "")
	if got := rescheduling(t, again, e.bracket); got != want {
		t.Errorf("the second run read again: got %s, want its proposals as it made them, %s", got, want)
	}
	listed, _ := e.Must(200, "GET", runs+"?plant_id="+e.p1.String(), "", "")
	for _, r := range rows(t, listed, "items") {
		if r["id"] == first["id"] {
			if got, want := rescheduling(t, r, e.bracket), rescheduling(t, first, e.bracket); got != want {
				t.Errorf("the first run in the list: got %s, want %s", got, want)
			}
		}
	}
}

// TestPlanningRunPushOut (V462): an order of 100 due in three days for a
// demand of 250 in thirty, 200 in stock: the run proposes pushing the
// order out to the demand's day; with a tolerance of 30 days on the plan
// it proposes nothing and the line names the days; with 10 it proposes
// again. The tolerance is the plan's: created with it, changed, removed
// and audited as its other planning data.
func TestPlanningRunPushOut(t *testing.T) {
	e := setup(t)
	p, tag := e.plan(t, e.bracket, "0")
	id := plans + "/" + p["id"].(string)
	today, err := time.Parse(time.DateOnly, e.run(t)["run_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "250", day(30))
	e.orderedBy(t, "PO1", "released", "100", day(3))
	if got, want := rescheduling(t, e.run(t), e.bracket), "-; push_out purchase_order PO1 1 100 EA 3>30 sales_order"; got != want {
		t.Errorf("without a tolerance: got %s, want %s", got, want)
	}
	if _, ok := p["push_out_tolerance_days"]; ok {
		t.Errorf("a plan created without a tolerance: got %v, want none", p["push_out_tolerance_days"])
	}
	p, tag = e.Must(200, "PATCH", id, `{"push_out_tolerance_days": 30}`, tag)
	if p["push_out_tolerance_days"] != float64(30) {
		t.Errorf("changed: got %v, want 30 days", p["push_out_tolerance_days"])
	}
	e.Problem(422, "mrp.nothing_to_change", "PATCH", id, `{"push_out_tolerance_days": 30}`, tag)
	if got := rescheduling(t, e.run(t), e.bracket); got != "30" {
		t.Errorf("within the tolerance: got %s, want the line's 30 days and no proposal", got)
	}
	_, tag = e.Must(200, "PATCH", id, `{"push_out_tolerance_days": 10}`, tag)
	if got, want := rescheduling(t, e.run(t), e.bracket), "10; push_out purchase_order PO1 1 100 EA 3>30 sales_order"; got != want {
		t.Errorf("beyond the tolerance: got %s, want %s", got, want)
	}
	p, tag = e.Must(200, "PATCH", id, `{"push_out_tolerance_days": null}`, tag)
	if v, ok := p["push_out_tolerance_days"]; ok {
		t.Errorf("removed: got %v, want none", v)
	}
	var trail string
	pgtest.Scan(t, `SELECT string_agg(coalesce(detail->'before'->>'push_out_tolerance_days', 'none') || '>' ||
			coalesce(detail->'after'->>'push_out_tolerance_days', 'none'), ',' ORDER BY seq) FROM audit.audit_event
		WHERE tenant_id = $1 AND object_id = $2 AND action = 'mrp.material_plan.change'`, []any{e.Tenant.ID, p["id"]}, &trail)
	if trail != "none>30,30>10,10>none" {
		t.Errorf("the changes' audit: got %q, want none>30,30>10,10>none", trail)
	}
	other, _ := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.material(t, "Clip", "raw_material"),
		"mrp_type": "reorder_point", "reorder_point": "0", "account_id": e.stock, "push_out_tolerance_days": 5}), "")
	var created string
	pgtest.Scan(t, `SELECT detail->>'push_out_tolerance_days' FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2
		AND action = 'mrp.material_plan.create'`, []any{e.Tenant.ID, other["id"]}, &created)
	if other["push_out_tolerance_days"] != float64(5) {
		t.Errorf("created with a tolerance: got %v, want 5 days", other["push_out_tolerance_days"])
	}
	if created != "5" {
		t.Errorf("the creation's audit: got %q, want 5", created)
	}
	for _, days := range []string{"0", "1000"} {
		e.Problem(400, "request.invalid_body", "PATCH", id, `{"push_out_tolerance_days": `+days+`}`, tag)
	}
}

// TestPushOutToleranceChecks (V462): a tolerance the contract bounds is
// still checked by the context for its callers, on creation and on a
// change.
func TestPushOutToleranceChecks(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	p, tag := e.plan(t, e.bracket, "5")
	id := uuid.MustParse(p["id"].(string))
	for _, days := range []int32{0, -1, mrp.MaxPushOutDays + 1} {
		t.Run(fmt.Sprint(days), func(t *testing.T) {
			err := apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				_, err := h.CreatePlan(ctx, mrp.PlanInput{PlantID: e.p1, MaterialID: uuid.MustParse(e.material(t, fmt.Sprint("Bracket ", days), "raw_material")),
					AccountID: e.stock, MRPType: mrp.NoPlanning, ReorderPoint: "0", PushOutDays: &days})
				return err
			})
			if codeOf(err) != "mrp.invalid_push_out_tolerance" {
				t.Errorf("create: got %v, want mrp.invalid_push_out_tolerance", err)
			}
			err = apitest.InRequest(t, e.Tenant, e.Tenant.Human, func(ctx context.Context) error {
				d := &days
				_, err := h.ChangePlan(ctx, id, etag.IfMatch(tag), mrp.PlanChange{PushOutDays: &d})
				return err
			})
			if codeOf(err) != "mrp.invalid_push_out_tolerance" {
				t.Errorf("change: got %v, want mrp.invalid_push_out_tolerance", err)
			}
		})
	}
}

// TestReschedulingDatabaseFailures (V462): a run that proposes
// rescheduling, and the read of one that did, report every statement's
// failure.
func TestReschedulingDatabaseFailures(t *testing.T) {
	e := setup(t)
	h := endpoints(t)
	e.plan(t, e.bracket, "0")
	e.confirmedOn(t, "250", "2099-06-01")
	e.orderedBy(t, "PO1", "released", "30", "2099-06-15")
	done := e.run(t)
	if got := rescheduling(t, done, e.bracket); !strings.Contains(got, "bring_forward purchase_order PO1") {
		t.Fatalf("the run: got %s, want the order proposed brought forward", got)
	}
	queued := e.start(t)
	for name, call := range map[string]func(ctx context.Context) error{
		"plan": func(ctx context.Context) error { return h.PlanRun(ctx, queued.RunID) },
		"get a run": func(ctx context.Context) error {
			_, err := h.GetMrpRun(ctx, gen.GetMrpRunParams{ID: uuid.MustParse(done["id"].(string))})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) { apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call) })
	}
}
