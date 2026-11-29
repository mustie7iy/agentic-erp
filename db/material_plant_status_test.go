package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// plantStatusScene is a material at a plant (S1a5, migration 000509).
type plantStatusScene struct{ tenant, material, plant uuid.UUID }

// rows insert the material and its plant with the status and valid-from
// day, each NULL when "".
func (s plantStatusScene) rows(status, from string) []stmt {
	return []stmt{
		step(`INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group,
			status, created_by, updated_by) VALUES ($1, $2, 'MA1', $1, 'Bracket', 'EA', 'trading_good', 'B', 'active', $1, $1)`, s.tenant, s.material),
		step(`INSERT INTO materials.plant_data (tenant_id, material_id, plant_id, legal_entity_id, created_by, status, status_valid_from)
			VALUES ($1, $2, $3, $1, $1, nullif($4, ''), nullif($5, '')::date)`, s.tenant, s.material, s.plant, status, from),
	}
}

// TestMaterialPlantStatusRules (S1a5, migration 000509; ADR-0082 As built
// S1a5): a material's status at a plant is none or a code of a material
// group's form, the configuration's plant statuses' form; its valid-from
// day comes only with a status; the application sets and lifts both.
func TestMaterialPlantStatusRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s plantStatusScene) []stmt
		want string // empty: allowed
	}{
		{"no status", func(s plantStatusScene) []stmt { return s.rows("", "") }, ""},
		{"a status from a day", func(s plantStatusScene) []stmt { return s.rows("NP", "2026-12-01") }, ""},
		{"a status of nine", func(s plantStatusScene) []stmt { return s.rows("PHASE_OUT", "") }, ""},
		{"a status of ten", func(s plantStatusScene) []stmt { return s.rows("PHASED_OUT", "") }, "plant_data_status_check"},
		{"a status in small letters", func(s plantStatusScene) []stmt { return s.rows("np", "") }, "plant_data_status_check"},
		{"an empty status", func(s plantStatusScene) []stmt {
			return append(s.rows("", ""), step(`UPDATE materials.plant_data SET status = ''`))
		}, "plant_data_status_check"},
		{"a day without a status", func(s plantStatusScene) []stmt { return s.rows("", "2026-12-01") }, "plant_data_status_valid_from_check"},
		{"a status set and lifted", func(s plantStatusScene) []stmt {
			return append(s.rows("", ""), step(`UPDATE materials.plant_data SET status = 'NP', status_valid_from = '2026-12-01'`),
				step(`UPDATE materials.plant_data SET status = NULL, status_valid_from = NULL`))
		}, ""},
		{"a status lifted, its day kept", func(s plantStatusScene) []stmt {
			return append(s.rows("NP", "2026-12-01"), step(`UPDATE materials.plant_data SET status = NULL`))
		}, "plant_data_status_valid_from_check"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := plantStatusScene{tenant: id(), material: id(), plant: id()}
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

// TestMaterialPlantStatusDownRefused: 000509's down migration refuses to
// drop the statuses plants carry (06 §6.4: a down migration loses no
// data), reading every tenant's rows.
func TestMaterialPlantStatusDownRefused(t *testing.T) {
	need(t)
	s := plantStatusScene{tenant: id(), material: id(), plant: id()}
	downRefused(t, migrationNamed(t, "000509_material_plant_status").Down, s.tenant, s.rows("NP", ""), "materials with a status at a plant exist")
}
