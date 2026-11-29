package materials_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/materials"
)

// statuses are two plant statuses (ADR-0082 As built S1a5): NP refuses
// purchasing, BL purchasing, sales and planning.
var statuses = config.Materials{PlantStatuses: []config.PlantStatus{
	{Code: "NP", Description: "Not purchased here", Purchasing: config.BlockRefuse},
	{Code: "BL", Description: "Blocked at the plant", Purchasing: config.BlockRefuse, Sales: config.BlockRefuse, Planning: config.BlockRefuse},
}}

// plantStatus is the status the material's plant with the code shows,
// as "code description valid_from blocks", "" for none.
func plantStatus(t *testing.T, m map[string]any, code string) string {
	t.Helper()
	for _, p := range rows(t, m, "plants") {
		if p["plant_code"] != code {
			continue
		}
		s, ok := p["status"].(map[string]any)
		if !ok {
			return ""
		}
		return fmt.Sprintf("%v %v %v %v", s["code"], s["description"], s["valid_from"], s["blocks"])
	}
	t.Fatalf("plant %s: got none in %v", code, m["plants"])
	return ""
}

// atP1 is a request's plant P1 in S1 with the status and valid-from day,
// each left out when "".
func (e env) atP1(status, from string) []any {
	p := map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}}
	if status != "" {
		p["status"] = status
	}
	if from != "" {
		p["status_valid_from"] = from
	}
	return []any{p}
}

// TestPlantStatusOnCreate: a material is created with a status at a plant
// the configuration lists, from a day; the read describes it and says what
// it refuses, and the event names its code. A status the configuration
// does not list, and a valid-from day without a status, are refused naming
// the field.
func TestPlantStatusOnCreate(t *testing.T) {
	e := setup(t)
	e.configure(t, statuses)
	for name, c := range map[string]struct {
		status, from, code, field string
	}{
		"a status not configured":      {"XX", "", "materials.unknown_plant_status", "plants[0].status"},
		"a valid-from day without one": {"", "2026-12-01", "materials.invalid_plant_status", "plants[0].status_valid_from"},
	} {
		t.Run(name, func(t *testing.T) {
			got := e.Problem(422, c.code, "POST", path, e.bracket(t, map[string]any{"plants": e.atP1(c.status, c.from)}), "")
			if field(got) != c.field {
				t.Errorf("field: got %v, want %s", field(got), c.field)
			}
		})
	}
	m := e.create(t, map[string]any{"plants": e.atP1("NP", "2026-12-01")})
	if got, want := plantStatus(t, m, "P1"), "NP Not purchased here 2026-12-01 [purchasing]"; got != want {
		t.Errorf("status at P1: got %s, want %s", got, want)
	}
	ev := e.events(t, "material_changed", m["id"].(string))
	if len(ev) != 1 {
		t.Fatalf("events: got %d, want 1", len(ev))
	}
	p := rows(t, ev[0], "plants")[0]
	if got := fmt.Sprintf("%v %v", p["status"], p["status_valid_from"]); got != "NP 2026-12-01" {
		t.Errorf("the event's status: got %s, want NP 2026-12-01", got)
	}
	without := e.create(t, map[string]any{"description": "Copper wire", "material_group": "WIRE"})
	if got := plantStatus(t, without, "P1"); got != "" {
		t.Errorf("a plant without a status: got %s, want none", got)
	}
}

