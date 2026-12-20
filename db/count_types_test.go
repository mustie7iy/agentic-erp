package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// typedItem inserts item no of the document counting the batch (nil:
// none) in the stock type.
func (s countBatchScene) typedItem(doc uuid.UUID, no int, batch *uuid.UUID, stockType string) stmt {
	return step(`INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id,
		book_quantity, batch_id, stock_type) VALUES ($1, $2, $3, $4, $5, $6, 10, $7, $8)`, s.tenant, doc, no, s.material, s.plant, s.location,
		batch, stockType)
}

// TestCountStockTypeRules (V356, migration 000592; ADR-0082 As built
// V356): a count item counts one of the three stock types, unrestricted
// when it names none; a material's batch is counted once per stock type in
// a document and has one open count per stock type at a location; the
// type is fixed; a recount document's item pairs with the first's of the
// same type.
func TestCountStockTypeRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s countBatchScene) []stmt
		want string // empty: allowed
	}{
		{"a batch in each stock type", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "unrestricted"),
				s.typedItem(s.count, 2, &s.l1, "quality_inspection"), s.typedItem(s.count, 3, &s.l1, "blocked")}
		}, ""},
		{"restricted stock", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "restricted")}
		}, "count_item_stock_type_check"},
		{"a batch twice in blocked stock", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "blocked"), s.typedItem(s.count, 2, &s.l1, "blocked")}
		}, "count_item_material_once"},
		{"a batch's blocked stock counted open twice", func(s countBatchScene) []stmt {
			other := id()
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "blocked"), s.document(other, "PI2", nil),
				s.typedItem(other, 1, &s.l1, "blocked")}
		}, "count_item_one_open"},
		{"a stock type changed", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "blocked"),
				step(`UPDATE inventory.count_item SET stock_type = 'unrestricted' WHERE count_document_id = $1`, s.count)}
		}, "permission denied"},
		{"a recount of the same type", func(s countBatchScene) []stmt {
			r := id()
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "blocked"), s.counted(1), s.document(r, "PI2", s.count),
				s.handed(r), s.typedItem(r, 1, &s.l1, "blocked")}
		}, ""},
		{"a recount of another type", func(s countBatchScene) []stmt {
			r := id()
			return []stmt{s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "blocked"), s.counted(1), s.document(r, "PI2", s.count),
				s.handed(r), s.typedItem(r, 1, &s.l1, "unrestricted")}
		}, "count_recount_paired"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newCountBatchScene()
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, append(s.received()[:5], c.run(s)...)...) })
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want no error", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("unrestricted by default", func(t *testing.T) {
		s := newCountBatchScene()
		var got string
		err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			if err := all(tx, append(s.received()[:5], s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false))...); err != nil {
				return err
			}
			return tx.QueryRow(context.Background(), `SELECT stock_type FROM inventory.count_item WHERE count_document_id = $1`, s.count).Scan(&got)
		})
		if err != nil || got != "unrestricted" {
			t.Errorf("an item naming no type: got %q %v, want unrestricted", got, err)
		}
	})
}

// TestCountStockTypeDownRefused (V356, migration 000592): the down
// refuses, rather than drops, count items of quality inspection or blocked
// stock (06 §6.4), reading every tenant's rows.
func TestCountStockTypeDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000592_count_stock_types").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := newCountBatchScene()
	if err := all(tx, append(append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received()[:5]...),
		s.document(s.count, "PI1", nil), s.typedItem(s.count, 1, &s.l1, "quality_inspection"), step(`SELECT set_config('app.tenant_id', '', true)`),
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
	failsWith(t, exec(tx, down), "count items of quality inspection or blocked stock exist")
}
