package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// typedMovement is a line of the scene's document of the quantity of the
// stock type at its location; batch nil: none.
func (s batchScene) typedMovement(line int, qty, stockType string, batch *uuid.UUID) stmt {
	return step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id, storage_location_id,
			quantity, entry_quantity, entry_uom_code, batch_id, stock_type) VALUES ($1, $2, $3, 1, $4, $5, $6, $7::numeric, 1, 'EA', $8, $9)`,
		s.tenant, s.doc, line, s.material, s.plant, s.location, qty, batch, stockType)
}

// typedStock is the scene's stock row and its batch rows as
// "unrestricted/inspection/blocked" each, the location's first, then its
// batches' by number.
const typedStock = `SELECT string_agg(trim_scale(quantity)::text || '/' || trim_scale(quality_inspection)::text || '/' || trim_scale(blocked)::text, ' '
	ORDER BY k) FROM (SELECT '' AS k, quantity, quality_inspection, blocked FROM inventory.stock
		UNION ALL SELECT b.number, s.quantity, s.quality_inspection, s.blocked FROM inventory.batch_stock s
			JOIN inventory.batch b ON b.tenant_id = s.tenant_id AND b.id = s.batch_id) x`

// TestStockTypeRules (S1c3, migrations 000513 and 000514; ADR-0082 As
// built S1c3): a movement moves unrestricted stock unless it names
// quality inspection or blocked, and one in transit moves unrestricted
// stock alone; it adds to its type's column of its stock row and its
// batch's, each never below zero, written empty and not set by the
// application.
func TestStockTypeRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name string
		run  func(s batchScene) []stmt
		want string // empty: allowed, and the stock then typedStock's
	}{
		{"into quality inspection and blocked", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "-4", "unrestricted", &s.l1), s.typedMovement(4, "3", "quality_inspection", &s.l1),
				s.typedMovement(5, "1", "blocked", &s.l1))
		}, ""},
		{"an unknown stock type", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "1", "restricted", &s.l1))
		}, "movement_stock_type_check"},
		{"quality inspection below zero", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "-1", "quality_inspection", &s.l1))
		}, "stock_quality_inspection_not_negative"},
		{"blocked below zero", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "-1", "blocked", &s.l1))
		}, "stock_blocked_not_negative"},
		// The batch's row goes below zero though the location's holds L2's.
		{"a batch's quality inspection below zero", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "2", "quality_inspection", &s.l2), s.typedMovement(4, "-1", "quality_inspection", &s.l1))
		}, "batch_stock_quality_inspection_not_negative"},
		{"a batch's blocked below zero", func(s batchScene) []stmt {
			return append(s.received(), s.typedMovement(3, "2", "blocked", &s.l2), s.typedMovement(4, "-1", "blocked", &s.l1))
		}, "batch_stock_blocked_not_negative"},
		{"a stock row written with stock in quality inspection", func(s batchScene) []stmt {
			return []stmt{step(`INSERT INTO inventory.stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, quality_inspection)
				VALUES ($1, $2, $3, $4, $5, $6, 1)`, s.tenant, s.stock, s.company, s.material, s.plant, s.location)}
		}, "a stock row starts with nothing in quality inspection or blocked"},
		{"a stock row written blocked", func(s batchScene) []stmt {
			return []stmt{step(`INSERT INTO inventory.stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, blocked)
				VALUES ($1, $2, $3, $4, $5, $6, 1)`, s.tenant, s.stock, s.company, s.material, s.plant, s.location)}
		}, "a stock row starts with nothing in quality inspection or blocked"},
		{"a batch stock row written with stock in quality inspection", func(s batchScene) []stmt {
			return []stmt{s.batch(s.l1, s.material, "L1", "2026-11-01", nil), step(`INSERT INTO inventory.batch_stock (tenant_id, id, legal_entity_id,
				material_id, plant_id, storage_location_id, batch_id, quality_inspection) VALUES ($1, $2, $3, $4, $5, $6, $7, 1)`,
				s.tenant, s.s1, s.company, s.material, s.plant, s.location, s.l1)}
		}, "a stock row starts with nothing in quality inspection or blocked"},
		{"a stock row's quality inspection set", func(s batchScene) []stmt {
			return append(s.received(), step(`UPDATE inventory.stock SET quality_inspection = 1`))
		}, "permission denied"},
		{"a batch stock row's blocked set", func(s batchScene) []stmt {
			return append(s.received(), step(`UPDATE inventory.batch_stock SET blocked = 1`))
		}, "permission denied"},
		{"a line in transit in quality inspection", func(s batchScene) []stmt {
			return append(s.received(), step(`INSERT INTO inventory.movement (tenant_id, material_document_id, line_no, item_no, material_id, plant_id,
				storage_location_id, quantity, entry_quantity, entry_uom_code, in_transit, stock_type) VALUES ($1, $2, 3, 1, $3, $4, $5, 1, 1, 'EA', true,
				'quality_inspection')`, s.tenant, s.doc, s.material, s.plant, s.location))
		}, "movement_stock_type_in_transit"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newBatchScene()
			var got string
			err := asApp(t, s.tenant, func(tx pgx.Tx) error {
				if err := all(tx, c.run(s)...); err != nil {
					return err
				}
				return tx.QueryRow(context.Background(), typedStock).Scan(&got)
			})
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
			if got != "11/3/1 6/3/1 5/0/0" {
				t.Errorf("stock: got %s, want 11/3/1 6/3/1 5/0/0", got)
			}
		})
	}
}

// transferDocument is a material document of the scene's company of the
// movement type, reversing the original when it is not nil.
const transferDocument = `INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
	reversal_of_id, created_by) VALUES ($1, $2, $3, 2026, $4, $5, '2026-11-28', $6, $1)`

// TestStockTypeDocuments (S1c3, migrations 000513 and 000514): the six
// transfers between stock types are posted with no original and no
// reference, and each of a pair reverses the other, either way, once and
// not as a reversal itself; no other type reverses them.
func TestStockTypeDocuments(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name     string
		original string // empty: none
		reversal string
		want     string // empty: allowed
	}{
		{"a 321 posted", "", "321", ""},
		{"a 322 posted", "", "322", ""},
		{"a 343 posted", "", "343", ""},
		{"a 344 posted", "", "344", ""},
		{"a 349 posted", "", "349", ""},
		{"a 350 posted", "", "350", ""},
		{"a 322 reversing a 321", "321", "322", ""},
		{"a 321 reversing a 322", "322", "321", ""},
		{"a 343 reversing a 344", "344", "343", ""},
		{"a 344 reversing a 343", "343", "344", ""},
		{"a 350 reversing a 349", "349", "350", ""},
		{"a 349 reversing a 350", "350", "349", ""},
		{"a 321 reversing a 321", "321", "321", "a reversal is of its original"},
		{"a 344 reversing a 322", "322", "344", "a reversal is of its original"},
		// The reversal trigger fires before the checks.
		{"a 323 reversing a 322", "322", "323", "a reversal is of its original"},
		{"a 323", "", "323", "material_document_movement_type_check"},
		{"a 312 reversing a 322", "322", "312", "a reversal is of its original"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id()}
			var steps []stmt
			var of any
			if c.original != "" {
				steps, of = []stmt{step(transferDocument, s.tenant, s.doc, s.company, "MD1", c.original, nil)}, s.doc
			}
			steps = append(steps, step(transferDocument, s.tenant, id(), s.company, "MD2", c.reversal, of))
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, steps...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("a reversal reversed", func(t *testing.T) {
		s := inventoryScene{tenant: id(), company: id(), doc: id()}
		reversal := id()
		failsWith(t, asApp(t, s.tenant, func(tx pgx.Tx) error {
			return all(tx, step(transferDocument, s.tenant, s.doc, s.company, "MD1", "322", nil),
				step(transferDocument, s.tenant, reversal, s.company, "MD2", "321", s.doc),
				step(transferDocument, s.tenant, id(), s.company, "MD3", "322", reversal))
		}), "a reversal is of its original")
	})
}

// TestStockTypeTriggersAsOwner (S1c3, migration 000513): past the grants,
// as the owner, a stock row is still written empty of the other stock
// types and a stock type pair's reversal is still its pair's.
func TestStockTypeTriggersAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		run  func(s batchScene) []stmt
		want string
	}{
		"a stock row written blocked": {func(s batchScene) []stmt {
			return []stmt{step(`INSERT INTO inventory.stock (tenant_id, id, legal_entity_id, material_id, plant_id, storage_location_id, blocked)
				VALUES ($1, $2, $3, $4, $5, $6, 1)`, s.tenant, s.stock, s.company, s.material, s.plant, s.location)}
		}, "a stock row starts with nothing in quality inspection or blocked"},
		"a 322 reversing a 322": {func(s batchScene) []stmt {
			return []stmt{step(transferDocument, s.tenant, s.doc, s.company, "MD1", "322", nil),
				step(transferDocument, s.tenant, id(), s.company, "MD2", "322", s.doc)}
		}, "a reversal is of its original"},
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := newBatchScene()
			failsWith(t, all(tx, append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, c.run(s)...)...), c.want)
		})
	}
}

// TestStockTypesDownRefused: 000513's down migration refuses to drop stock
// in quality inspection or blocked, and a transfer between stock types
// that left none (06 §6.4: a down migration loses no data), reading every
// tenant's rows.
func TestStockTypesDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000513_stock_types").Down
	const says = "stock in quality inspection or blocked, or transfers between stock types, exist"
	t.Run("a line in quality inspection", func(t *testing.T) {
		s := newBatchScene()
		downRefused(t, down, s.tenant, append(s.received(), s.typedMovement(3, "-1", "unrestricted", &s.l1),
			s.typedMovement(4, "1", "quality_inspection", &s.l1)), says)
	})
	t.Run("a transfer's document", func(t *testing.T) {
		s := inventoryScene{tenant: id(), company: id(), doc: id()}
		downRefused(t, down, s.tenant, []stmt{step(transferDocument, s.tenant, s.doc, s.company, "MD1", "344", nil)}, says)
	})
}