// TestPlantStatusOnChange: setting a status at a plant is a change of the
// plant, approved as its storage locations are; the change shows it, the
// audit names it before and after; a plant sent without its status keeps
// it through a change of its storage locations, and only an explicit null
// lifts it; a status the configuration does not list, or a valid-from day
// without a status value, is refused; resending the plant as it is
// changes nothing.
func TestPlantStatusOnChange(t *testing.T) {
	e := setup(t)
	e.configure(t, statuses)
	id := e.active(t, nil)["id"].(string)
	set := mustJSON(t, map[string]any{"plants": e.atP1("BL", "")})
	ch := e.change(t, id, set)
	req, _ := ch["requested"].(map[string]any)
	if p := rows(t, req, "plants"); len(p) != 1 || p[0]["status"] != "BL" || p[0]["status_valid_from"] != nil {
		t.Errorf("the change's plants: got %v, want P1 with status BL from no day", req["plants"])
	}
	e.Approve(t, ch["id"].(string))
	m, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got, want := plantStatus(t, m, "P1"), "BL Blocked at the plant <nil> [purchasing sales planning]"; got != want {
		t.Errorf("status at P1: got %s, want %s", got, want)
	}
	audit := e.audits(t, ch["id"].(string), "materials.change.request")
	if len(audit) != 1 {
		t.Fatalf("change requests audited: got %d, want 1", len(audit))
	}
	if got := fmt.Sprint(audit[0]["before"].(map[string]any)["plant_statuses"], audit[0]["after"].(map[string]any)["plant_statuses"]); !strings.Contains(got,
		"map[] map["+e.p1.String()+":map[status:BL status_valid_from:]]") {
		t.Errorf("the audit's statuses before and after: got %s, want none, then BL at P1", got)
	}
	e.Problem(422, "materials.nothing_to_change", "PATCH", path+"/"+id, set, `"3"`)
	e.Problem(422, "materials.unknown_plant_status", "PATCH", path+"/"+id, mustJSON(t, map[string]any{"plants": e.atP1("XX", "")}), `"3"`)
	e.Problem(422, "materials.invalid_plant_status", "PATCH", path+"/"+id, mustJSON(t, map[string]any{"plants": e.atP1("", "2026-12-01")}), `"3"`)
	moved := e.changed(t, id, mustJSON(t, map[string]any{"plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1, e.s2}}}}))
	if got, want := plantStatus(t, moved, "P1"), "BL Blocked at the plant <nil> [purchasing sales planning]"; got != want {
		t.Errorf("status at P1 after a change of its storage locations: got %s, want %s kept", got, want)
	}
	if got := plants(t, moved); got != "P1:S1,S2" {
		t.Errorf("plants after the change: got %s, want P1:S1,S2", got)
	}
	lift := e.change(t, id, `{"plants": [{"plant_id": "`+e.p1.String()+`", "storage_location_ids": ["`+e.s1.String()+`"], "status": null}]}`)
	req, _ = lift["requested"].(map[string]any)
	if p := rows(t, req, "plants"); len(p) != 1 || p[0]["status"] != nil {
		t.Errorf("the lifting change's plants: got %v, want P1 without a status, for its approver to see", req["plants"])
	}
	e.Approve(t, lift["id"].(string))
	lifted, _ := e.Must(200, "GET", path+"/"+id, "", "")
	if got := plantStatus(t, lifted, "P1"); got != "" {
		t.Errorf("status at P1 lifted by null: got %s, want none", got)
	}
}

// TestPlantStatusBlocks: a material's status at a plant is in force from
// its valid-from day, at once when it names none, and refuses what the
// configuration says; a plant the material is not extended to, or a status
// the configuration does not list, refuses nothing.
func TestPlantStatusBlocks(t *testing.T) {
	p1, p2, p3 := uuid.New(), uuid.New(), uuid.New()
	m := materials.Material{Number: "MA1", Plants: []materials.Plant{{PlantID: p1, Status: "NP", StatusValidFrom: "2026-12-01"},
		{PlantID: p2, Status: "BL"}, {PlantID: p3, Status: "ZZ"}}}
	day := func(s string) time.Time { return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, len(s)) }
	cases := []struct {
		name     string
		plant    uuid.UUID
		function string
		day      time.Time
		want     string // the status blocking; "" for none
	}{
		{"before its valid-from day", p1, config.FunctionPurchasing, day(""), ""},
		{"on its valid-from day", p1, config.FunctionPurchasing, day("x"), "NP"},
		{"a function it leaves alone", p1, config.FunctionSales, day("xx"), ""},
		{"from no day: at once", p2, config.FunctionPlanning, day(""), "BL"},
		{"a status not configured", p3, config.FunctionPurchasing, day(""), ""},
		{"a plant it is not extended to", uuid.New(), config.FunctionPurchasing, day(""), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, blocked := m.Blocks(c.plant, c.function, c.day, statuses)
			if got := map[bool]string{true: s.Code}[blocked]; got != c.want {
				t.Errorf("blocked by: got %q, want %q", got, c.want)
			}
		})
	}
	if got := m.StatusAt(p3, day("")); got != "ZZ" {
		t.Errorf("status at P3: got %q, want ZZ", got)
	}
	bl, _ := statuses.PlantStatus("BL") // configured above
	if got, want := m.BlockedText(bl, "a new sales order item"), "Material MA1 has status BL (Blocked at the plant) at the plant, which refuses a new sales order item"; !strings.HasPrefix(got, want) {
		t.Errorf("text: got %s, want it to begin %s", got, want)
	}
}

// documents is a configuration port that counts its reads and fails when
// told.
type documents struct {
	reads int
	err   error
}

func (d *documents) Document(context.Context) (*config.Config, int32, error) {
	d.reads++
	return &config.Config{Materials: statuses}, 1, d.err
}

// TestBlocking: the configuration and the day are read only for a
// material with a status at the plant, and their failures are the call's.
func TestBlocking(t *testing.T) {
	p1, p2 := uuid.New(), uuid.New()
	m := materials.Material{Number: "MA1", Plants: []materials.Plant{{PlantID: p1, Status: "BL"}, {PlantID: p2}}}
	failed := errors.New("failed")
	days := 0
	today := func(context.Context) (time.Time, error) {
		days++
		return time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), nil
	}
	docs := &documents{}
	if _, blocked, err := materials.Blocking(context.Background(), docs, m, p2, config.FunctionSales, today); err != nil || blocked || docs.reads+days != 0 {
		t.Errorf("a plant without a status: got blocked %v, error %v, %d reads, want none blocked and no read", blocked, err, docs.reads+days)
	}
	s, blocked, err := materials.Blocking(context.Background(), docs, m, p1, config.FunctionSales, today)
	if err != nil || !blocked || s.Code != "BL" {
		t.Errorf("a plant with BL: got %v %v %v, want BL blocking", s.Code, blocked, err)
	}
	if _, _, err := materials.Blocking(context.Background(), docs, m, p1, config.FunctionSales, func(context.Context) (time.Time, error) {
		return time.Time{}, failed
	}); !errors.Is(err, failed) {
		t.Errorf("the day failing: got %v, want it", err)
	}
	docs.err = failed
	if _, _, err := materials.Blocking(context.Background(), docs, m, p1, config.FunctionSales, today); !errors.Is(err, failed) {
		t.Errorf("the configuration failing: got %v, want it", err)
	}
}

