package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesOrderItemRejectionWithdrawalRules (T78g, migration 000542;
// ADR-0067, As built T78g): the rejection of an item's rest is withdrawn
// only with the order's next change kept, which it names, setting the
// item's quantity and net value to those the rejection's change kept as
// before, of an item that holds the quantity, net value and price that
// change left it, with its price unchanged; something billed does not
// stop it; the withdrawal names its change, who, by id and name, when and
// a reason, all five or none, only on a rejected item, after the
// rejection; then the item changes as any other, while the rejection and
// its withdrawal stay as they were made; the rules hold for the tables'
// owner too.
func TestSalesOrderItemRejectionWithdrawalRules(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 200, 'draft', $1, $1)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, $3, 'Bracket', 3, 'EA', 33, 1, 100, gen_random_uuid())`
	const confirm = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1 WHERE id = $1`
	const kept = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, 3, 200, 167, 'none', 'none', $4, $1)`
	// rejection is change 1's entry for item 1: 2 of 3 delivered keep round(100 × 2 ÷ 3) = 67.
	const rejection = `[{"item_no": 1, "change": "rejected", "unit": "EA", "quantity_before": "3", "quantity_after": "2", "unit_price_before": 33,
		"unit_price_after": 33, "price_unit_before": 1, "price_unit_after": 1, "net_amount_before": 100, "net_amount_after": 67,
		"rejection_reason_code": "PRICE", "rejection_reason": "Price too high"}]`
	const counted = `UPDATE sales.sales_order SET changes = changes + 1, version = version + 1 WHERE id = $1`
	const delivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by)
		VALUES ($1, $3, $2, 1, '2026-03-14', $1)`
	const deliveryItem = `INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity) VALUES ($1, $3, $2, 1, 2)`
	const billing = `INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
		currency, net_amount, status, created_by, updated_by)
		SELECT tenant_id, $2, 'BD1', legal_entity_id, customer_id, id, '2026-03-15', currency, 67, 'created', tenant_id, tenant_id
		FROM sales.sales_order WHERE id = $1`
	const billingItem = `INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount)
		VALUES ($1, $3, 1, $2, 1, 2, 67)`
	const reject = `UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1, rejection_reason_code = 'PRICE',
		rejection_reason = 'Price too high', rejected_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`
	// withdraw gives item 1 back its 3 at 100, in change $4.
	const withdraw = `UPDATE sales.sales_order_item SET quantity = $2, net_amount = $3, rejection_withdrawn_in_change = $4, rejection_withdrawn_at = now(),
		rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = $5
		WHERE sales_order_id = $1 AND item_no = 1`
	type scene struct{ tenant, order, doc, bill uuid.UUID }
	// rejected is the order with item 1's rest rejected in change 1 and
	// change 2 kept, then more.
	rejected := func(s scene, more ...stmt) []stmt {
		return append([]stmt{step(header, s.tenant, s.order), step(item, s.tenant, s.order, 1), step(item, s.tenant, s.order, 2), step(confirm, s.order),
			step(delivery, s.tenant, s.order, s.doc), step(deliveryItem, s.tenant, s.order, s.doc), step(kept, s.tenant, s.order, 1, rejection),
			step(reject, s.order), step(counted, s.order), step(kept, s.tenant, s.order, 2, `[]`)}, more...)
	}
	withdraws := func(s scene) stmt { return step(withdraw, s.order, "3", 100, 2, "The customer takes the rest") }
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a rejection withdrawn with the change kept", func(s scene) []stmt { return rejected(s, withdraws(s)) }, ""},
		{"a rejection withdrawn of an item partly billed", func(s scene) []stmt {
			return rejected(s, step(billing, s.order, s.bill), step(billingItem, s.tenant, s.order, s.bill), withdraws(s))
		}, ""},
		{"the item changed after the withdrawal", func(s scene) []stmt {
			return rejected(s, withdraws(s), step(`UPDATE sales.sales_order_item SET quantity = 4, net_amount = 133 WHERE item_no = 1`))
		}, ""},
		{"a withdrawal without a change kept", func(s scene) []stmt {
			return rejected(s, step(withdraw, s.order, "3", 100, 3, "The customer takes the rest"))
		}, "a rejection is withdrawn with the order's next change kept"},
		{"a withdrawal without a change kept, by the tables' owner", func(s scene) []stmt {
			return rejected(s, owner, step(withdraw, s.order, "3", 100, 3, "The customer takes the rest"))
		}, "a rejection is withdrawn with the order's next change kept"},
		{"a quantity other than before the rejection", func(s scene) []stmt {
			return rejected(s, step(withdraw, s.order, "2.5", 100, 2, "The customer takes the rest"))
		}, "a withdrawal gives back the quantity and net value"},
		{"a net value other than before the rejection", func(s scene) []stmt {
			return rejected(s, step(withdraw, s.order, "3", 99, 2, "The customer takes the rest"))
		}, "a withdrawal gives back the quantity and net value"},
		{"a price changed with the withdrawal", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, unit_price = 30, rejection_withdrawn_in_change = 2,
				rejection_withdrawn_at = now(), rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally',
				rejection_withdrawal_reason = 'Taken' WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "a withdrawal gives back the quantity and net value"},
		{"an item changed since the rejection", func(s scene) []stmt {
			return rejected(s, owner, step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`),
				step(`UPDATE sales.sales_order_item SET net_amount = 66 WHERE item_no = 1`),
				step(`ALTER TABLE sales.sales_order_item ENABLE TRIGGER USER`), withdraws(s))
		}, "a withdrawal gives back the quantity and net value"},
		{"an item whose rest is not rejected", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, rejection_withdrawn_in_change = 2, rejection_withdrawn_at = now(),
				rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = 'Taken'
				WHERE sales_order_id = $1 AND item_no = 2`, s.order))
		}, "a withdrawal gives back the quantity and net value"},
		{"a rejection withdrawn changed in its rejection", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, rejected_quantity = 2, rejection_withdrawn_in_change = 2,
				rejection_withdrawn_at = now(), rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally',
				rejection_withdrawal_reason = 'Taken' WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "a rejection and its withdrawal stay as they were made"},
		{"the rest rejected again after the withdrawal", func(s scene) []stmt {
			return rejected(s, withdraws(s), step(counted, s.order), step(kept, s.tenant, s.order, 3, `[]`),
				step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1, rejected_in_change = 3 WHERE item_no = 1`))
		}, "a rejection and its withdrawal stay as they were made"},
		{"a withdrawal changed", func(s scene) []stmt {
			return rejected(s, withdraws(s), step(`UPDATE sales.sales_order_item SET rejection_withdrawal_reason = 'Another' WHERE item_no = 1`))
		}, "a rejection and its withdrawal stay as they were made"},
		{"a withdrawal cleared, by the tables' owner", func(s scene) []stmt {
			return rejected(s, withdraws(s), owner, step(`UPDATE sales.sales_order_item SET rejection_withdrawn_in_change = NULL, rejection_withdrawn_at = NULL,
				rejection_withdrawn_by = NULL, rejection_withdrawn_by_name = NULL, rejection_withdrawal_reason = NULL WHERE item_no = 1`))
		}, "a rejection and its withdrawal stay as they were made"},
		{"a withdrawal without its reason", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, rejection_withdrawn_in_change = 2,
				rejection_withdrawn_at = now(), rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally'
				WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection_withdrawal"},
		{"a withdrawal without its name", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100, rejection_withdrawn_in_change = 2,
				rejection_withdrawn_at = now(), rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawal_reason = 'Taken'
				WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection_withdrawal"},
		{"a reason of white space", func(s scene) []stmt { return rejected(s, step(withdraw, s.order, "3", 100, 2, "  ")) },
			"sales_order_item_rejection_withdrawal"},
		{"a reason of 501", func(s scene) []stmt {
			return rejected(s, step(withdraw, s.order, "3", 100, 2, strings.Repeat("r", 501)))
		},
			"sales_order_item_rejection_withdrawal"},
		{"a withdrawal in the rejection's change", func(s scene) []stmt {
			return rejected(s, owner, step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`), step(withdraw, s.order, "3", 100, 1, "Taken"))
		}, "sales_order_item_rejection_withdrawal"},
		{"a withdrawal of an item never rejected", func(s scene) []stmt {
			return rejected(s, owner, step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`),
				step(`UPDATE sales.sales_order_item SET rejection_withdrawn_in_change = 2, rejection_withdrawn_at = now(), rejection_withdrawn_by = gen_random_uuid(),
					rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = 'Taken' WHERE sales_order_id = $1 AND item_no = 2`, s.order))
		}, "sales_order_item_rejection_withdrawal"},
		{"a rejected item changed without a withdrawal", func(s scene) []stmt {
			return rejected(s, step(`UPDATE sales.sales_order_item SET quantity = 3, net_amount = 100 WHERE item_no = 1`))
		}, "its rest is rejected, so it changes no more"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), order: id(), doc: id(), bill: id()}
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

// TestSalesOrderItemRejectionWithdrawalRevert (T78g, migration 000542's
// down): the revert is refused, before it changes anything, while an
// item's rejection is withdrawn, or a change kept a withdrawal.
func TestSalesOrderItemRejectionWithdrawalRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_order_item_rejection_withdrawal") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_order_item_rejection_withdrawal in db/migrations, want the one the test is about")
	}
	for name, c := range map[string]struct{ items, withdraw string }{
		"an item's rejection withdrawn": {`[]`, `UPDATE sales.sales_order_item SET rejection_withdrawn_in_change = 2, rejection_withdrawn_at = now(),
			rejection_withdrawn_by = gen_random_uuid(), rejection_withdrawn_by_name = 'Sally', rejection_withdrawal_reason = 'Taken' WHERE sales_order_id = $1`},
		"a change kept with a withdrawal": {`[{"item_no": 1, "change": "rejection_withdrawn"}]`, `SELECT $1::uuid`},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			tenant, order := id(), id()
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
				step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency, payment_term_code,
					net_amount, status, created_by, updated_by)
					VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1)`, tenant, order),
				step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
					net_amount, account_id, rejected_in_change, rejected_quantity, rejection_reason_code, rejection_reason)
					VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 20, 1, 100, gen_random_uuid(), 1, 3, 'PRICE', 'Price too high')`, tenant, order),
				step(`INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
					credit_block_before, credit_block_after, items, created_by) VALUES ($1, gen_random_uuid(), $2, 2, 4, 40, 100, 'none', 'none', $3, $1)`,
					tenant, order, c.items),
				step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`),
				step(c.withdraw, order)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would drop the withdrawals")
		})
	}
}
