package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesOrderItemRejectionRules (T78f, migration 000541; ADR-0067, As
// built T78f): an item's undelivered rest is rejected only with the
// order's next change kept, which it names, on an item with something
// delivered, something open and nothing in an outbound delivery, keeping
// what is delivered as its quantity and the value of that, rounded half
// away from zero, as its net value, at its price, with the rest it took
// off and a well-formed reason, all three or none; then it changes no
// more; something billed does not stop a rejection; a removed item is not
// rejected; the rules hold for the tables' owner too.
func TestSalesOrderItemRejectionRules(t *testing.T) {
	need(t)
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 200, 'draft', $1, $1)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id) VALUES ($1, $2, $3, 'Bracket', 3, 'EA', 33, 1, 100, gen_random_uuid())`
	const confirm = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1 WHERE id = $1`
	const kept = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, 3, 200, 167, 'none', 'none', '[]', $1)`
	const delivery = `INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by)
		VALUES ($1, $3, $2, 1, '2026-03-14', $1)`
	const deliveryItem = `INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity) VALUES ($1, $3, $2, 1, $4)`
	const billing = `INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
		currency, net_amount, status, created_by, updated_by)
		SELECT tenant_id, $2, 'BD1', legal_entity_id, customer_id, id, '2026-03-15', currency, 67, 'created', tenant_id, tenant_id
		FROM sales.sales_order WHERE id = $1`
	const billingItem = `INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount)
		VALUES ($1, $3, 1, $2, 1, 2, 67)`
	// reject sets item 1's rejection: 2 of 3 delivered keep round(100 × 2 ÷ 3) = 67.
	const reject = `UPDATE sales.sales_order_item SET quantity = $2, net_amount = $3, rejected_quantity = $4, rejection_reason_code = 'PRICE', rejection_reason = 'Price too high',
		rejected_in_change = $5 WHERE sales_order_id = $1 AND item_no = 1`
	const remove = `UPDATE sales.sales_order_item SET removed_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`
	type scene struct{ tenant, order, doc, bill uuid.UUID }
	delivered := func(s scene, q string, more ...stmt) []stmt {
		return append([]stmt{step(header, s.tenant, s.order), step(item, s.tenant, s.order, 1), step(item, s.tenant, s.order, 2), step(confirm, s.order),
			step(delivery, s.tenant, s.order, s.doc), step(deliveryItem, s.tenant, s.order, s.doc, q)}, more...)
	}
	change := func(s scene) stmt { return step(kept, s.tenant, s.order, 1) }
	rejects := func(s scene, quantity string, net int, rest string) stmt {
		return step(reject, s.order, quantity, net, rest, 1)
	}
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string // empty: allowed
	}{
		{"a rest rejected with the change kept", func(s scene) []stmt { return delivered(s, "2", change(s), rejects(s, "2", 67, "1")) }, ""},
		{"a rest rejected of an item partly billed", func(s scene) []stmt {
			return delivered(s, "2", step(billing, s.order, s.bill), step(billingItem, s.tenant, s.order, s.bill), change(s), rejects(s, "2", 67, "1"))
		}, ""},
		{"a rest rejected without a change kept", func(s scene) []stmt { return delivered(s, "2", rejects(s, "2", 67, "1")) },
			"a rest is rejected with the order's next change kept"},
		{"a rest rejected without a change kept, by the tables' owner", func(s scene) []stmt {
			return delivered(s, "2", owner, rejects(s, "2", 67, "1"))
		}, "a rest is rejected with the order's next change kept"},
		{"a rest rejected naming another change", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(reject, s.order, "2", 67, "1", 2))
		}, "a rest is rejected with the order's next change kept"},
		{"a quantity other than what is delivered", func(s scene) []stmt { return delivered(s, "2", change(s), rejects(s, "2.5", 67, "0.5")) },
			"a rejection keeps what is delivered"},
		{"a value other than the share delivered", func(s scene) []stmt { return delivered(s, "2", change(s), rejects(s, "2", 66, "1")) },
			"a rejection keeps what is delivered"},
		{"a rest other than what is open", func(s scene) []stmt { return delivered(s, "2", change(s), rejects(s, "2", 67, "2")) },
			"a rejection keeps what is delivered"},
		{"a price changed with the rejection", func(s scene) []stmt {
			return delivered(s, "2", change(s), rejects(s, "2", 67, "1"), step(`UPDATE sales.sales_order_item SET unit_price = 30 WHERE item_no = 1`))
		}, "its rest is rejected, so it changes no more"},
		{"a price changed in the rejection", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1,
				rejection_reason_code = 'PRICE', rejection_reason = 'Price too high', rejected_in_change = 1, unit_price = 30 WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "a rejection keeps what is delivered"},
		{"the rest of an item delivered in full", func(s scene) []stmt { return delivered(s, "3", change(s), rejects(s, "3", 100, "1")) },
			"a rejection keeps what is delivered"},
		{"the rest of an item in an outbound delivery", func(s scene) []stmt {
			return delivered(s, "2", owner, step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`),
				step(`UPDATE sales.sales_order_item SET in_delivery_quantity = 1 WHERE item_no = 1`),
				step(`ALTER TABLE sales.sales_order_item ENABLE TRIGGER USER`), change(s), rejects(s, "2", 67, "1"))
		}, "a rejection keeps what is delivered"},
		{"a rejected item changed again", func(s scene) []stmt {
			return delivered(s, "2", change(s), rejects(s, "2", 67, "1"), step(`UPDATE sales.sales_order_item SET rejected_quantity = 2 WHERE item_no = 1`))
		}, "its rest is rejected, so it changes no more"},
		{"a rejection cleared, by the tables' owner", func(s scene) []stmt {
			return delivered(s, "2", change(s), rejects(s, "2", 67, "1"), owner,
				step(`UPDATE sales.sales_order_item SET rejected_in_change = NULL, rejected_quantity = NULL, rejection_reason_code = NULL, rejection_reason = NULL WHERE item_no = 1`))
		}, "its rest is rejected, so it changes no more"},
		{"a rejection without its reason", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1,
				rejected_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection"},
		{"a rejection without its description", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1,
				rejection_reason_code = 'PRICE', rejected_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection"},
		{"a description of 81", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1,
				rejection_reason_code = 'PRICE', rejection_reason = repeat('d', 81), rejected_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection"},
		{"a reason in small letters", func(s scene) []stmt {
			return delivered(s, "2", change(s), step(`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 67, rejected_quantity = 1,
				rejection_reason_code = 'price', rejection_reason = 'Price too high', rejected_in_change = 1 WHERE sales_order_id = $1 AND item_no = 1`, s.order))
		}, "sales_order_item_rejection"},
		{"a removed item rejected", func(s scene) []stmt {
			return []stmt{step(header, s.tenant, s.order), step(item, s.tenant, s.order, 1), step(item, s.tenant, s.order, 2), step(confirm, s.order),
				change(s), step(remove, s.order), owner, step(`ALTER TABLE sales.sales_order_item DISABLE TRIGGER USER`), rejects(s, "2", 67, "1")}
		}, "sales_order_item_rejection"},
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

// TestSalesOrderItemRejectionRevert (T78f, migration 000541's down): the
// revert is refused, before it changes anything, while an item's rest is
// rejected, or a change kept a rejection.
func TestSalesOrderItemRejectionRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_order_item_rejection") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_order_item_rejection in db/migrations, want the one the test is about")
	}
	for name, c := range map[string]struct{ items, reject string }{
		"an item rejected": {`[]`,
			`UPDATE sales.sales_order_item SET quantity = 2, net_amount = 40, rejected_quantity = 3, rejection_reason_code = 'PRICE', rejection_reason = 'Price too high', rejected_in_change = 1
			WHERE sales_order_id = $1`},
		"a change kept with a rejection": {`[{"item_no": 1, "change": "rejected", "rejection_reason_code": "PRICE"}]`, `SELECT $1::uuid`},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			tenant, order, doc := id(), id(), id()
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()),
				step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency, payment_term_code,
					net_amount, status, created_by, updated_by)
					VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1)`, tenant, order),
				step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
					net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 5, 'EA', 20, 1, 100, gen_random_uuid())`, tenant, order),
				step(`UPDATE sales.sales_order SET status = 'confirmed', version = version + 1 WHERE id = $1`, order),
				step(`INSERT INTO sales.delivery (tenant_id, id, sales_order_id, delivery_no, delivery_date, created_by)
					VALUES ($1, $3, $2, 1, '2026-03-14', $1)`, tenant, order, doc),
				step(`INSERT INTO sales.delivery_item (tenant_id, delivery_id, sales_order_id, order_item_no, quantity) VALUES ($1, $3, $2, 1, 2)`, tenant, order, doc),
				step(`INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
					credit_block_before, credit_block_after, items, created_by) VALUES ($1, gen_random_uuid(), $2, 1, 4, 100, 40, 'none', 'none', $3, $1)`,
					tenant, order, c.items),
				step(c.reject, order)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would drop the rejections")
		})
	}
}
