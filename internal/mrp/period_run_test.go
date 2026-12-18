package mrp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// confirmedOn creates and confirms Northwind's order of the bracket from
// P1 of quantity EA, asked for on the day ("" for none, due on its
// date), and returns the order.
func (e env) confirmedOn(t *testing.T, quantity, day string) map[string]any {
	t.Helper()
	requested := ""
	if day != "" {
		requested = fmt.Sprintf(`, "requested_delivery_date": %q`, day)
	}
	o, _ := e.Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "plant_id": %q%s,
		"items": [{"material_id": %q, "quantity": {"value": %q, "unit": "EA"}, "unit_price": {"amount": "1.00", "currency": "EUR"}, "account_id": %q}]}`,
		e.DE, e.customer, e.p1, requested, e.bracket, quantity, e.revenue), "")
	e.Must(200, "POST", "/v1/sales-orders/"+o["id"].(string)+":confirm", "", `"1"`)
	return o
}

// schedule is a line's lots as "quantity@needed_by ...", "-" for none.
func schedule(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == material {
			var out []string
			for _, x := range rows(t, l, "lot_schedule") {
				out = append(out, fmt.Sprint(x["quantity"].(map[string]any)["value"], "@", x["needed_by"]))
			}
			if len(out) == 0 {
				return "-"
			}
			return strings.Join(out, " ")
		}
	}
	return "none"
}

// TestPlanningRunPeriodLots (ADR-0084 As built, period lot sizes): the
// bracket, reorder point 50 at P1 in weekly lots rounded to 10, has 200
// EA in stock against orders of 150 EA due today, 30 EA a week later and
// 25 EA two weeks later. Today's 150 leave it at 50; the next week's 30
// take it to 20, 30 below, one lot of 30 needed on that order's day; the
// week after, 25 take it to 25, a lot of 25 rounded to 30. The run
// proposes them as the two items of one requisition needed by the first
// lot's day, the line keeping each lot's day; its shortage is the
// reorder point procedure's, 55. Sized lot for lot again, a rerun
// proposes the shortage in one lot needed today, with no schedule.
func TestPlanningRunPeriodLots(t *testing.T) {
	e := setup(t)
	first := e.confirmedOn(t, "150", "")
	today, err := time.Parse(time.DateOnly, first["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	week, fortnight := today.AddDate(0, 0, 7).Format(time.DateOnly), today.AddDate(0, 0, 14).Format(time.DateOnly)
	e.confirmedOn(t, "30", week)
	e.confirmedOn(t, "25", fortnight)
	plan, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10"}), "")
	if got := fmt.Sprint(plan["lot_size"], " ", plan["rounding_value"]); got != "weekly map[unit:EA value:10]" {
		t.Errorf("the plan: got %s, want weekly lots rounded to 10 EA", got)
	}
	r := e.run(t)
	if got := line(t, r, e.bracket); got != "205 200 0 55 "+pr(0) {
		t.Errorf("the line: got %s, want a demand of 205 against 200 in stock, 55 short", got)
	}
	if got := lotLine(t, r, e.bracket) + " " + lotDate(t, r, e.bracket); got != "weekly 60 2 "+pr(0)+" first_requirement" {
		t.Errorf("the line's lots: got %s, want 60 in two weekly lots dated by their first requirement dates", got)
	}
	if got, want := schedule(t, r, e.bracket), "30@"+week+" 30@"+fortnight; got != want {
		t.Errorf("the schedule: got %s, want %s", got, want)
	}
	if got := e.items(t, r, e.bracket); got != "30 EA, 30 EA" {
		t.Errorf("the requisition's items: got %s, want the two lots", got)
	}
	if got, _ := e.requisition(t, rows(t, r, "lines")[0]["requisition_id"].(string)); !strings.Contains(got, " "+week+" ") {
		t.Errorf("the requisition: got %s, want it needed by the first lot's day %s", got, week)
	}
	e.Must(200, "PATCH", plans+"/"+plan["id"].(string), `{"lot_size": "lot_for_lot", "rounding_value": null}`, tag)
	again := e.run(t)
	if got := lotLine(t, again, e.bracket) + " " + schedule(t, again, e.bracket); got != "lot_for_lot 55 1 "+pr(1)+" -" {
		t.Errorf("lot for lot: got %s, want the shortage in one lot, no schedule", got)
	}
	if got, _ := e.requisition(t, rows(t, again, "lines")[0]["requisition_id"].(string)); !strings.Contains(got, " "+today.Format(time.DateOnly)+" ") {
		t.Errorf("lot for lot's requisition: got %s, want it needed by the run's day", got)
	}
	listed, _ := e.Must(200, "GET", runs+"?plant_id="+e.p1.String(), "", "")
	if got, want := schedule(t, rows(t, listed, "items")[0], e.bracket), "30@"+week+" 30@"+fortnight; got != want {
		t.Errorf("the first run listed: got %s, want its schedule %s", got, want)
	}
}

// monday is the Monday of the day's ISO week.
func monday(day time.Time) time.Time { return day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7)) }

// lotDate is a run's line of the material's period_lot_date, "-" when it
// gives none.
func lotDate(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == material {
			if d, ok := l["period_lot_date"].(string); ok {
				return d
			}
			return "-"
		}
	}
	return "none"
}

// TestPlanningRunPeriodLotsAtStart (ADR-0084 As built, a period lot's
// date): the bracket of TestPlanningRunPeriodLots planned in weekly lots
// dated at the period's start proposes the same two lots of 30, each
// needed by the Monday of its order's week (after the run's day: the
// orders are due a week and two weeks on), the requisition by the first;
// the line names the plan's day. Changed to lot for lot while dated at
// the period's start is refused (422 mrp.invalid_lot_size naming
// period_lot_date) and accepted with first_requirement; the lot for lot
// line names no period lot date. Audited before and after.
func TestPlanningRunPeriodLotsAtStart(t *testing.T) {
	e := setup(t)
	first := e.confirmedOn(t, "150", "")
	today, err := time.Parse(time.DateOnly, first["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	week, fortnight := today.AddDate(0, 0, 7), today.AddDate(0, 0, 14)
	e.confirmedOn(t, "30", week.Format(time.DateOnly))
	e.confirmedOn(t, "25", fortnight.Format(time.DateOnly))
	plan, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10", "period_lot_date": "period_start"}), "")
	if got := fmt.Sprint(plan["lot_size"], " ", plan["period_lot_date"]); got != "weekly period_start" {
		t.Errorf("the plan: got %s, want weekly lots dated at the period's start", got)
	}
	r := e.run(t)
	starts := monday(week).Format(time.DateOnly) + " " + monday(fortnight).Format(time.DateOnly)
	if got, want := schedule(t, r, e.bracket), "30@"+monday(week).Format(time.DateOnly)+" 30@"+monday(fortnight).Format(time.DateOnly); got != want {
		t.Errorf("the schedule: got %s, want the two lots on their weeks' Mondays (%s)", got, starts)
	}
	if got := lotLine(t, r, e.bracket) + " " + lotDate(t, r, e.bracket); got != "weekly 60 2 "+pr(0)+" period_start" {
		t.Errorf("the line: got %s, want 60 in two weekly lots dated at the period's start", got)
	}
	if got, _ := e.requisition(t, rows(t, r, "lines")[0]["requisition_id"].(string)); !strings.Contains(got, " "+monday(week).Format(time.DateOnly)+" ") {
		t.Errorf("the requisition: got %s, want it needed by the first lot's Monday", got)
	}
	id := plans + "/" + plan["id"].(string)
	if got := field(e.Problem(422, "mrp.invalid_lot_size", "PATCH", id, `{"lot_size": "lot_for_lot", "rounding_value": null}`, tag)); got != "period_lot_date" {
		t.Errorf("lot for lot at the period's start: got the field %v, want period_lot_date", got)
	}
	plan, _ = e.Must(200, "PATCH", id, `{"lot_size": "lot_for_lot", "rounding_value": null, "period_lot_date": "first_requirement"}`, tag)
	if got := fmt.Sprint(plan["lot_size"], " ", plan["period_lot_date"]); got != "lot_for_lot first_requirement" {
		t.Errorf("the changed plan: got %s, want lot for lot by the first requirement date", got)
	}
	var detail string
	pgtest.Scan(t, `SELECT detail::text FROM audit.audit_event WHERE tenant_id = $1 AND action = 'mrp.material_plan.change'`, []any{e.Tenant.ID}, &detail)
	if !strings.Contains(detail, `"before": {"lot_size": "weekly"`) || !strings.Contains(detail, `"period_lot_date": "period_start"`) ||
		!strings.Contains(detail, `"period_lot_date": "first_requirement"`) {
		t.Errorf("the change's audit: got %s, want the period lot date before and after", detail)
	}
	if got := lotDate(t, e.run(t), e.bracket); got != "-" {
		t.Errorf("the lot for lot line: got %s, want no period lot date", got)
	}
}

// TestPlanningRunPeriodTooManyLots: a weekly plan whose maximum lot size
// splits a week's need into more than 100 lots fails the run with
// mrp.too_many_lots, proposing nothing.
func TestPlanningRunPeriodTooManyLots(t *testing.T) {
	e := setup(t)
	e.confirmedOn(t, "201.01", "")
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "0", "account_id": e.stock, "lot_size": "weekly", "maximum_lot_size": "0.01"}), "")
	r := e.run(t)
	errObj, _ := r["error"].(map[string]any)
	if got := fmt.Sprint(r["status"], " ", errObj["code"]); got != "failed mrp.too_many_lots" {
		t.Errorf("got %s, want the run failed with mrp.too_many_lots", got)
	}
	if got := e.proposals(t); len(got) != 0 {
		t.Errorf("the proposals: got %v, want none", got)
	}
}
