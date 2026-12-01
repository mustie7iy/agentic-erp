package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// reasonNamed names the reason of the document's items, as a posting does
// (S2d4).
func (s countScene) reasonNamed(reason any) stmt {
	return step(`UPDATE inventory.count_item SET reason_code = $2 WHERE count_document_id = $1`, s.count, reason)
}

// TestCountReasonAtPostingRules (S2d4, migration 000533; ADR-0082 As built
// S2d4): a counted item's reason is named, where its count named none, or
// changed while its document is counted and its difference not posted; it
// is never taken off, never changed while the document is counting or
// waits for approval, and never once the item is closed or its difference
// posted.
func TestCountReasonAtPostingRules(t *testing.T) {
	need(t)
	open := func(s countScene, status string) []stmt {
		return []stmt{s.document(s.count, "PI1", status), s.item(s.count, 1, s.material, "10")}
	}
	cases := []struct {
		name string
		run  func(s countScene) []stmt
		want string // empty: allowed
	}{
		{"named where the count named none", func(s countScene) []stmt { return append(open(s, "counted"), s.counted(1), s.reasonNamed("MISS")) }, ""},
		{"changed", func(s countScene) []stmt {
			return append(open(s, "counted"), s.countedFor(1, "MISS"), s.reasonNamed("DMG"))
		}, ""},
		{"taken off", func(s countScene) []stmt {
			return append(open(s, "counted"), s.countedFor(1, "MISS"), s.reasonNamed(nil))
		}, "count_item_once"},
		{"while counting", func(s countScene) []stmt {
			return append(open(s, "counting"), s.countedFor(1, "MISS"), s.reasonNamed("DMG"))
		}, "count_item_once"},
		{"while waiting for approval", func(s countScene) []stmt {
			return append(open(s, "pending_approval"), s.countedFor(1, "MISS"), s.reasonNamed("DMG"))
		}, "count_item_once"},
		{"on a closed item", func(s countScene) []stmt {
			return append(open(s, "counted"), s.countedFor(1, "MISS"), step(`UPDATE inventory.count_item SET open = false WHERE count_document_id = $1`, s.count),
				s.reasonNamed("DMG"))
		}, "count_item_once"},
		{"closed and named at once", func(s countScene) []stmt {
			return append(open(s, "counted"), s.countedFor(1, "MISS"),
				step(`UPDATE inventory.count_item SET open = false, reason_code = 'DMG' WHERE count_document_id = $1`, s.count))
		}, "count_item_once"},
		{"on no difference", func(s countScene) []stmt {
			return []stmt{s.document(s.count, "PI1", "counted"), s.item(s.count, 1, s.material, "9"), s.counted(1), s.reasonNamed("MISS")}
		}, "count_item_reason_check"},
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

// TestCountReasonAtPostingAsOwner (S2d4, migration 000533): past the
// grants, as the owner, a posted item's reason is not changed and a
// counted item's is not taken off.
func TestCountReasonAtPostingAsOwner(t *testing.T) {
	need(t)
	ctx := context.Background()
	s := newCountScene()
	loss := id()
	for name, sts := range map[string][]stmt{
		"a posted item's reason changed": {s.inventoryScene.document(loss, "MD2", "702", nil),
			step(`UPDATE inventory.count_item SET open = false, difference = -1, amount = 5, material_document_id = $2 WHERE count_document_id = $1`,
				s.count, loss), s.reasonNamed("DMG")},
		"a counted item's reason taken off": {s.reasonNamed(nil)},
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
			if err := all(tx, append(s.received()[:3], s.document(s.count, "PI1", "counted"), s.item(s.count, 1, s.material, "10"),
				s.countedFor(1, "MISS"))...); err != nil {
				t.Fatal(err)
			}
			last := len(sts) - 1
			if err := all(tx, sts[:last]...); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, sts[last].sql, sts[last].args...), "count_item_once")
		})
	}
}
