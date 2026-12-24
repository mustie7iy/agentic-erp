package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesOrderDeliveryBlockRules (V259, migration 000637; ADR-0067, As
// built V259): an order's delivery block is a well-formed code with a
// description of 1 to 80 characters, both or neither; it is set when the
// order is written and changed only with the order's next change kept,
// also for the tables' owner; an order blocked for delivery takes no
// delivery, while the same order unblocked does; a kept change names the
// block before and after only when it changed it, to another block, each
// a code with its description.
func TestSalesOrderDeliveryBlockRules(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by, delivery_block_code, delivery_block)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1, $3, $4)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 20, 1, 100, gen_random_uuid())`
	const confirm = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1 WHERE id = $1`
	const kept = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by, delivery_block_changed, delivery_block_code_before, delivery_block_before,
		delivery_block_code_after, delivery_block_after)
		VALUES ($1, gen_random_uuid(), $2, 1, 3, 100, 100, 'none', 'none', '[]', $1, $3, $4, $5, $6, $7)`
	const block = `UPDATE sales.sales_order SET delivery_block_code = $2, delivery_block = $3, changes = changes + 1, version = version + 1 WHERE id = $1`
	const delivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by)
		VALUES ($1, gen_random_uuid(), $2, 1, '2026-03-14', $1)`
	type scene struct{ tenant, order uuid.UUID }
	held := func(s scene, code, description any, more ...stmt) []stmt {
		return append([]stmt{step(header, s.tenant, s.order, code, description), step(item, s.tenant, s.order)}, more...)
	}
	change := func(s scene, changed bool, before, after any) stmt {
		var bd, ad any
		if before != nil {
			bd = "Awaiting prepayment"
		}
		if after != nil {
			ad = "Customer asked to wait"
		}
		return step(kept, s.tenant, s.order, changed, before, bd, after, ad)
	}
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"an order created blocked", func(s scene) []stmt { return held(s, "PREPAY", "Awaiting prepayment", step(confirm, s.order)) }, ""},
		{"a block's code without its description", func(s scene) []stmt { return held(s, "PREPAY", nil) }, "sales_order_delivery_block"},
		{"a description without its code", func(s scene) []stmt { return held(s, nil, "Awaiting prepayment") }, "sales_order_delivery_block"},
		{"a code in small letters", func(s scene) []stmt { return held(s, "prepay", "Awaiting prepayment") }, "sales_order_delivery_block"},
		{"a description of 81", func(s scene) []stmt { return held(s, "PREPAY", strings.Repeat("d", 81)) }, "sales_order_delivery_block"},
		{"a block replaced with the change kept", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", step(confirm, s.order), change(s, true, "PREPAY", "WAIT"),
				step(block, s.order, "WAIT", "Customer asked to wait"))
		}, ""},
		{"a block removed with the change kept", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", change(s, true, "PREPAY", nil), step(block, s.order, nil, nil))
		}, ""},
		{"a block set with the confirmation", func(s scene) []stmt {
			return held(s, nil, nil, step(`UPDATE sales.sales_order SET status = 'confirmed', delivery_block_code = 'WAIT', delivery_block = 'Wait',
				version = version + 1 WHERE id = $1`, s.order))
		}, "its delivery block is set or removed by a kept change"},
		{"a block removed with the cancellation, by the tables' owner", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", owner, step(`UPDATE sales.sales_order SET status = 'cancelled', cancellation_reason = 'Withdrawn',
				cancelled_at = now(), cancelled_by = tenant_id, cancelled_by_name = 'Ann', delivery_block_code = NULL, delivery_block = NULL WHERE id = $1`, s.order))
		}, "its delivery block is set or removed by a kept change"},
		{"a block's description rewritten with the confirmation", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", step(`UPDATE sales.sales_order SET status = 'confirmed', delivery_block = 'Paid' WHERE id = $1`, s.order))
		}, "its delivery block is set or removed by a kept change"},
		{"an order blocked confirmed and cancelled", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", step(confirm, s.order), step(`UPDATE sales.sales_order SET status = 'cancelled',
				cancellation_reason = 'Withdrawn', cancelled_at = now(), cancelled_by = tenant_id, cancelled_by_name = 'Ann', version = version + 1 WHERE id = $1`, s.order))
		}, ""},
		{"a delivery of an order blocked", func(s scene) []stmt {
			return held(s, "PREPAY", "Awaiting prepayment", step(confirm, s.order), step(delivery, s.tenant, s.order))
		}, "is blocked for credit or for delivery"},
		{"a delivery of an order unblocked", func(s scene) []stmt {
			return held(s, nil, nil, step(confirm, s.order), step(delivery, s.tenant, s.order))
		}, ""},
		{"a change kept naming a block it kept", func(s scene) []stmt { return held(s, nil, nil, change(s, false, nil, "WAIT")) },
			"sales_order_change_delivery_block"},
		{"a change of the block to the same block", func(s scene) []stmt { return held(s, nil, nil, change(s, true, "WAIT", "WAIT")) },
			"sales_order_change_delivery_block"},
		{"a change of the block from none to none", func(s scene) []stmt { return held(s, nil, nil, change(s, true, nil, nil)) },
			"sales_order_change_delivery_block"},
		{"a change naming a code without its description", func(s scene) []stmt {
			return held(s, nil, nil, step(kept, s.tenant, s.order, true, nil, nil, "WAIT", nil))
		}, "sales_order_change_delivery_block"},
		{"a change naming a code in small letters", func(s scene) []stmt {
			return held(s, nil, nil, step(kept, s.tenant, s.order, true, "prepay", "Awaiting prepayment", nil, nil))
		}, "sales_order_change_delivery_block"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), order: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, c.run(s)...) })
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

// TestSalesOrderDeliveryBlockRevert (V259, migration 000637's down): the
// revert is refused, before it changes anything, while an order is
// blocked for delivery or a change set or removed a block.
func TestSalesOrderDeliveryBlockRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_order_delivery_block") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_order_delivery_block in db/migrations, want the one the test is about")
	}
	for name, c := range map[string]struct {
		code, description any
		changed           bool
	}{
		"an order blocked":         {"PREPAY", "Awaiting prepayment", false},
		"a change removed a block": {nil, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			tenant, order := id(), id()
			before, beforeText := any(nil), any(nil)
			if c.changed {
				before, beforeText = "PREPAY", "Awaiting prepayment"
			}
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
				step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency, payment_term_code,
					net_amount, status, created_by, updated_by, delivery_block_code, delivery_block)
					VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1, $3, $4)`,
					tenant, order, c.code, c.description),
				step(`INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
					credit_block_before, credit_block_after, items, created_by, delivery_block_changed, delivery_block_code_before, delivery_block_before)
					VALUES ($1, gen_random_uuid(), $2, 1, 2, 100, 100, 'none', 'none', '[]', $1, $3, $4, $5)`, tenant, order, c.changed, before, beforeText)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would drop them")
		})
	}
}
