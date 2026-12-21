package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// completion is the setting numbered n of the fixture's order item.
func completion(f fixture, po any, n int, completed bool) stmt {
	return step(`INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
		VALUES ($1, $2, 1, $3, $4, $5)`, f.tenant, po, n, completed, f.actor)
}

// TestItemCompletionSettings (V381, migration 000599; ADR-0082 As built
// V381): an order item's delivery-completed settings by hand are numbered
// from 1 without a gap, each changing the indicator the one before left
// (none before: not completed), of an item the order has, never changed
// or deleted.
func TestItemCompletionSettings(t *testing.T) {
	need(t)
	f := newFixture(t)
	for _, c := range []struct {
		name  string
		steps func(po any) []stmt
		want  string // empty: allowed
	}{
		{"set", func(po any) []stmt { return []stmt{completion(f, po, 1, true)} }, ""},
		{"set and taken off", func(po any) []stmt { return []stmt{completion(f, po, 1, true), completion(f, po, 2, false)} }, ""},
		{"taken off first", func(po any) []stmt { return []stmt{completion(f, po, 1, false)} }, "delivery-completed setting changes its indicator"},
		{"set twice", func(po any) []stmt { return []stmt{completion(f, po, 1, true), completion(f, po, 2, true)} },
			"delivery-completed setting changes its indicator"},
		{"a gap", func(po any) []stmt { return []stmt{completion(f, po, 2, true)} }, "delivery-completed setting changes its indicator"},
		{"numbered 0", func(po any) []stmt { return []stmt{completion(f, po, 0, true)} }, "purchase_order_item_completion_setting_no_check"},
		{"an item the order lacks", func(po any) []stmt {
			return []stmt{step(`INSERT INTO procurement.purchase_order_item_completion (tenant_id, purchase_order_id, item_no, setting_no, completed, created_by)
				VALUES ($1, $2, 2, 1, true, $3)`, f.tenant, po, f.actor)}
		}, "purchase_order_item_completion_item_fkey"},
		{"changed", func(po any) []stmt {
			return []stmt{completion(f, po, 1, true), step(`UPDATE procurement.purchase_order_item_completion SET completed = false WHERE purchase_order_id = $1`, po)}
		}, "permission denied for table purchase_order_item_completion"},
		{"deleted", func(po any) []stmt {
			return []stmt{completion(f, po, 1, true), step(`DELETE FROM procurement.purchase_order_item_completion WHERE purchase_order_id = $1`, po)}
		}, "permission denied for table purchase_order_item_completion"},
	} {
		t.Run(c.name, func(t *testing.T) {
			order := underDeliveryOrder(f, "0")
			po := order[0].args[1]
			err := asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, append(order, c.steps(po)...)...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
}

// TestItemCompletionDownRefused: 000599's down migration refuses to drop
// the settings by hand (06 §6.4: a down migration loses no data), reading
// every tenant's rows.
func TestItemCompletionDownRefused(t *testing.T) {
	need(t)
	f := newFixture(t)
	order := underDeliveryOrder(f, "0")
	downRefused(t, migrationNamed(t, "000599_order_item_delivery_completed").Down, f.tenant, append(order, completion(f, order[0].args[1], 1, true)),
		"purchase order items were set delivery completed by hand")
}
