package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// recountOf inserts a counting recount document r of the scene's
// location recounting the document first.
func (s countScene) recountOf(r, first uuid.UUID, number string) stmt {
	return step(`INSERT INTO inventory.count_document (tenant_id, id, legal_entity_id, fiscal_year, number, plant_id, storage_location_id,
		document_date, status, created_by, updated_by, recount_of) VALUES ($1, $2, $3, 2026, $4, $5, $6, '2026-11-20', 'counting', $1, $1, $7)`,
		s.tenant, r, s.company, number, s.plant, s.location, first)
}

// handed hands item 1 of the scene's document to the recount document r,
// closing it, as the application does.
func (s countScene) handed(r uuid.UUID) stmt {
	return step(`UPDATE inventory.count_item SET open = false, recount_document_id = $2 WHERE count_document_id = $1 AND item_no = 1`, s.count, r)
}

// countedFirst is the scene's document, counted, its item 1 of book 10
// counted.
func (s countScene) countedFirst() []stmt {
	return []stmt{s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, "10"), s.counted(1),
		step(`UPDATE inventory.count_document SET status = 'counted', version = 2 WHERE id = $1`, s.count)}
}

// TestRecountDocumentRules (S2d5, migration 000535; ADR-0082 As built
// S2d5): a recount document names a first of its own location, never
// itself, and never names another later; an item is handed to it once,
// never back, only while open, counted and not posted on a counting or
// counted document, closing as it goes, to a counting document recounting
// its own, and posts nothing after; the two documents pair item by item,
// material and book alike, at commit.
func TestRecountDocumentRules(t *testing.T) {
	need(t)
	r := id()
	pair := func(s countScene) []stmt {
		return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"), s.handed(r), s.item(r, 1, s.material, "10"))
	}
	cases := []struct {
		name string
		run  func(s countScene) []stmt
		want string // empty: allowed
	}{
		{"a recount document and its item", pair, ""},
		{"an item of a counting document handed over", func(s countScene) []stmt {
			return []stmt{s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, "10"), s.counted(1), s.recountOf(r, s.count, "PI2"),
				s.handed(r), s.item(r, 1, s.material, "10")}
		}, ""},
		{"a recount document of itself", func(s countScene) []stmt { return []stmt{s.recountOf(r, r, "PI2")} }, "count_document_recount_of_check"},
		{"a recount document of another location's", func(s countScene) []stmt {
			return []stmt{step(countDocumentInsert, s.tenant, s.count, s.company, "PI1", s.plant, id(), "counted"), s.recountOf(r, s.count, "PI2")}
		}, "count_document_recount_of_fkey"},
		{"a recount document of no document", func(s countScene) []stmt { return []stmt{s.recountOf(r, id(), "PI2")} }, "count_document_recount_of_fkey"},
		{"a document made a recount later", func(s countScene) []stmt {
			return append(s.countedFirst(), s.document(r, "PI2", "counting"),
				step(`UPDATE inventory.count_document SET recount_of = $2 WHERE id = $1`, r, s.count))
		}, "permission denied"},
		{"an item not counted handed over", func(s countScene) []stmt {
			return []stmt{s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, "10"), s.recountOf(r, s.count, "PI2"), s.handed(r)}
		}, "count_item_once"},
		{"an item handed over left open", func(s countScene) []stmt {
			return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"),
				step(`UPDATE inventory.count_item SET recount_document_id = $2 WHERE count_document_id = $1`, s.count, r))
		}, "count_item_once"},
		{"an item handed to a document recounting another", func(s countScene) []stmt {
			other := id()
			return append(s.countedFirst(), s.document(other, "PI3", "counting"), s.recountOf(r, other, "PI2"), s.handed(r))
		}, "count_item_once"},
		{"an item handed to a counted recount document", func(s countScene) []stmt {
			return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"),
				step(`UPDATE inventory.count_document SET status = 'counted', version = 2 WHERE id = $1`, r), s.handed(r))
		}, "count_item_once"},
		{"an item of a document pending approval handed over", func(s countScene) []stmt {
			return append(s.countedFirst(), step(`UPDATE inventory.count_document SET status = 'pending_approval', workflow_request_id = $2,
				difference_value = 100, currency = 'EUR', version = 3 WHERE id = $1`, s.count, id()), s.recountOf(r, s.count, "PI2"), s.handed(r))
		}, "count_item_once"},
		{"an item handed back", func(s countScene) []stmt {
			return append(pair(s), step(`UPDATE inventory.count_item SET recount_document_id = NULL WHERE count_document_id = $1`, s.count))
		}, "count_item_once"},
		{"an item handed over reopened", func(s countScene) []stmt {
			return append(pair(s), step(`UPDATE inventory.count_item SET open = true WHERE count_document_id = $1`, s.count))
		}, "count_item_once"},
		{"an item handed over posted", func(s countScene) []stmt {
			return append(pair(s), step(`UPDATE inventory.count_item SET difference = 0, amount = 0 WHERE count_document_id = $1`, s.count))
		}, "count_item_recount_document_check"},
		{"a recount's item no item of the first's handed over", func(s countScene) []stmt {
			return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"), step(`UPDATE inventory.count_item SET open = false WHERE count_document_id = $1`,
				s.count), s.item(r, 1, s.material, "10"))
		}, "count_recount_paired"},
		{"an item handed over to a document not counting it", func(s countScene) []stmt {
			return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"), s.handed(r))
		}, "count_recount_paired"},
		{"a recount's item of another book", func(s countScene) []stmt {
			return append(s.countedFirst(), s.recountOf(r, s.count, "PI2"), s.handed(r), s.item(r, 1, s.material, "9"))
		}, "count_recount_paired"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newCountScene()
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, append(s.received()[:3], c.run(s)...)...) })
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

