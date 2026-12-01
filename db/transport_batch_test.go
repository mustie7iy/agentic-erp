package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// transitBatchStock is the scene's batch's stock row in transit to its
// location; quantity "" writes none.
func (s batchScene) transitBatchStock(row, batch uuid.UUID, quantity string) stmt {
	if quantity == "" {
		return step(`INSERT INTO inventory.transit_batch_stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, batch_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, s.tenant, row, s.company, s.material, s.plant, s.location, batch)
	}
	return step(`INSERT INTO inventory.transit_batch_stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, batch_id, quantity)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric)`, s.tenant, row, s.company, s.material, s.plant, s.location, batch, quantity)
}

// transitStock is the scene's material's stock row in transit to its
// location, batch-managed or not.
func (s batchScene) transitStock(managed bool) stmt {
	return step(`INSERT INTO inventory.transit_stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, batch_managed)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, s.tenant, id(), s.company, s.material, s.plant, s.location, managed)
}

// transitMovement is line of the scene's document moving qty of the batch
// in transit to the scene's location.
func (s batchScene) transitMovement(line int, qty string, batch *uuid.UUID) stmt {
	return step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id,
			quantity, entry_quantity, entry_uom_code, in_transit, batch_id) VALUES ($1, $2, $3, 1, $4, $5, $6, $7::numeric, 1, 'EA', true, $8)`,
		s.tenant, s.doc, line, s.material, s.plant, s.location, qty, batch)
}

// inTransit is a received scene with L1's stock in transit to its
// location written, batch-managed.
func (s batchScene) inTransit() []stmt {
	return append(s.received(), s.transitStock(true), s.transitBatchStock(s.s1Transit(), s.l1, ""))
}

// s1Transit is the id of L1's transit batch stock row: the scene's s1
// with its first byte changed, so that each scene's is its own.
func (s batchScene) s1Transit() uuid.UUID {
	t := s.s1
	t[0] ^= 0xff
	return t
}

// TestTransitBatchRules (S2f4, migration 000535; ADR-0082 As built S2f4):
// a line in transit of a batch-managed material names its batch and adds
// to the batch's stock in transit to its location, a row written empty
// before it, once per batch and location, of a batch of its material,
// never below zero; a line in transit of a batch-managed material without
// a batch, or with one of a material not batch-managed, is refused; the
// application neither sets nor deletes the row.
func TestTransitBatchRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s batchScene) []stmt
		want string // empty: allowed
	}{
		{"a batch put in transit and taken out", func(s batchScene) []stmt {
			return append(s.inTransit(), s.transitMovement(3, "4", &s.l1), s.transitMovement(4, "-4", &s.l1))
		}, ""},
		{"more of a batch out of transit than it holds", func(s batchScene) []stmt {
			return append(s.inTransit(), s.transitBatchStock(id(), s.l2, ""), s.transitMovement(3, "4", &s.l1), s.transitMovement(4, "5", &s.l2),
				s.transitMovement(5, "-5", &s.l1))
		}, "transit_batch_stock_not_negative"},
		{"a batch in transit without its row", func(s batchScene) []stmt {
			return append(s.received(), s.transitStock(true), s.transitMovement(3, "4", &s.l1))
		}, "movement_batch_stock"},
		{"a batch-managed line in transit of no batch", func(s batchScene) []stmt {
			return append(s.inTransit(), s.transitMovement(3, "4", nil))
		}, "movement_batch"},
		{"a row in transit with stock", func(s batchScene) []stmt {
			return append(s.received(), s.transitBatchStock(id(), s.l1, "1"))
		}, "stock_from_movements"},
		{"a row in transit twice", func(s batchScene) []stmt {
			return append(s.inTransit(), s.transitBatchStock(id(), s.l1, ""))
		}, "transit_batch_stock_once"},
		{"a row in transit of another material's batch", func(s batchScene) []stmt {
			other := id()
			return []stmt{s.batch(other, id(), "L9", "2026-11-01", nil), s.transitBatchStock(id(), other, "")}
		}, "transit_batch_stock_batch_fkey"},
		{"a row in transit's quantity set", func(s batchScene) []stmt {
			return append(s.inTransit(), step(`UPDATE inventory.transit_batch_stock SET quantity = 1 WHERE id = $1`, s.s1Transit()))
		}, "permission denied"},
		{"a row in transit deleted", func(s batchScene) []stmt {
			return append(s.inTransit(), step(`DELETE FROM inventory.transit_batch_stock WHERE id = $1`, s.s1Transit()))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newBatchScene()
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
	t.Run("the batch in transit adds up to the stock in transit", func(t *testing.T) {
		s := newBatchScene()
		var got string
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, append(s.inTransit(), s.transitMovement(3, "4", &s.l1), s.transitMovement(4, "-1", &s.l1))...); err != nil {
				return err
			}
			return tx.QueryRow(context.Background(), `SELECT (SELECT trim_scale(quantity)::text FROM inventory.transit_stock WHERE material_id = $1) || ' ' ||
				(SELECT trim_scale(quantity)::text FROM inventory.transit_batch_stock WHERE id = $2)`, s.material, s.s1Transit()).Scan(&got)
		})
		if err != nil {
			t.Fatal(err)
		}
		if got != "3 3" {
			t.Errorf("the stock in transit and its batch's: got %s, want 3 3", got)
		}
	})
}

// TestTransitBatchDown (S2f4, migration 000535): its down refuses once a
// batch has moved in transit (06 §6.4: a down migration loses no data),
// and a role held to row-level security, which would see no such line,
// fails rather than reverts.
func TestTransitBatchDown(t *testing.T) {
	need(t)
	ctx := context.Background()
	down := migrationNamed(t, "000535_transport_batches").Down
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := newBatchScene()
	steps := append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.inTransit()...)
	if err := all(tx, append(steps, s.transitMovement(3, "4", &s.l1), step(`SELECT set_config('app.tenant_id', '', true)`),
		step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "batches have moved in transit")
}
