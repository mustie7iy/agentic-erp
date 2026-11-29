package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// reasonMovement is a line of the scene's document of 1 EA naming the
// reason.
func (s inventoryScene) reasonMovement(line int, reason string) stmt {
	return step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id,
			quantity, entry_quantity, entry_uom_code, reason_code) VALUES ($1, $2, $3, 1, $4, $5, $6, 1, 1, 'EA', $7)`,
		s.tenant, s.doc, line, s.material, s.plant, s.location, reason)
}

// TestMovementReasonRules (S1c2, migration 000507; ADR-0082 As built
// S1c2): a movement names no reason or a code of 1 to 10 capitals, digits
// or underscores, as the configuration's reasons are.
func TestMovementReasonRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name, reason string
		want         string // empty: allowed
	}{
		{"a reason", "0001", ""},
		{"a reason of ten", "DAMAGED_01", ""},
		{"a reason of eleven", "DAMAGED_001", "movement_reason_code_check"},
		{"a reason in small letters", "damaged", "movement_reason_code_check"},
		{"an empty reason", "", "movement_reason_code_check"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				return all(tx, s.valuation(), s.document(s.doc, "MD1", "561", nil), s.stockRow(), s.reasonMovement(1, c.reason))
			})
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("no reason", func(t *testing.T) {
		s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
		if err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, s.received()...) }); err != nil {
			t.Fatalf("got %v, want no error", err)
		}
	})
}

// TestMovementReasonsDownRefused: 000507's down migration refuses to drop
// the reasons movements name (06 §6.4: a down migration loses no data),
// reading every tenant's rows.
func TestMovementReasonsDownRefused(t *testing.T) {
	need(t)
	s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
	downRefused(t, migrationNamed(t, "000507_movement_reasons").Down, s.tenant,
		[]stmt{s.valuation(), s.document(s.doc, "MD1", "561", nil), s.stockRow(), s.reasonMovement(1, "0001")}, "goods movements naming a reason exist")
}
