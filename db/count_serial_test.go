package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// countSerial lists the serial number on item 1 of the scene's document.
func (s countBatchScene) countSerial(serial, material uuid.UUID, book bool, found, doc any) stmt {
	return step(`INSERT INTO inventory.count_serial (tenant_id, count_document_id, item_no, serial_id, material_id, book, found, material_document_id)
		VALUES ($1, $2, 1, $3, $4, $5, $6, $7)`, s.tenant, s.count, serial, material, book, found, doc)
}

// countedAs counts item 1 of the scene's document as quantity, naming
// the reason.
func (s countBatchScene) countedAs(quantity, reason string) stmt {
	return step(`UPDATE inventory.count_item SET counted_quantity = $3::numeric, entry_quantity = $3::numeric, entry_uom_code = 'EA', counted_at = now(),
		counted_by = $1, reason_code = $4 WHERE count_document_id = $2 AND item_no = 1`, s.tenant, s.count, quantity, reason)
}

// serialOf writes a serial number of the material, in no stock.
func (s countBatchScene) serialOf(serial, material uuid.UUID, number string) stmt {
	return step(`INSERT INTO inventory.serial (tenant_id, id, legal_entity_id, material_id, number, created_by) VALUES ($1, $2, $3, $4, $5, $1)`,
		s.tenant, serial, s.company, material, number)
}

// TestCountSerialRules (S2c6, migration 000550; ADR-0082 As built S2c6):
// a count item's unit is a serial number of the item's material, once in
// a document; a unit the book did not hold is listed only as found; a
// material document names only a unit whose count differs from its book;
// the application changes only whether a unit is found and the document
// that moved it, and deletes none; an item counted as its book names a
// reason only when its units were exchanged.
func TestCountSerialRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s countBatchScene, a1 uuid.UUID) []stmt
		want string // empty: allowed
	}{
		{"a unit of the book", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, nil)}
		}, ""},
		{"a unit found besides the book", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, false, true, nil)}
		}, ""},
		{"a unit missing, moved", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, false, s.doc)}
		}, ""},
		{"its found and document changed", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, nil),
				step(`UPDATE inventory.count_serial SET found = false, material_document_id = $2 WHERE serial_id = $1`, a1, s.doc)}
		}, ""},
		{"a unit of another material", func(s countBatchScene, _ uuid.UUID) []stmt {
			other, unit := id(), id()
			return []stmt{s.serialOf(unit, other, "B1"), s.countSerial(unit, s.material, true, nil, nil)}
		}, "count_serial_serial_fkey"},
		{"a unit of a material the item does not count", func(s countBatchScene, _ uuid.UUID) []stmt {
			other, unit := id(), id()
			return []stmt{s.serialOf(unit, other, "B1"), s.countSerial(unit, other, true, nil, nil)}
		}, "count_serial_item_fkey"},
		{"a unit twice in a document", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, nil), s.countSerial(a1, s.material, false, true, nil)}
		}, "count_serial_pkey"},
		{"a unit besides the book not found", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, false, nil, nil)}
		}, "count_serial_found_check"},
		{"a unit found as booked, moved", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, true, s.doc)}
		}, "count_serial_moved_check"},
		{"a unit not counted, moved", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, s.doc)}
		}, "count_serial_moved_check"},
		{"a reason on units exchanged", func(s countBatchScene, a1 uuid.UUID) []stmt {
			other := id()
			return []stmt{s.countSerial(a1, s.material, true, false, nil), s.serialOf(other, s.material, "A2"),
				s.countSerial(other, s.material, false, true, nil), s.countedAs("1", "MISS")}
		}, ""},
		{"a reason on the book's units", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, true, nil), s.countedAs("1", "MISS")}
		}, "count_item_reason_check"},
		{"a reason on no count", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{step(`UPDATE inventory.count_item SET reason_code = 'MISS' WHERE count_document_id = $1`, s.count)}
		}, "count_item_reason_check"},
		{"its book changed", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, nil), step(`UPDATE inventory.count_serial SET book = false WHERE serial_id = $1`, a1)}
		}, "permission denied"},
		{"a unit deleted", func(s countBatchScene, a1 uuid.UUID) []stmt {
			return []stmt{s.countSerial(a1, s.material, true, nil, nil), step(`DELETE FROM inventory.count_serial WHERE serial_id = $1`, a1)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, a1 := newCountBatchScene(), id()
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				return all(tx, append(append(s.received()[:5], s.document(s.count, "PI1", nil), s.item(s.count, 1, nil, "1", false),
					s.serialOf(a1, s.material, "A1")), c.run(s, a1)...)...)
			})
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want no error", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
}

// TestCountSerialDownRefused (S2c6, migration 000550): the down refuses,
// rather than drops, the units of counts (06 §6.4), reading every
// tenant's rows: a migrating role held to row-level security fails it
// rather than finding none.
func TestCountSerialDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000550_count_serials").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s, a1 := newCountBatchScene(), id()
	if err := all(tx, append(append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received()[:5]...),
		s.document(s.count, "PI1", nil), s.item(s.count, 1, nil, "1", false), s.serialOf(a1, s.material, "A1"),
		s.countSerial(a1, s.material, true, nil, nil), step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "counts of serial numbers exist")
}
