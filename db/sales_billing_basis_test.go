package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestBillingBasisRules (V287, migrations 000599 and 000600; ADR-0067,
// As built V287): a quotation or sales order item is billed by delivery,
// the default, or as ordered, and by nothing else; an item billed as
// ordered may have more billed than is delivered, never more than is
// ordered, while one billed by delivery keeps 000291's rule; the billing
// basis is fixed for the application; an order with something billed is
// not cancelled, delivered or not.
func TestBillingBasisRules(t *testing.T) {
	need(t)
	const quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'QT1', $3, $4, '2026-03-10', '2026-04-10', 'EUR', 1000, 'open', $1, $1)`
	const quoted = `INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, billing_basis) VALUES ($1, $2, 1, 'Installation', 3, 'H', 1000, 3, 1000, gen_random_uuid(), $3)`
	const header = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'SO1', $3, $4, '2026-03-12', 'EUR', 'NT30', 2000, 'draft', $1, $1)`
	const item = `INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, billing_basis) VALUES ($1, $2, $3, 'Installation', 3, 'H', 1000, 3, 1000, gen_random_uuid(), $4)`
	const confirm = `UPDATE sales.sales_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`
	const document = `INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
		currency, net_amount, status, created_by, updated_by) VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 1000, 'created', $1, $1)`
	const line = `INSERT INTO sales.billing_document_item (tenant_id, billing_document_id, item_no, sales_order_id, order_item_no, quantity, net_amount)
		VALUES ($1, $2, 1, $3, $4, $5, $6)`
	const cancel = `UPDATE sales.sales_order SET status = 'cancelled', cancellation_reason = 'Not wanted', cancelled_at = now(),
		cancelled_by = tenant_id, cancelled_by_name = 'Sally', version = version + 1 WHERE id = $1`
	type scene struct{ tenant, company, customer, order, doc uuid.UUID }
	// ordered is a confirmed order of item 1, billed by delivery, and item 2, billed as ordered: each 3 H worth 10.00, nothing delivered.
	ordered := func(s scene) []stmt {
		return []stmt{step(header, s.tenant, s.order, s.company, s.customer), step(item, s.tenant, s.order, 1, "delivery"),
			step(item, s.tenant, s.order, 2, "order"), step(confirm, s.order), step(document, s.tenant, s.doc, s.company, s.customer, s.order)}
	}
	billing := func(s scene, no int, quantity string, amount int64) []stmt {
		return append(ordered(s), step(line, s.tenant, s.doc, s.order, no, quantity, amount))
	}
	cases := []struct {
		name string
		run  func(tx pgx.Tx, s scene) error
		want string // empty: allowed
	}{
		{"a quotation item billed as ordered", func(tx pgx.Tx, s scene) error {
			return all(tx, step(quotation, s.tenant, s.doc, s.company, s.customer), step(quoted, s.tenant, s.doc, "order"))
		}, ""},
		{"a quotation item billed by another basis", func(tx pgx.Tx, s scene) error {
			return all(tx, step(quotation, s.tenant, s.doc, s.company, s.customer), step(quoted, s.tenant, s.doc, "milestone"))
		}, "quotation_item_billing_basis"},
		{"an order item billed by another basis", func(tx pgx.Tx, s scene) error {
			return all(tx, step(header, s.tenant, s.order, s.company, s.customer), step(item, s.tenant, s.order, 1, "milestone"))
		}, "sales_order_item_billing_basis"},
		{"an item billed as ordered billed in full with nothing delivered", func(tx pgx.Tx, s scene) error {
			return all(tx, billing(s, 2, "3", 1000)...)
		}, ""},
		{"an item billed as ordered billed beyond what is ordered", func(tx pgx.Tx, s scene) error {
			return all(tx, billing(s, 2, "3.000001", 1000)...)
		}, "sales_order_item_quantities"},
		{"an item billed by delivery billed with nothing delivered", func(tx pgx.Tx, s scene) error {
			return all(tx, billing(s, 1, "1", 333)...)
		}, "sales_order_item_quantities"},
		{"the billing basis changed by the application", func(tx pgx.Tx, s scene) error {
			return all(tx, append(ordered(s), step(`UPDATE sales.sales_order_item SET billing_basis = 'order' WHERE item_no = 1`))...)
		}, "permission denied"},
		{"a quotation item's billing basis changed by the application", func(tx pgx.Tx, s scene) error {
			return all(tx, step(quotation, s.tenant, s.doc, s.company, s.customer), step(quoted, s.tenant, s.doc, "delivery"),
				step(`UPDATE sales.quotation_item SET billing_basis = 'order'`))
		}, "permission denied"},
		{"an order cancelled with nothing billed", func(tx pgx.Tx, s scene) error {
			return all(tx, append(ordered(s), step(cancel, s.order))...)
		}, ""},
		{"an order cancelled with an item billed as ordered billed", func(tx pgx.Tx, s scene) error {
			return all(tx, append(billing(s, 2, "1", 333), step(cancel, s.order))...)
		}, "something of it is billed, so it is not cancelled"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), company: id(), customer: id(), order: id(), doc: id()}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return c.run(tx, s) })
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

// TestBillingBasisDefault (V287, migration 000599): an item written
// without a billing basis, as every item before it was, is billed by
// delivery.
func TestBillingBasisDefault(t *testing.T) {
	need(t)
	tenant, order := id(), id()
	var got string
	err := asApp(t, tenant, func(tx pgx.Tx) error {
		if err := all(tx, step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
				currency, payment_term_code, net_amount, status, created_by, updated_by)
				VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 1000, 'draft', $1, $1)`, tenant, order),
			step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
				net_amount, account_id) VALUES ($1, $2, 1, 'Bracket', 1, 'EA', 1000, 1, 1000, gen_random_uuid())`, tenant, order)); err != nil {
			return err
		}
		return tx.QueryRow(context.Background(), `SELECT billing_basis FROM sales.sales_order_item WHERE sales_order_id = $1`, order).Scan(&got)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "delivery" {
		t.Errorf("the billing basis written by default: got %s, want delivery", got)
	}
}

// TestBillingBasisDownRefused (V287, migration 000599): the down refuses,
// rather than drops, an item billed as ordered, which the previous version
// would read as billed by delivery with more billed than delivered (06
// §6.4), reading every tenant's rows.
func TestBillingBasisDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000599_sales_billing_basis").Down
	for name, table := range map[string]string{"a quotation's item": "quotation", "an order's item": "sales_order"} {
		t.Run(name, func(t *testing.T) {
			tenant, doc := id(), id()
			rows := []stmt{step(`INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
					currency, net_amount, status, created_by, updated_by)
					VALUES ($1, $2, 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 1000, 'open', $1, $1)`, tenant, doc),
				step(`INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
					net_amount, account_id, billing_basis) VALUES ($1, $2, 1, 'Installation', 1, 'H', 1000, 1, 1000, gen_random_uuid(), 'order')`, tenant, doc)}
			if table == "sales_order" {
				rows = []stmt{step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
						currency, payment_term_code, net_amount, status, created_by, updated_by)
						VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 1000, 'draft', $1, $1)`, tenant, doc),
					step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
						net_amount, account_id, billing_basis) VALUES ($1, $2, 1, 'Installation', 1, 'H', 1000, 1, 1000, gen_random_uuid(), 'order')`, tenant, doc)}
			}
			downRefused(t, down, tenant, rows, "quotation or sales order items are billed as ordered")
		})
	}
}
