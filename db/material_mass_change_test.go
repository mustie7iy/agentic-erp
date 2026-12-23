package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// massScene is a tenant's material mass change (V342, migration 000664).
type massScene struct{ tenant, mass uuid.UUID }

// row inserts the mass change with the number, payload, reason, status,
// materials changed and applied_at given.
func (s massScene) row(number, payload, reason, status string, changed int, applied any) stmt {
	return step(`INSERT INTO materials.material_mass_change (tenant_id, id, number, payload, reason, status, materials_changed, requested_by,
			applied_at, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $1, $8, $1, $1)`,
		s.tenant, s.mass, number, payload, reason, status, changed, applied)
}

// ok is a pending mass change of two materials.
func (s massScene) ok() stmt { return s.row("MM00000001", `{"unchanged": []}`, "", "pending", 2, nil) }

// TestMaterialMassChangeRules (V342, migration 000664; ADR-0082 As built
// V342): a mass change is numbered MM and eight digits once in the
// tenant, its payload an object, its reason at most 500 characters, its
// status one of four, applied exactly when it has applied_at, and it
// changes 1 to 500 materials; a material change names a mass change of
// its tenant; the application deletes none.
func TestMaterialMassChangeRules(t *testing.T) {
	need(t)
	const material = `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
			status, created_by, updated_by) VALUES ($1, $2, 'MA1', $1, 'Bracket', 'EA', 'trading_good', 'B', 'active', $1, $1)`
	const change = `INSERT INTO materials.material_change (tenant_id, id, number, kind, material_id, payload, status, requested_by, mass_change_id,
			created_by, updated_by) VALUES ($1, $2, 'MC00000001', 'update', $3, '{}', 'pending', $1, $4, $1, $1)`
	cases := []struct {
		name string
		run  func(s massScene) []stmt
		want string // empty: allowed
	}{
		{"a mass change", func(s massScene) []stmt { return []stmt{s.ok()} }, ""},
		{"a number not MM and eight digits", func(s massScene) []stmt { return []stmt{s.row("MM1", "{}", "", "pending", 2, nil)} },
			"material_mass_change_number_check"},
		{"a number taken", func(s massScene) []stmt {
			return []stmt{s.ok(), massScene{tenant: s.tenant, mass: id()}.ok()}
		}, "material_mass_change_number_once"},
		{"a payload not an object", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "[]", "", "pending", 2, nil)} },
			"material_mass_change_payload_object"},
		{"a reason of 501 characters", func(s massScene) []stmt {
			return []stmt{s.row("MM00000001", "{}", strings.Repeat("r", 501), "pending", 2, nil)}
		}, "material_mass_change_reason_check"},
		{"an unknown status", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "{}", "", "approved", 2, nil)} },
			"material_mass_change_status_check"},
		{"no material changed", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "{}", "", "pending", 0, nil)} },
			"material_mass_change_materials_changed_check"},
		{"501 materials changed", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "{}", "", "pending", 501, nil)} },
			"material_mass_change_materials_changed_check"},
		{"500 materials changed", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "{}", "", "pending", 500, nil)} }, ""},
		{"applied without applied_at", func(s massScene) []stmt { return []stmt{s.row("MM00000001", "{}", "", "applied", 2, nil)} },
			"material_mass_change_applied_check"},
		{"pending with applied_at", func(s massScene) []stmt {
			return []stmt{s.row("MM00000001", "{}", "", "pending", 2, "2026-12-21T10:00:00Z")}
		}, "material_mass_change_applied_check"},
		{"applied", func(s massScene) []stmt {
			return []stmt{s.ok(), step(`UPDATE materials.material_mass_change SET status = 'applied', applied_at = now(), version = version + 1`)}
		}, ""},
		{"created at version 0", func(s massScene) []stmt {
			return []stmt{step(`INSERT INTO materials.material_mass_change (tenant_id, id, number, payload, status, materials_changed, requested_by,
					version, created_by, updated_by) VALUES ($1, $2, 'MM00000001', '{}', 'pending', 1, $1, 0, $1, $1)`, s.tenant, s.mass)}
		}, "material_mass_change_version_check"},
		{"a material change of the mass change", func(s massScene) []stmt {
			m := id()
			return []stmt{s.ok(), step(material, s.tenant, m), step(change, s.tenant, id(), m, s.mass)}
		}, ""},
		{"a material change of no mass change", func(s massScene) []stmt {
			m := id()
			return []stmt{step(material, s.tenant, m), step(change, s.tenant, id(), m, id())}
		}, "material_change_mass_change_fkey"},
		{"a mass change deleted", func(s massScene) []stmt {
			return []stmt{s.ok(), step(`DELETE FROM materials.material_mass_change`)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := massScene{tenant: id(), mass: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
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

// TestMaterialMassChangeDownRefused (V342, migration 000664): the down
// refuses, rather than drops, the tenants' mass changes and the material
// changes' link to them (06 §6.4: a down migration loses no data),
// reading every tenant's rows: a migrating role held to row-level
// security fails it rather than finding none.
func TestMaterialMassChangeDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000664_material_mass_change").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := massScene{tenant: id(), mass: id()}
	if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String()), s.ok(),
		step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`)); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "material mass changes exist")
}
