package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// similarScene is a pending material with its create change, which the
// cases confirm or mark.
type similarScene struct{ tenant, material, change uuid.UUID }

func (s similarScene) rows(kind string, required bool) []stmt {
	return []stmt{step(`INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
			status, created_by, updated_by) VALUES ($1, $2, 'MA1', $1, 'Bracket', 'EA', 'trading_good', 'B', 'pending', $1, $1)`, s.tenant, s.material),
		step(`INSERT INTO materials.material_change (tenant_id, id, number, kind, material_id, payload, status, duplicate_confirmation_required,
			requested_by, created_by, updated_by) VALUES ($1, $2, 'MC00000001', $3, $4, '{}', 'pending', $5, $1, $1, $1)`,
			s.tenant, s.change, kind, s.material, required)}
}

// TestMaterialChangeConfirmationRules (S1b2, migration 000522; ADR-0082
// As built S1b2): only a create change requires its material confirmed
// no duplicate; who confirmed it and when are given together, and only of
// a change that requires it.
func TestMaterialChangeConfirmationRules(t *testing.T) {
	need(t)
	confirm := func(by, at string) stmt {
		return step(`UPDATE materials.material_change SET duplicates_confirmed_by = ` + by + `, duplicates_confirmed_at = ` + at + `, version = version + 1`)
	}
	for _, c := range []struct {
		name, kind string
		required   bool
		then       []stmt
		want       string // empty: allowed
	}{
		{"a create requiring it", "create", true, nil, ""},
		{"confirmed", "create", true, []stmt{confirm("tenant_id", "now()")}, ""},
		{"an update requiring it", "update", true, nil, "material_change_confirmation_kind_check"},
		{"confirmed by nobody", "create", true, []stmt{confirm("NULL", "now()")}, "material_change_duplicates_confirmed_check"},
		{"confirmed at no time", "create", true, []stmt{confirm("tenant_id", "NULL")}, "material_change_duplicates_confirmed_check"},
		{"confirmed, not required", "create", false, []stmt{confirm("tenant_id", "now()")}, "material_change_duplicates_confirmed_check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := similarScene{tenant: id(), material: id(), change: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, append(s.rows(c.kind, c.required), c.then...)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestMaterialSimilarDownRefused: 000522's down migration refuses to drop
// a change that requires its material confirmed no duplicate (06 §6.4: a
// down migration loses no data), reading every tenant's rows.
func TestMaterialSimilarDownRefused(t *testing.T) {
	need(t)
	s := similarScene{tenant: id(), material: id(), change: id()}
	downRefused(t, migrationNamed(t, "000522_material_similar_duplicates").Down, s.tenant, s.rows("create", true),
		"material changes list similar duplicates to confirm")
}
