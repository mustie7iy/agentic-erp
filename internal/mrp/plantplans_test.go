package mrp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/mrp"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// planning is each plant of a material's read with its planning data, by
// plant code: "P1 reorder_point 30 EA lot_for_lot -" (the lead time, "-"
// for none), "P2 none" for a plant without.
func planning(m map[string]any) string {
	var out []string
	for _, p := range m["plants"].([]any) {
		plant := p.(map[string]any)
		pl, ok := plant["planning"].(map[string]any)
		if !ok {
			out = append(out, fmt.Sprint(plant["plant_code"], " none"))
			continue
		}
		q := pl["reorder_point"].(map[string]any)
		lead, ok := pl["replenishment_lead_time_days"]
		if !ok {
			lead = "-"
		}
		out = append(out, fmt.Sprint(plant["plant_code"], " ", pl["mrp_type"], " ", q["value"], " ", q["unit"], " ", pl["lot_size"], " ", lead))
	}
	return strings.Join(out, "; ")
}

// planReader is a person of the tenant who reads materials and holds
// nothing else: not the planning data (mrp.plan.read).
func (e env) planReader(t *testing.T) pgtest.Actor {
	t.Helper()
	a := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	a.Subject = "human|" + a.ID.String()
	role := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, 'viewer', 'viewer', 'active', $3, $3)`,
		e.Tenant.ID, role, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'materials.material.read', current_date - 1, $3)`, e.Tenant.ID, role, e.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, 'viewer', true, 'active', $2, $2)`, e.Tenant.ID, a.ID, pgtest.Issuer(t), a.Subject)
	pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`, e.Tenant.ID, a.ID, role)
	return a
}

// TestMaterialShowsPlanning (V311; ADR-0084 As built V311): a material
// planned differently at two plants shows each plant's planning data on
// its read and in its list, and none at a plant it is not planned at; a
// change of one plant's plan shows at once; a caller who may not read
// planning data sees the plants without it.
func TestMaterialShowsPlanning(t *testing.T) {
	e := setup(t)
	p2 := e.orgUnit(t, e.DE, "plant", "P2", nil)
	s2 := e.orgUnit(t, e.DE, "storage_location", "S2", &p2)
	p3 := e.orgUnit(t, e.DE, "plant", "P3", nil)
	m, _ := e.Must(201, "POST", "/v1/materials", mustJSON(t, map[string]any{"legal_entity_id": e.DE, "description": "Gasket G20", "base_unit": "EA",
		"material_type": "trading_good", "material_group": "BRACKETS", "plants": []any{map[string]any{"plant_id": e.p1, "storage_location_ids": []any{e.s1}},
			map[string]any{"plant_id": p2, "storage_location_ids": []any{s2}}, map[string]any{"plant_id": p3, "storage_location_ids": []any{}}}}), "")
	e.Approve(t, m["pending_change_id"].(string))
	id := m["id"].(string)
	e.planAt(t, e.p1, id, "30")
	at2, tag := e.Must(201, "POST", plans, mustJSON(t, map[string]any{"plant_id": p2, "material_id": id, "mrp_type": "reorder_point",
		"reorder_point": "50", "account_id": e.stock, "lot_size": "weekly", "replenishment_lead_time_days": 12}), "")
	read := func(c apitest.Client) string {
		t.Helper()
		got, _ := c.Must(200, "GET", "/v1/materials/"+id, "", "")
		return planning(got)
	}
	const both = "P1 reorder_point 30 EA lot_for_lot -; P2 reorder_point 50 EA weekly 12; P3 none"
	t.Run("read", func(t *testing.T) {
		if got := read(e.Client); got != both {
			t.Errorf("the material's read: got %s, want %s", got, both)
		}
	})
	t.Run("list", func(t *testing.T) {
		page, _ := e.Must(200, "GET", "/v1/materials?number="+m["number"].(string), "", "")
		if got := planning(page["items"].([]any)[0].(map[string]any)); got != both {
			t.Errorf("the material in its list: got %s, want %s", got, both)
		}
	})
	t.Run("after a change", func(t *testing.T) {
		changed, _ := e.Must(200, "PATCH", plans+"/"+at2["id"].(string), `{"mrp_type": "no_planning", "lot_size": "lot_for_lot"}`, tag)
		got, _ := e.Must(200, "GET", "/v1/materials/"+id, "", "")
		if want := "P1 reorder_point 30 EA lot_for_lot -; P2 no_planning 50 EA lot_for_lot 12; P3 none"; planning(got) != want {
			t.Errorf("after P2's change: got %s, want %s", planning(got), want)
		}
		at := got["plants"].([]any)[1].(map[string]any)["planning"].(map[string]any)
		if got, want := fmt.Sprint(at["material_plan_id"], " ", at["version"]), fmt.Sprint(changed["id"], " ", changed["version"]); got != want {
			t.Errorf("P2's planning: got %s, want %s", got, want)
		}
	})
	t.Run("without mrp.plan.read", func(t *testing.T) {
		if got, want := read(e.As(e.planReader(t))), "P1 none; P2 none; P3 none"; got != want {
			t.Errorf("read without mrp.plan.read: got %s, want %s", got, want)
		}
	})
}

// TestPlantPlansFailures: the published read needs a unit of work and
// reports its statement's failure, and the material's read reports it.
func TestPlantPlansFailures(t *testing.T) {
	e := setup(t)
	e.plan(t, e.bracket, "30")
	read := func(ctx context.Context) error {
		_, err := mrp.Plans{}.PlantPlans(ctx, []uuid.UUID{uuid.MustParse(e.bracket)})
		return err
	}
	if err := read(context.Background()); err == nil {
		t.Error("outside a unit of work: got nil error, want an error")
	}
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "plant plans", read)
	pages, err := pagination.NewCodec([]byte(strings.Repeat("p", 32)))
	if err != nil {
		t.Fatal(err)
	}
	h := app.Materials(app.Config{Pages: pages})
	apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, "the material's read", func(ctx context.Context) error {
		_, err := h.GetMaterial(ctx, gen.GetMaterialParams{ID: uuid.MustParse(e.bracket)})
		return err
	})
}
