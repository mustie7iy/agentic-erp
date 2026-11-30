package materials_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/materials"
)

// Batch 106S's cross-lane check of a material's plant data: its status
// (S1a5, batch 103S), planned delivery time (S2l2) and receipts into
// quality inspection (S1c4) are three fields of one plant, each kept by a
// request that does not name it.

// plantFields is the plant P1's three fields as the read gives them:
// "status|days|inspection".
func plantFields(t *testing.T, m map[string]any) string {
	t.Helper()
	return fmt.Sprintf("%s|%s|%v", plantStatus(t, m, "P1"), plannedDelivery(t, m, "P1"), inspecting(t, m, "P1"))
}

// atP1With is a request's plant P1 in S1 with the fields given.
func (e env) atP1With(t *testing.T, fields map[string]any) string {
	t.Helper()
	p := map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}
	for k, v := range fields {
		p[k] = v
	}
	return mustJSON(t, map[string]any{"plants": []any{p}})
}

// TestPlantFieldsTogether: a material created with all three at a plant
// shows them in the read and the event; a change naming one of them sets
// that one and keeps the other two; the SAP load extending the plant to
// another storage location keeps all three.
func TestPlantFieldsTogether(t *testing.T) {
	e := setup(t)
	e.configure(t, statuses)
	const np = "NP Not purchased here <nil> [purchasing]"
	m := e.active(t, map[string]any{"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}, "status": "NP",
		"planned_delivery_days": 5, "receipts_to_quality_inspection": true}}})
	if got, want := plantFields(t, m), np+"|5|true"; got != want {
		t.Errorf("P1 created: got %s, want %s", got, want)
	}
	id := m["id"].(string)
	ev := e.events(t, "material_changed", id)
	if p := rows(t, ev[len(ev)-1], "plants")[0]; fmt.Sprintf("%v %v %v", p["status"], p["planned_delivery_days"], p["receipts_to_quality_inspection"]) != "NP 5 true" {
		t.Errorf("the event's plant: got %v, want NP, 5 days and inspecting", p)
	}
	for _, c := range []struct {
		name   string
		fields map[string]any
		want   string
	}{
		{"the days", map[string]any{"planned_delivery_days": 9}, np + "|9|true"},
		{"the inspection", map[string]any{"receipts_to_quality_inspection": false}, np + "|9|false"},
		{"the status", map[string]any{"status": "BL"}, "BL Blocked at the plant <nil> [purchasing sales planning]|9|false"},
		{"the days removed", map[string]any{"planned_delivery_days": nil}, "BL Blocked at the plant <nil> [purchasing sales planning]||false"},
		{"the status lifted", map[string]any{"status": nil, "receipts_to_quality_inspection": true}, "||true"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := plantFields(t, e.changed(t, id, e.atP1With(t, c.fields))); got != c.want {
				t.Errorf("P1 after a change naming %s: got %s, want %s", c.name, got, c.want)
			}
		})
	}
	e.changed(t, id, e.atP1With(t, map[string]any{"status": "NP", "planned_delivery_days": 7}))
	material := uuid.MustParse(id)
	var got materials.Material
	if err := e.inRequest(t, func(ctx context.Context) error {
		if _, err := (materials.Migration{Endpoints: endpoints(t)}).ExtendMaterial(ctx, material,
			[]materials.PlantInput{{PlantID: e.p1, StorageLocations: []uuid.UUID{e.s1, e.s2}}}, "SAP run"); err != nil {
			return err
		}
		ms, err := materials.Materials{}.Materials(ctx, []uuid.UUID{material})
		got = ms[material]
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p, ok := got.Plant(e.p1)
	if !ok || len(p.StorageLocations) != 2 || p.PlannedDeliveryDays == nil {
		t.Fatalf("P1 after the extension: got %+v, want it in S1 and S2 with its days", got.Plants)
	}
	if s := fmt.Sprintf("%s %d %t", p.Status, *p.PlannedDeliveryDays, p.ReceiptsToQualityInspection); s != "NP 7 true" {
		t.Errorf("P1's fields after the extension: got %s, want NP 7 true kept", s)
	}
}
