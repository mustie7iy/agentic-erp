package materials_test

import (
	"fmt"
	"testing"
)

// plannedDelivery is the planned delivery time the material's plant with
// the code shows, "" for none.
func plannedDelivery(t *testing.T, m map[string]any, code string) string {
	t.Helper()
	for _, p := range rows(t, m, "plants") {
		if p["plant_code"] == code {
			if d, ok := p["planned_delivery_days"]; ok {
				return fmt.Sprint(d)
			}
			return ""
		}
	}
	t.Fatalf("plant %s: got none in %v", code, m["plants"])
	return ""
}

// atP1In is a request's plant P1 in S1 with the planned delivery time:
// left out when nil, sent as null when null.
func (e env) atP1In(days any, null bool) []any {
	p := map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}
	if days != nil || null {
		p["planned_delivery_days"] = days
	}
	return []any{p}
}

// TestPlannedDeliveryOnCreate (S2l2; ADR-0084 As built S2l2): a material
// is created with a planned delivery time at a plant; the read and the
// event show it; one created without it, or with null, has none.
func TestPlannedDeliveryOnCreate(t *testing.T) {
	e := setup(t)
	m := e.create(t, map[string]any{"plants": e.atP1In(12, false)})
	if got := plannedDelivery(t, m, "P1"); got != "12" {
		t.Errorf("planned delivery at P1: got %q, want 12", got)
	}
	ev := e.events(t, "material_changed", m["id"].(string))
	if len(ev) != 1 {
		t.Fatalf("events: got %d, want 1", len(ev))
	}
	if got := fmt.Sprint(rows(t, ev[0], "plants")[0]["planned_delivery_days"]); got != "12" {
		t.Errorf("the event's planned delivery: got %s, want 12", got)
	}
	for name, plants := range map[string][]any{"left out": e.atP1In(nil, false), "null": e.atP1In(nil, true)} {
		t.Run(name, func(t *testing.T) {
			without := e.create(t, map[string]any{"description": "Copper wire " + name, "material_group": "WIRE", "plants": plants})
			if got := plannedDelivery(t, without, "P1"); got != "" {
				t.Errorf("a plant without a planned delivery time: got %q, want none", got)
			}
			ev := e.events(t, "material_changed", without["id"].(string))
			if p := rows(t, ev[0], "plants")[0]; p["planned_delivery_days"] != nil {
				t.Errorf("the event's planned delivery: got %v, want null", p["planned_delivery_days"])
			}
		})
	}
}

// TestPlannedDeliveryOnChange: giving a plant a planned delivery time is
// a change of the plant, approved as its storage locations are; the
// change shows it, the audit names it before and after; a plant sent
// without it keeps it through a change of its storage locations, only an
// explicit null removes it, and resending the plant as it is changes
// nothing.
func TestPlannedDeliveryOnChange(t *testing.T) {
	e := setup(t)
	id := e.active(t, nil)["id"].(string)
	set := mustJSON(t, map[string]any{"plants": e.atP1In(8, false)})
	ch := e.change(t, id, set)
	req, _ := ch["requested"].(map[string]any)
	if p := rows(t, req, "plants"); len(p) != 1 || fmt.Sprint(p[0]["planned_delivery_days"]) != "8" {
		t.Errorf("the change's plants: got %v, want P1 with 8 days", req["plants"])
	}
	e.Approve(t, ch["id"].(string))
	m, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got := plannedDelivery(t, m, "P1"); got != "8" {
		t.Errorf("planned delivery at P1: got %q, want 8", got)
	}
	audit := e.audits(t, ch["id"].(string), "materials.change.request")
	if len(audit) != 1 {
		t.Fatalf("change requests audited: got %d, want 1", len(audit))
	}
	before, after := audit[0]["before"].(map[string]any)["plant_planned_delivery_days"], audit[0]["after"].(map[string]any)["plant_planned_delivery_days"]
	if got, want := fmt.Sprint(before, after), "map[] map["+e.p1.String()+":8]"; got != want {
		t.Errorf("the audit's planned delivery times before and after: got %s, want %s", got, want)
	}
	e.Problem(422, "materials.nothing_to_change", "PATCH", path+"/"+id, set, `"3"`)
	moved := e.changed(t, id, mustJSON(t, map[string]any{"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1, e.s2}}}}))
	if got := plannedDelivery(t, moved, "P1"); got != "8" {
		t.Errorf("planned delivery at P1 after a change of its storage locations: got %q, want 8 kept", got)
	}
	if got := plants(t, moved); got != "P1:S1,S2" {
		t.Errorf("plants after the change: got %s, want P1:S1,S2", got)
	}
	remove := e.change(t, id, mustJSON(t, map[string]any{"plants": e.atP1In(nil, true)}))
	req, _ = remove["requested"].(map[string]any)
	if p := rows(t, req, "plants"); len(p) != 1 || p[0]["planned_delivery_days"] != nil {
		t.Errorf("the removing change's plants: got %v, want P1 without a planned delivery time, for its approver to see", req["plants"])
	}
	e.Approve(t, remove["id"].(string))
	removed, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got := plannedDelivery(t, removed, "P1"); got != "" {
		t.Errorf("planned delivery at P1 removed by null: got %q, want none", got)
	}
}

// TestPlannedDeliveryBounds: the contract holds a planned delivery time
// to 1 to 999 days.
func TestPlannedDeliveryBounds(t *testing.T) {
	e := setup(t)
	for _, days := range []int{0, 1000} {
		t.Run(fmt.Sprint(days), func(t *testing.T) {
			e.Must(400, "POST", path, e.bracket(t, map[string]any{"plants": e.atP1In(days, false)}), "")
		})
	}
	m := e.create(t, map[string]any{"plants": e.atP1In(999, false)})
	if got := plannedDelivery(t, m, "P1"); got != "999" {
		t.Errorf("planned delivery at P1: got %q, want 999", got)
	}
}