// TestPlantStatusKeptByAnExtension: the SAP load extending a material to
// another storage location of a plant where it has a status keeps the
// status (As built S1a5).
func TestPlantStatusKeptByAnExtension(t *testing.T) {
	e := setup(t)
	e.configure(t, statuses)
	id := uuid.MustParse(e.active(t, map[string]any{"plants": e.atP1("NP", "2026-12-01")})["id"].(string))
	m := materials.Migration{Endpoints: endpoints(t)}
	var got materials.Material
	if err := e.inRequest(t, func(ctx context.Context) error {
		if _, err := m.ExtendMaterial(ctx, id, []materials.PlantInput{{PlantID: e.p1, StorageLocations: []uuid.UUID{e.s1, e.s2}}}, "SAP run"); err != nil {
			return err
		}
		ms, err := materials.Materials{}.Materials(ctx, []uuid.UUID{id})
		got = ms[id]
		return err
	}); err != nil {
		t.Fatal(err)
	}
	p, ok := got.Plant(e.p1)
	if !ok || len(p.StorageLocations) != 2 {
		t.Fatalf("P1 after the extension: got %v, want it in S1 and S2", got.Plants)
	}
	if s := p.Status + " " + p.StatusValidFrom; s != "NP 2026-12-01" {
		t.Errorf("the status after the extension: got %s, want NP 2026-12-01 kept", s)
	}
}
