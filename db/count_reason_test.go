package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// countedFor sets the item's count whole, 9 EA, naming the reason.
func (s countScene) countedFor(no int, reason string) stmt {
	return step(`UPDATE inventory.count_item SET counted_quantity = 9, entry_quantity = 9, entry_uom_code = 'EA', counted_at = now(), counted_by = $1,
		counted_by_name = 'Wade', reason_code = $4 WHERE count_document_id = $2 AND item_no = $3`, s.tenant, s.count, no, reason)
}

// earlierWithReason keeps the item's count as its earlier count no, its
// reason with it, as the application does: copied from the item.
func (s countScene) earlierWithReason(item, no int) stmt {
	return step(`INSERT INTO inventory.count_item_recount (tenant_id, count_document_id, item_no, count_no, counted_quantity, entry_quantity,
		entry_uom_code, counted_at, counted_by, counted_by_name, reason_code, recounted_by, recounted_by_name)
		SELECT tenant_id, count_document_id, item_no, $3, counted_quantity, entry_quantity, entry_uom_code, counted_at, counted_by, counted_by_name,
			reason_code, tenant_id, 'Ines'
		FROM inventory.count_item WHERE count_document_id = $1 AND item_no = $2`, s.count, item, no)
}

// clearedWithReason takes the item's count off with its reason and raises
// its recounts by one.
func (s countScene) clearedWithReason(item int) stmt {
	return step(`UPDATE inventory.count_item SET counted_quantity = NULL, entry_quantity = NULL, entry_uom_code = NULL, counted_at = NULL,
		counted_by = NULL, counted_by_name = NULL, reason_code = NULL, recounts = recounts + 1 WHERE count_document_id = $1 AND item_no = $2`, s.count, item)
}

// TestCountReasonRules (S2d3, migration 000518; ADR-0082 As built S2d3):
// an item's count names a reason, of 1 to 10 capitals, digits or
// underscores, only with a count that differs from the book; the reason
// is entered with the count and never changed after; a recount keeps it
// with the earlier count, which is the item's count as it was, reason
// included, and takes it off the item with the count.
func TestCountReasonRules(t *testing.T) {
	need(t)
	open := func(s countScene, book string) []stmt {
		return []stmt{s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, book)}
	}
	cases := []struct {
		name string
		run  func(s countScene) []stmt
		want string // empty: allowed
	}{
		{"a loss with a reason", func(s countScene) []stmt { return append(open(s, "10"), s.countedFor(1, "MISS")) }, ""},
		{"a gain with a reason", func(s countScene) []stmt { return append(open(s, "8.5"), s.countedFor(1, "FOUND_1")) }, ""},
		{"a recount keeping the reason", func(s countScene) []stmt {
			return append(open(s, "10"), s.countedFor(1, "MISS"), s.earlierWithReason(1, 1), s.clearedWithReason(1), s.countedFor(1, "DMG"))
		}, ""},
		{"a reason on no difference", func(s countScene) []stmt { return append(open(s, "9"), s.countedFor(1, "MISS")) }, "count_item_reason_check"},
		{"a reason without a count", func(s countScene) []stmt {
			return append(open(s, "10"), step(`UPDATE inventory.count_item SET reason_code = 'MISS' WHERE count_document_id = $1`, s.count))
		}, "count_item_reason_check"},
		{"a reason in small letters", func(s countScene) []stmt { return append(open(s, "10"), s.countedFor(1, "miss")) }, "count_item_reason_code_check"},
		{"a reason of eleven", func(s countScene) []stmt { return append(open(s, "10"), s.countedFor(1, "MISSING_ONE")) }, "count_item_reason_code_check"},
		{"a count's reason changed", func(s countScene) []stmt {
			return append(open(s, "10"), s.countedFor(1, "MISS"),
				step(`UPDATE inventory.count_item SET reason_code = 'DMG' WHERE count_document_id = $1`, s.count))
		}, "count_item_once"},
		{"a count's reason added after", func(s countScene) []stmt {
			return append(open(s, "10"), s.counted(1), step(`UPDATE inventory.count_item SET reason_code = 'DMG' WHERE count_document_id = $1`, s.count))
		}, "count_item_once"},
		{"a recount keeping the item's reason", func(s countScene) []stmt {
			return append(open(s, "10"), s.countedFor(1, "MISS"), s.earlierWithReason(1, 1), s.cleared(1))
		}, "count_item_once"},
		{"an earlier count without the item's reason", func(s countScene) []stmt {
			return append(open(s, "10"), s.countedFor(1, "MISS"), s.earlier(1, 1))
		}, "count_item_recount_check"},
		{"an earlier count's reason in small letters", func(s countScene) []stmt {
			return append(open(s, "10"), s.countedFor(1, "MISS"), step(`INSERT INTO inventory.count_item_recount (tenant_id, count_document_id, item_no,
				count_no, counted_quantity, entry_quantity, entry_uom_code, counted_at, counted_by, reason_code, recounted_by, recounted_by_name)
				VALUES ($1, $2, 1, 1, 9, 9, 'EA', now(), $1, 'miss', $1, 'Ines')`, s.tenant, s.count))
		}, "count_item_recount_reason_code_check"},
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

// TestCountReasonTriggersAsOwner (S2d3, migration 000518): past the
// grants, as the owner, a count's reason is not changed, and an earlier
// count is the item's count with its reason.
func TestCountReasonTriggersAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newCountScene()
	for name, c := range map[string]struct {
		st   stmt
		want string
	}{
		"a count's reason changed":            {step(`UPDATE inventory.count_item SET reason_code = 'DMG' WHERE count_document_id = $1`, s.count), "count_item_once"},
		"a count's reason taken off":          {step(`UPDATE inventory.count_item SET reason_code = NULL WHERE count_document_id = $1`, s.count), "count_item_once"},
		"an earlier count without its reason": {s.earlier(1, 1), "count_item_recount_check"},
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id', $1, true)", s.tenant.String()); err != nil {
				t.Fatal(err)
			}
			if err := all(tx, append(s.received()[:3], s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, "10"),
				s.countedFor(1, "MISS"))...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, c.st.sql, c.st.args...), c.want)
		})
	}
}

// TestCountReasonDownRefused (S2d3, migration 000518): the down refuses,
// rather than drops, a count's reason and an earlier count's (06 §6.4: a
// down migration loses no data), reading every tenant's rows: a migrating
// role held to row-level security fails it rather than finding none.
func TestCountReasonDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000518_count_difference_reasons").Down
	for name, last := range map[string][]func(s countScene) stmt{
		"a count's reason": nil,
		// The earlier count keeps the reason the item no longer names.
		"an earlier count's reason": {func(s countScene) stmt { return s.earlierWithReason(1, 1) }, func(s countScene) stmt { return s.clearedWithReason(1) }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			s := newCountScene()
			stmts := append(append([]stmt{step(`SELECT set_config('app.tenant_id', $1, true)`, s.tenant.String())}, s.received()[:3]...),
				s.document(s.count, "PI1", "counting"), s.item(s.count, 1, s.material, "10"), s.countedFor(1, "MISS"))
			for _, f := range last {
				stmts = append(stmts, f(s))
			}
			if err := all(tx, append(stmts, step(`SELECT set_config('app.tenant_id', '', true)`), step(`SAVEPOINT migrator`))...); err != nil {
				t.Fatal(err)
			}
			if err := asMigrator(tx); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "row-level security")
			if err := exec(tx, `ROLLBACK TO SAVEPOINT migrator`); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "counts naming a reason for their difference exist")
		})
	}
}
