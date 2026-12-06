package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// countBatchScene is batchScene with a count document of its location.
type countBatchScene struct {
	batchScene
	count uuid.UUID
}

func newCountBatchScene() countBatchScene {
	return countBatchScene{batchScene: newBatchScene(), count: id()}
}

func (s countBatchScene) document(doc uuid.UUID, number string, recountOf any) stmt {
	return step(`INSERT INTO inventory.count_document (tenant_id, id, legal_entity_id, fiscal_year, number, plant_id, storage_location_id,
		document_date, status, created_by, updated_by, recount_of) VALUES ($1, $2, $3, 2026, $4, $5, $6, '2026-11-20', 'counting', $1, $1, $7)`,
		s.tenant, doc, s.company, number, s.plant, s.location, recountOf)
}

// item inserts item no of the document counting the batch (nil: none),
// added by the count when added.
func (s countBatchScene) item(doc uuid.UUID, no int, batch *uuid.UUID, book string, added bool) stmt {
	return step(`INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id,
		book_quantity, batch_id, added) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9)`, s.tenant, doc, no, s.material, s.plant, s.location,
		book, batch, added)
}

// counted sets the first document's item's count whole.
func (s countBatchScene) counted(no int) stmt {
	return step(`UPDATE inventory.count_item SET counted_quantity = 9, entry_quantity = 9, entry_uom_code = 'EA', counted_at = now(), counted_by = $1
		WHERE count_document_id = $2 AND item_no = $3`, s.tenant, s.count, no)
}

// TestCountBatchRules (S2c5, migration 000572; ADR-0082 As built S2c5): a
// count item counts a batch of its material, once per document; a
// material's batch has one open count at a location, while two batches of
// a material are counted at once; an item the count added counts a batch,
// of book zero; the batch and whether the count added it are fixed; a
// recount document's item pairs with the first's of the same batch, and a
// line the recount document adds pairs with none.
func TestCountBatchRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(s countBatchScene) []stmt
		want string // empty: allowed
	}{
		{"two batches of a material", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.item(s.count, 2, &s.l2, "5", false)}
		}, ""},
		{"a batch added by the count", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.item(s.count, 2, &s.l2, "0", true)}
		}, ""},
		{"a batch twice in a document", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.item(s.count, 2, &s.l1, "10", false)}
		}, "count_item_material_once"},
		{"a material without a batch twice", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, nil, "10", false), s.item(s.count, 2, nil, "10", false)}
		}, "count_item_material_once"},
		{"a batch of another material", func(s countBatchScene) []stmt {
			other := id()
			return []stmt{s.document(s.count, "PI1", nil), s.batch(other, id(), "L9", "2026-11-01", nil), s.item(s.count, 1, &other, "0", false)}
		}, "count_item_batch_fkey"},
		{"a batch counted open twice at a location", func(s countBatchScene) []stmt {
			other := id()
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.document(other, "PI2", nil),
				step(`INSERT INTO inventory.count_item (tenant_id, count_document_id, item_no, material_id, plant_id, storage_location_id, book_quantity,
					batch_id) VALUES ($1, $2, 1, $3, $4, $5, 10, $6)`, s.tenant, other, s.material, s.plant, s.location, s.l1)}
		}, "count_item_one_open"},
		{"an added item of no batch", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, nil, "0", true)}
		}, "count_item_added_check"},
		{"an added item with a book", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "1", true)}
		}, "count_item_added_check"},
		{"a batch changed", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false),
				step(`UPDATE inventory.count_item SET batch_id = $2 WHERE count_document_id = $1`, s.count, s.l2)}
		}, "permission denied"},
		{"an item made added", func(s countBatchScene) []stmt {
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "0", false),
				step(`UPDATE inventory.count_item SET added = true WHERE count_document_id = $1`, s.count)}
		}, "permission denied"},
		{"a recount of a batch", func(s countBatchScene) []stmt {
			r := id()
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.counted(1), s.document(r, "PI2", s.count),
				s.handed(r), s.item(r, 1, &s.l1, "10", false), s.item(r, 2, &s.l2, "0", true)}
		}, ""},
		{"a recount of another batch", func(s countBatchScene) []stmt {
			r := id()
			return []stmt{s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.counted(1), s.document(r, "PI2", s.count),
				s.handed(r), s.item(r, 1, &s.l2, "10", false)}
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
}

// handed hands item 1 of the scene's document to the recount document r.
func (s countBatchScene) handed(r uuid.UUID) stmt {
	return step(`UPDATE inventory.count_item SET open = false, recount_document_id = $2 WHERE count_document_id = $1 AND item_no = 1`, s.count, r)
}

// TestCountBatchPairedAsOwner (S2c5, migration 000572): past the grants,
// as the owner, a recount document's item of another batch than the one
// handed to it is refused at commit.
func TestCountBatchPairedAsOwner(t *testing.T) {
	need(t)
	s, r := newCountBatchScene(), id()
	err := asApp(t, s.tenant, asOwner(func(tx pgx.Tx) error {
		return all(tx, append(s.received()[:5], s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), s.counted(1),
			s.document(r, "PI2", s.count), s.handed(r), s.item(r, 1, &s.l1, "10", false),
			step(`UPDATE inventory.count_item SET batch_id = $2 WHERE count_document_id = $1`, r, s.l2))...)
	}))
	failsWith(t, err, "count_recount_paired")
}

// TestCountBatchDownRefused (S2c5, migration 000572): the down refuses,
// rather than drops, count items of batches (06 §6.4), reading every
// tenant's rows: a migrating role held to row-level security fails it
// rather than finding none.
func TestCountBatchDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000572_count_batches").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s := newCountBatchScene()
	if err := all(tx, append(append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received()[:5]...),
		s.document(s.count, "PI1", nil), s.item(s.count, 1, &s.l1, "10", false), step(`SELECT set_config('app.tenant_id', '', true)`),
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
	failsWith(t, exec(tx, down), "count items of batches exist")
}
