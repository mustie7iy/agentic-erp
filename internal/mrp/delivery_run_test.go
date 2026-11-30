package mrp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// deliverIn gives the bracket the planned delivery time at P1 (nil:
// removes it) through a material change, approved.
func (e env) deliverIn(t *testing.T, days any) {
	t.Helper()
	_, tag := e.Must(200, "GET", "/v1/materials/"+e.bracket, "", "")
	m, _ := e.Must(200, "PATCH", "/v1/materials/"+e.bracket, mustJSON(t, map[string]any{"reason": "Supplier's delivery time",
		"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}, "planned_delivery_days": days}}}), tag)
	e.Approve(t, m["pending_change_id"].(string))
}

// dating is a run's line of the material as "planned_delivery_days
// order_by proposed_late lot-order_by...", "-" for each it leaves out.
func dating(t *testing.T, r map[string]any, material string) string {
	t.Helper()
	or := func(v any) string {
		if v == nil {
			return "-"
		}
		if q, ok := v.(map[string]any); ok {
			return fmt.Sprint(q["value"])
		}
		return fmt.Sprint(v)
	}
	for _, l := range rows(t, r, "lines") {
		if l["material_id"] == material {
			out := []string{or(l["planned_delivery_days"]), or(l["order_by"]), or(l["proposed_late"])}
			for _, x := range rows(t, l, "lot_schedule") {
				out = append(out, or(x["order_by"]))
			}
			return strings.Join(out, " ")
		}
	}
	return "none"
}

// TestPlanningRunPlannedDelivery (S2l2; ADR-0084 As built S2l2): the
// bracket of TestPlanningRunPeriodLots (weekly lots of 30 needed a week
// and two weeks on) given a planned delivery time of 10 days at P1: the
// first lot, needed in 7 days, is to be ordered today and is late; the
// second, needed in 14, by 4 days from today. The line names the days,
// its first lot's order-by day and the 30 late; the requisition is still
// needed by the first lot's day. Lot for lot, the shortage is needed
// today, so all of it is late, ordered today. Without the planned
// delivery time the line names none of it. A run listed shows the same.
func TestPlanningRunPlannedDelivery(t *testing.T) {
	e := setup(t)
	first := e.confirmedOn(t, "150", "")
	today, err := time.Parse(time.DateOnly, first["order_date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	e.confirmedOn(t, "30", day(7))
	e.confirmedOn(t, "25", day(14))
	plan, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "rounding_value": "10"}), "")
	e.deliverIn(t, 10)
	r := e.run(t)
	if got, want := schedule(t, r, e.bracket), "30@"+day(7)+" 30@"+day(14); got != want {
		t.Errorf("the schedule: got %s, want the lots as without a planned delivery time, %s", got, want)
	}
	if got, want := dating(t, r, e.bracket), "10 "+day(0)+" 30 "+day(0)+" "+day(4); got != want {
		t.Errorf("the line's dating: got %s, want %s", got, want)
	}
	if got, _ := e.requisition(t, rows(t, r, "lines")[0]["requisition_id"].(string)); !strings.Contains(got, " "+day(7)+" ") {
		t.Errorf("the requisition: got %s, want it still needed by the first lot's day %s", got, day(7))
	}
	listed, _ := e.Must(200, "GET", runs+"?plant_id="+e.p1.String(), "", "")
	if got, want := dating(t, rows(t, listed, "items")[0], e.bracket), "10 "+day(0)+" 30 "+day(0)+" "+day(4); got != want {
		t.Errorf("the run listed: got %s, want %s", got, want)
	}
	e.Must(200, "PATCH", plans+"/"+plan["id"].(string), `{"lot_size": "lot_for_lot", "rounding_value": null}`, tag)
	if got, want := dating(t, e.run(t), e.bracket), "10 "+day(0)+" 55"; got != want {
		t.Errorf("lot for lot: got %s, want %s, all of it late", got, want)
	}
	e.deliverIn(t, nil)
	if got := dating(t, e.run(t), e.bracket); got != "- - -" {
		t.Errorf("without a planned delivery time: got %s, want none of it", got)
	}
}

// TestPlanningRunPlannedDeliveryWithoutShortage: a material with a
// planned delivery time and nothing short names its days and no order-by
// day.
func TestPlanningRunPlannedDeliveryWithoutShortage(t *testing.T) {
	e := setup(t)
	e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": e.p1, "material_id": e.bracket, "mrp_type": "reorder_point",
		"reorder_point": "10", "account_id": e.stock}), "")
	e.deliverIn(t, 3)
	if got := dating(t, e.run(t), e.bracket); got != "3 - -" {
		t.Errorf("got %s, want the days and no order-by day", got)
	}
}
