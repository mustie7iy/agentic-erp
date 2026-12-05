package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// transitScene is serialScene with a second material document, by id,
// and the material's serial-managed stock row in transit to the second
// location.
type transitScene struct {
	serialScene
	second, transit uuid.UUID
}

func newTransitScene() transitScene {
	return transitScene{serialScene: newSerialScene(), second: id(), transit: id()}
}

// transitRow is the material's stock row in transit to the second
// location, serial-managed.
func (s transitScene) transitRow() stmt {
	return step(`INSERT INTO inventory.transit_stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, serial_managed)
		VALUES ($1, $2, $3, $4, $5, $6, true)`, s.tenant, s.transit, s.company, s.material, s.plant, s.other)
}

// ordered is a material document of an order's movement type, which names
// the order as its reference; reverses names the document a 102 reverses.
func (s transitScene) ordered(doc uuid.UUID, number, movementType string, reverses *uuid.UUID) stmt {
	return step(`INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
		reversal_of_id, reference, created_by) VALUES ($1, $2, $3, 2026, $4, $5, '2026-11-20', $6, 'ORDER-1', $1)`,
		s.tenant, doc, s.company, number, movementType, reverses)
}

// line is a line of document doc moving qty of the material at a location
// or in transit to it.
func (s transitScene) line(doc uuid.UUID, line int, qty string, location uuid.UUID, inTransit bool) stmt {
	return step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id,
			quantity, entry_quantity, entry_uom_code, in_transit) VALUES ($1, $2, $3, 1, $4, $5, $6, $7::numeric, 1, 'EA', $8)`,
		s.tenant, doc, line, s.material, s.plant, location, qty, inTransit)
}

// moved is a serial number moved by a line of document doc, via transit
// or not, naming no goods issue.
func (s transitScene) moved(doc uuid.UUID, line int, serial uuid.UUID, via bool) stmt {
	return step(`INSERT INTO inventory.movement_serial (tenant_id, material_document_id, line_no, serial_id, material_id, via_transit)
		VALUES ($1, $2, $3, $4, $5, $6)`, s.tenant, doc, line, serial, s.material, via)
}

// movedFrom is moved naming the goods issue whose transit the line takes
// the serial number out of, or a reversal puts it back into.
func (s transitScene) movedFrom(doc uuid.UUID, line int, serial uuid.UUID, via bool, issue uuid.UUID) stmt {
	return step(`INSERT INTO inventory.movement_serial (tenant_id, material_document_id, line_no, serial_id, material_id, via_transit,
		transit_document_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`, s.tenant, doc, line, serial, s.material, via, issue)
}

// issued351 is a received scene whose second document, a 351, takes A1
// out of the location and puts it in transit to the other.
func (s transitScene) issued351() []stmt {
	return append(s.received(), s.transitRow(), s.ordered(s.second, "MD2", "351", nil), s.line(s.second, 1, "-1", s.location, false),
		s.moved(s.second, 1, s.a1, false), s.line(s.second, 2, "1", s.other, true), s.moved(s.second, 2, s.a1, false))
}

// issued643 is a received scene whose second document, a 643, issues A1
// into transit.
func (s transitScene) issued643() []stmt {
	return append(s.received(), s.ordered(s.second, "MD2", "643", nil), s.line(s.second, 1, "-1", s.location, false), s.moved(s.second, 1, s.a1, true))
}

// TestTransitSerialRules (S2g3, migration 000559; ADR-0082 As built
// S2g3): a line in transit of a serial-managed material names a serial
// number per unit; it puts a unit in transit, which it is then alone, in
// no stock, and only a line taking it out of transit moves it: the 101's
// line in transit, or a 101 via transit at a location; a 643 or 102 via
// transit issues a unit from its location into transit; a unit in transit
// is received by no other movement, issued by none, and taken out of
// transit only once, by a line naming the goods issue it is in transit by
// (a 102 via transit names the one it puts it back in transit by: the
// one the 101 it reverses took the unit out of), and a
// goods issue is named nowhere else; via transit is refused on a line in
// transit and on another movement type; a serial number is written out of
// transit, and the application does not move it there.
func TestTransitSerialRules(t *testing.T) {
	need(t)
	third := id()
	cases := []struct {
		name string
		run  func(s transitScene) []stmt
		want string // empty: allowed
	}{
		{"a 351 puts a unit in transit", func(s transitScene) []stmt { return s.issued351() }, ""},
		{"its 101 takes it out at the other location", func(s transitScene) []stmt {
			return append(s.issued351(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "-1", s.other, true), s.movedFrom(third, 1, s.a1, false, s.second),
				s.line(third, 2, "1", s.other, false), s.moved(third, 2, s.a1, false))
		}, ""},
		{"a unit taken out of another goods issue's transit", func(s transitScene) []stmt {
			return append(s.issued351(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "-1", s.other, true), s.movedFrom(third, 1, s.a1, false, id()))
		}, "serial_from_transit"},
		{"a unit taken out of transit naming no goods issue", func(s transitScene) []stmt {
			return append(s.issued351(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "-1", s.other, true), s.moved(third, 1, s.a1, false))
		}, "movement_serial_of_movement"},
		{"a goods issue named by a line putting a unit in transit", func(s transitScene) []stmt {
			return append(s.received(), s.transitRow(), s.ordered(s.second, "MD2", "351", nil), s.line(s.second, 1, "-1", s.location, false),
				s.moved(s.second, 1, s.a1, false), s.line(s.second, 2, "1", s.other, true), s.movedFrom(s.second, 2, s.a1, false, id()))
		}, "movement_serial_of_movement"},
		{"a goods issue named by a line at a location", func(s transitScene) []stmt {
			return append(s.received(), s.document(s.second, "MD2", "201", nil), s.line(s.second, 1, "-1", s.location, false),
				s.movedFrom(s.second, 1, s.a1, false, id()))
		}, "movement_serial_of_movement"},
		{"a unit in transit received at a location", func(s transitScene) []stmt {
			return append(s.issued351(), s.document(third, "MD3", "501", nil), s.line(third, 1, "1", s.location, false), s.moved(third, 1, s.a1, false))
		}, "serial_held_in_transit"},
		{"a unit in transit issued from a location", func(s transitScene) []stmt {
			return append(s.issued351(), s.document(third, "MD3", "201", nil), s.line(third, 1, "-1", s.location, false), s.moved(third, 1, s.a1, false))
		}, "serial_issued_from_stock"},
		{"a unit in stock put in transit", func(s transitScene) []stmt {
			return append(s.received(), s.transitRow(), s.ordered(s.second, "MD2", "351", nil), s.line(s.second, 1, "1", s.other, true),
				s.moved(s.second, 1, s.a1, false))
		}, "serial_in_stock_once"},
		{"a unit not in transit taken out of it", func(s transitScene) []stmt {
			return append(s.issued351(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "-1", s.other, true), s.movedFrom(third, 1, s.a2, false, s.second))
		}, "serial_from_transit"},
		{"a line in transit of no serial number", func(s transitScene) []stmt {
			return append(s.received(), s.transitRow(), s.ordered(s.second, "MD2", "351", nil), s.line(s.second, 1, "-1", s.location, false),
				s.moved(s.second, 1, s.a1, false), s.line(s.second, 2, "1", s.other, true))
		}, "movement_serials"},
		{"a 643 issues a unit into transit", func(s transitScene) []stmt { return s.issued643() }, ""},
		{"a 101 via transit receives it", func(s transitScene) []stmt {
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, s.second))
		}, ""},
		{"a 101 via transit of another goods issue's unit", func(s transitScene) []stmt {
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, id()))
		}, "serial_from_transit"},
		{"a 101 via transit naming no goods issue", func(s transitScene) []stmt {
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.moved(third, 1, s.a1, true))
		}, "movement_serial_of_movement"},
		{"a 643 naming a goods issue", func(s transitScene) []stmt {
			return append(s.received(), s.ordered(s.second, "MD2", "643", nil), s.line(s.second, 1, "-1", s.location, false),
				s.movedFrom(s.second, 1, s.a1, true, id()))
		}, "movement_serial_of_movement"},
		{"a 102 via transit puts it back", func(s transitScene) []stmt {
			fourth := id()
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, s.second),
				s.ordered(fourth, "MD4", "102", &third), s.line(fourth, 1, "-1", s.other, false), s.movedFrom(fourth, 1, s.a1, true, s.second))
		}, ""},
		{"a 102 naming another goods issue than the reversed 101's", func(s transitScene) []stmt {
			fourth := id()
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, s.second),
				s.ordered(fourth, "MD4", "102", &third), s.line(fourth, 1, "-1", s.other, false), s.movedFrom(fourth, 1, s.a1, true, id()))
		}, "movement_serial_of_movement"},
		{"a 102 naming a unit its reversed 101 did not receive", func(s transitScene) []stmt {
			fourth, fifth := id(), id()
			return append(s.received(), s.ordered(s.second, "MD2", "643", nil), s.line(s.second, 1, "-2", s.location, false),
				s.moved(s.second, 1, s.a1, true), s.moved(s.second, 1, s.a2, true),
				s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, s.second),
				s.ordered(fifth, "MD5", "101", nil), s.line(fifth, 1, "1", s.other, false), s.movedFrom(fifth, 1, s.a2, true, s.second),
				s.ordered(fourth, "MD4", "102", &fifth), s.line(fourth, 1, "-1", s.other, false), s.movedFrom(fourth, 1, s.a1, true, s.second))
		}, "movement_serial_of_movement"},
		{"a 102 via transit naming no goods issue", func(s transitScene) []stmt {
			fourth := id()
			return append(s.issued643(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, s.second),
				s.ordered(fourth, "MD4", "102", &third), s.line(fourth, 1, "-1", s.other, false), s.moved(fourth, 1, s.a1, true))
		}, "movement_serial_of_movement"},
		{"a 101 via transit of a unit in stock", func(s transitScene) []stmt {
			return append(s.received(), s.ordered(third, "MD3", "101", nil), s.line(third, 1, "1", s.other, false), s.movedFrom(third, 1, s.a1, true, id()))
		}, "serial_from_transit"},
		{"a 643 via transit of a unit in transit", func(s transitScene) []stmt {
			return append(s.issued643(), s.ordered(third, "MD3", "643", nil), s.line(third, 1, "-1", s.location, false), s.moved(third, 1, s.a1, true))
		}, "serial_issued_from_stock"},
		{"via transit on a line in transit", func(s transitScene) []stmt {
			return append(s.received(), s.transitRow(), s.ordered(s.second, "MD2", "351", nil), s.line(s.second, 1, "-1", s.location, false),
				s.moved(s.second, 1, s.a1, false), s.line(s.second, 2, "1", s.other, true), s.moved(s.second, 2, s.a1, true))
		}, "movement_serial_of_movement"},
		{"via transit on a 201", func(s transitScene) []stmt {
			return append(s.received(), s.document(s.second, "MD2", "201", nil), s.line(s.second, 1, "-1", s.location, false), s.moved(s.second, 1, s.a1, true))
		}, "movement_serial_of_movement"},
		{"a serial number written in transit", func(s transitScene) []stmt {
			return []stmt{step(`INSERT INTO inventory.serial (tenant_id, id, legal_entity_id, material_id, number, in_transit, created_by)
				VALUES ($1, $2, $3, $4, 'A1', true, $1)`, s.tenant, s.a1, s.company, s.material)}
		}, "serial_from_movements"},
		{"a serial number put in transit by the application", func(s transitScene) []stmt {
			return append(s.received(), step(`UPDATE inventory.serial SET in_transit = true WHERE id = $1`, s.a2))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newTransitScene()
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("got %v, want no error", err)
			case c.want == "":
			case strings.Contains(c.want, " "):
				failsWith(t, err, c.want)
			default:
				failsOn(t, err, c.want)
			}
		})
	}
	t.Run("a unit in transit is in no stock", func(t *testing.T) {
		s := newTransitScene()
		var got string
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, s.issued351()...); err != nil {
				return err
			}
			return tx.QueryRow(context.Background(), `SELECT string_agg(number || ':' || in_transit || ':' || coalesce((storage_location_id = $1)::text, 'none')
				|| ':' || coalesce((transit_document_id = $3)::text, 'none'), ' ' ORDER BY number) FROM inventory.serial WHERE material_id = $2`,
				s.location, s.material, s.second).Scan(&got)
		})
		if err != nil {
			t.Fatal(err)
		}
		if want := "A1:true:none:true A2:false:true:none"; got != want {
			t.Errorf("the serial numbers: got %s, want %s", got, want)
		}
	})
	t.Run("a unit in transit by no goods issue", func(t *testing.T) {
		s := newTransitScene()
		failsOn(t, asApp(t, s.tenant, asOwner(func(tx pgx.Tx) error {
			return all(tx, append(s.issued351(), step(`UPDATE inventory.serial SET transit_document_id = NULL WHERE id = $1`, s.a1))...)
		})), "serial_transit_document")
	})
	t.Run("a unit in transit, in stock", func(t *testing.T) {
		s := newTransitScene()
		failsOn(t, asApp(t, s.tenant, asOwner(func(tx pgx.Tx) error {
			return all(tx, append(s.received(), step(`UPDATE inventory.serial SET in_transit = true, transit_document_id = $2 WHERE id = $1`, s.a1,
				s.second))...)
		})), "serial_transit_in_no_stock")
	})
}

// TestTransitSerialDown (S2g3, migration 000559): its down refuses once a
// serial number has moved in transit, by a line in transit or via
// transit (06 §6.4: a down migration loses no data), and a role held to
// row-level security, which would see no such movement, fails rather than
// reverts.
func TestTransitSerialDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	down := migrationNamed(t, "000559_transport_serials").Down
	for name, steps := range map[string]func(s transitScene) []stmt{
		"in transit":  func(s transitScene) []stmt { return s.issued351() },
		"via transit": func(s transitScene) []stmt { return s.issued643() },
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := newTransitScene()
			scene := append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, steps(s)...)
			if err := all(tx, append(scene, step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
				t.Fatal(err)
			}
			if err := asMigrator(tx); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "row-level security")
			if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "serial numbers have moved in transit")
		})
	}
}
