package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesOrderItemRequestedDeliveryRules (V253, migration 000674;
// ADR-0067, As built V253): an item's own requested delivery date is its
// order's date or later, when it is written and when it changes; it
// changes only with the order's next change kept, while the order is not
// cancelled, also for the tables' owner; an update that writes the date
// it has is no change.
func TestSalesOrderItemRequestedDeliveryRules(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, requested_delivery_date) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 20, 1, 100, gen_random_uuid(), $3)`
	const kept = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by) VALUES ($1, gen_random_uuid(), $2, 1, 2, 100, 100, 'none', 'none', '[]', $1)`
	const redate = `UPDATE sales.sales_order_item SET requested_delivery_date = $2 WHERE sales_order_id = $1`
	const cancel = `UPDATE sales.sales_order SET status = 'cancelled', cancellation_reason = 'Withdrawn', cancelled_at = now(), cancelled_by = tenant_id,
		cancelled_by_name = 'Ann', version = version + 1 WHERE id = $1`
	type scene struct{ tenant, order uuid.UUID }
	ordered := func(s scene, day any, more ...stmt) []stmt {
		return append([]stmt{step(header, s.tenant, s.order), step(item, s.tenant, s.order, day)}, more...)
	}
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"an item asked for the order's date", func(s scene) []stmt { return ordered(s, "2026-03-12") }, ""},
		{"an item asked for none", func(s scene) []stmt { return ordered(s, nil) }, ""},
		{"an item asked for the day before the order's", func(s scene) []stmt { return ordered(s, "2026-03-11") },
			"delivery is asked for on the order's date or later"},
		{"a date changed with the change kept", func(s scene) []stmt {
			return ordered(s, nil, step(kept, s.tenant, s.order), step(redate, s.order, "2026-04-01"))
		}, ""},
		{"a date changed before the order's with the change kept", func(s scene) []stmt {
			return ordered(s, "2026-03-20", step(kept, s.tenant, s.order), step(redate, s.order, "2026-03-01"))
		}, "delivery is asked for on the order's date or later"},
		{"a date cleared with the change kept", func(s scene) []stmt {
			return ordered(s, "2026-03-20", step(kept, s.tenant, s.order), step(redate, s.order, nil))
		}, ""},
		{"a date changed without a change kept", func(s scene) []stmt { return ordered(s, "2026-03-20", step(redate, s.order, "2026-04-01")) },
			"its requested delivery date changes by a kept change"},
		{"a date changed without a change kept, by the tables' owner", func(s scene) []stmt {
			return ordered(s, "2026-03-20", step(`SET LOCAL ROLE erp_owner`), step(redate, s.order, "2026-04-01"))
		}, "its requested delivery date changes by a kept change"},
		{"a cancelled order's item redated with a change kept", func(s scene) []stmt {
			return ordered(s, "2026-03-20", step(cancel, s.order), step(kept, s.tenant, s.order), step(redate, s.order, "2026-04-01"))
		}, "its requested delivery date changes by a kept change"},
		{"the date it has written again", func(s scene) []stmt { return ordered(s, "2026-03-20", step(redate, s.order, "2026-03-20")) }, ""},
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

// TestSalesOrderItemRequestedDeliveryRevert (V253, migration 000674's
// down): the revert is refused, before it changes anything, while an item
// asks for its own delivery date.
func TestSalesOrderItemRequestedDeliveryRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_order_item_requested_delivery") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_order_item_requested_delivery in db/migrations, want the one the test is about")
	}
	ctx := context.Background()
	tx, err := testDB.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant, order := id(), id()
	if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
		step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency, payment_term_code,
			net_amount, status, created_by, updated_by) VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100,
			'draft', $1, $1)`, tenant, order),
		step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
			net_amount, account_id, requested_delivery_date) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 20, 1, 100, gen_random_uuid(), '2026-03-20')`,
			tenant, order)); err != nil {
		t.Fatal(err)
	}
	failsWith(t, exec(tx, down), "reverting would drop it")
}