// TestRecountDocumentTriggersAsOwner (S2d5, migration 000535): past the
// grants, as the owner, an item handed over is not handed back or on, and
// the pair is still checked at commit.
func TestRecountDocumentTriggersAsOwner(t *testing.T) {
	need(t)
	for name, c := range map[string]struct {
		st   func(s countScene, r uuid.UUID) stmt
		want string
	}{
		"handed back": {func(s countScene, _ uuid.UUID) stmt {
			return step(`UPDATE inventory.count_item SET recount_document_id = NULL WHERE count_document_id = $1`, s.count)
		}, "count_item_once"},
		"handed on": {func(s countScene, _ uuid.UUID) stmt {
			return step(`UPDATE inventory.count_item SET recount_document_id = $2 WHERE count_document_id = $1`, s.count, s.count)
		}, "count_item_once"},
		"a recount's second item no item of the first's": {func(s countScene, r uuid.UUID) stmt { return s.item(r, 2, id(), "10") },
			"count_recount_paired"},
	} {
		t.Run(name, func(t *testing.T) {
			s, r := newCountScene(), id()
			err := asApp(t, s.tenant, asOwner(func(tx pgx.Tx) error {
				return all(tx, append(append(s.received()[:3], s.countedFirst()...), s.recountOf(r, s.count, "PI2"), s.handed(r),
					s.item(r, 1, s.material, "10"), c.st(s, r))...)
			}))
			failsWith(t, err, c.want)
		})
	}
}

// TestRecountDocumentDownRefused (S2d5, migration 000535): the down
// refuses, rather than drops, recount documents (06 §6.4), reading every
// tenant's rows: a migrating role held to row-level security fails it
// rather than finding none.
func TestRecountDocumentDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000535_count_recount_documents").Down
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	s, r := newCountScene(), id()
	if err := all(tx, append(append(append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received()[:3]...),
		s.countedFirst()...), s.recountOf(r, s.count, "PI2"), s.handed(r), s.item(r, 1, s.material, "10"),
		step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
		t.Fatal(err)
	}
	if err := asMigrator(tx); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "row-level security")
	if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "recount documents linked to a first count document exist")
}
