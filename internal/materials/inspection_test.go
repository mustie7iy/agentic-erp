package materials_test

import (
	"fmt"
	"testing"
)

// Receipts into quality inspection at a plant (ADR-0082 As built S1c4).

// inspecting is whether the material's plant with the code sends its
// receipts into quality inspection, as the read gives it.
func inspecting(t *testing.T, m map[string]any, code string) any {
	t.Helper()
	for _, p := range rows(t, m, "plants") {
		if p["plant_code"] == code {
			return p["receipts_to_quality_inspection"]
		}
	}
	t.Fatalf("plant %s: got none in %v", code, m["plants"])
	return nil
}

// inspectedAtP1 is a request's plant P1 in S1 that sends its receipts
// into quality inspection when inspect is true or false, saying nothing
// when it is nil.
func (e env) inspectedAtP1(inspect any) []any {
	p := map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}
	if inspect != nil {
		p["receipts_to_quality_inspection"] = inspect
	}
	return []any{p}
}

// TestInspectionOnCreate: a material is created with a plant that sends
// its receipts into quality inspection, false when the request does not
// say; the read and the event name it; a serial-managed material's plant
// does not, naming the field.
func TestInspectionOnCreate(t *testing.T) {
	e := setup(t)
	m := e.create(t, map[string]any{"plants": e.inspectedAtP1(true)})
	if got := inspecting(t, m, "P1"); got != true {
		t.Errorf("P1 inspecting: got %v, want true", got)
	}
	ev := e.events(t, "material_changed", m["id"].(string))
	if len(ev) != 1 {
		t.Fatalf("events: got %d, want 1", len(ev))
	}
	if got := rows(t, ev[0], "plants")[0]["receipts_to_quality_inspection"]; got != true {
		t.Errorf("the event's plant: got %v, want true", got)
	}
	without := e.create(t, map[string]any{"description": "Copper wire", "material_group": "WIRE"})
	if got := inspecting(t, without, "P1"); got != false {
		t.Errorf("a plant that does not say: got %v, want false", got)
	}
	got := e.Problem(422, "materials.inspection_not_supported", "POST", path, e.bracket(t, map[string]any{"description": "Torque wrench",
		"serial_managed": true, "plants": e.inspectedAtP1(true)}), "")
	if field(got) != "plants[0].receipts_to_quality_inspection" {
		t.Errorf("field: got %v, want plants[0].receipts_to_quality_inspection", field(got))
	}
	e.create(t, map[string]any{"description": "Torque wrench", "serial_managed": true, "plants": e.inspectedAtP1(false)})
}

// TestInspectionOnChange: sending a plant's receipts into quality
// inspection is a change of the plant, approved as its storage locations
// are; the change shows it, the audit names the plants before and after; a
// plant sent without it keeps what it has, and false stops it; resending
// the plant as it is changes nothing; a serial-managed material's plant is
// refused it.
func TestInspectionOnChange(t *testing.T) {
	e := setup(t)
	id := e.active(t, nil)["id"].(string)
	set := mustJSON(t, map[string]any{"plants": e.inspectedAtP1(true)})
	ch := e.change(t, id, set)
	req, _ := ch["requested"].(map[string]any)
	if p := rows(t, req, "plants"); len(p) != 1 || p[0]["receipts_to_quality_inspection"] != true {
		t.Errorf("the change's plants: got %v, want P1 inspecting", req["plants"])
	}
	e.Approve(t, ch["id"].(string))
	m, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got := inspecting(t, m, "P1"); got != true {
		t.Errorf("P1 inspecting: got %v, want true", got)
	}
	audit := e.audits(t, ch["id"].(string), "materials.change.request")
	if len(audit) != 1 {
		t.Fatalf("change requests audited: got %d, want 1", len(audit))
	}
	const key = "plants_receiving_into_quality_inspection"
	if got, want := fmt.Sprint(audit[0]["before"].(map[string]any)[key], audit[0]["after"].(map[string]any)[key]), "[] ["+e.p1.String()+"]"; got != want {
		t.Errorf("the audit's plants before and after: got %s, want %s", got, want)
	}
	e.Problem(422, "materials.nothing_to_change", "PATCH", path+"/"+id, set, `"3"`)
	moved := e.changed(t, id, mustJSON(t, map[string]any{"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1, e.s2}}}}))
	if got := inspecting(t, moved, "P1"); got != true {
		t.Errorf("P1 inspecting after a change of its storage locations: got %v, want true, kept", got)
	}
	stopped := e.changed(t, id, mustJSON(t, map[string]any{"plants": e.inspectedAtP1(false)}))
	if got := inspecting(t, stopped, "P1"); got != false {
		t.Errorf("P1 inspecting after false: got %v, want false", got)
	}
	wrench := e.active(t, map[string]any{"description": "Torque wrench", "serial_managed": true})["id"].(string)
	got := e.Problem(422, "materials.inspection_not_supported", "PATCH", path+"/"+wrench, set, `"2"`)
	if field(got) != "plants[0].receipts_to_quality_inspection" {
		t.Errorf("field: got %v, want plants[0].receipts_to_quality_inspection", field(got))
	}
}
