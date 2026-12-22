package db

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesPartialDeliveryRules (V260, migration 000600; ADR-0067, As
// built V260): a customer's sales data and a sales order each hold a
// partial delivery rule, allowed when none is written, and only one of
// the two; the application changes the sales data's rule, never an
// order's, which keeps the rule it was created with.
func TestSalesPartialDeliveryRules(t *testing.T) {
	need(t)
	const data = `INSERT INTO sales.customer_sales_data (tenant_id, id, legal_entity_id, customer_id, customer_number, created_by, updated_by, partial_delivery)
		VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), 'BP1', $1, $1, $3)`
	const order = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
		currency, payment_term_code, net_amount, status, created_by, updated_by, partial_delivery)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1, $3)`
	type scene struct{ tenant, row uuid.UUID }
	cases := []struct {
		name string
		run  func(s scene) []stmt
		want string
	}{
		{"sales data of each rule", func(s scene) []stmt {
			return []stmt{step(data, s.tenant, s.row, "allowed"), step(data, s.tenant, id(), "complete_item")}
		}, ""},
		{"sales data of another rule", func(s scene) []stmt { return []stmt{step(data, s.tenant, s.row, "B")} }, "customer_sales_data_partial_delivery_check"},
		{"sales data's rule changed", func(s scene) []stmt {
			return []stmt{step(data, s.tenant, s.row, "allowed"), step(`UPDATE sales.customer_sales_data SET partial_delivery = 'complete_item', version = version + 1 WHERE id = $1`, s.row)}
		}, ""},
		{"an order of another rule", func(s scene) []stmt { return []stmt{step(order, s.tenant, s.row, "complete_order")} }, "sales_order_partial_delivery_check"},
		{"an order's rule changed", func(s scene) []stmt {
			return []stmt{step(order, s.tenant, s.row, "complete_item"), step(`UPDATE sales.sales_order SET partial_delivery = 'allowed' WHERE id = $1`, s.row)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := scene{tenant: id(), row: id()}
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

// TestSalesPartialDeliveryRevert: the down migration of 000600 refuses
// to drop a rule other than allowed, of sales data or of an order.
func TestSalesPartialDeliveryRevert(t *testing.T) {
	need(t)
	down := ""
	for _, m := range Migrations() {
		if strings.HasSuffix(m.Name, "_sales_partial_delivery") {
			down = m.Down
		}
	}
	if down == "" {
		t.Fatal("got no migration named …_sales_partial_delivery in db/migrations, want the one the test is about")
	}
	for name, insert := range map[string]string{
		"sales data delivered whole": `INSERT INTO sales.customer_sales_data (tenant_id, id, legal_entity_id, customer_id, customer_number, created_by, updated_by,
			partial_delivery) VALUES ($1, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'BP1', $1, $1, 'complete_item')`,
		"an order delivered whole": `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
			currency, payment_term_code, net_amount, status, created_by, updated_by, partial_delivery)
			VALUES ($1, gen_random_uuid(), 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-12', 'EUR', 'NT30', 100, 'draft', $1, $1, 'complete_item')`,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			tenant := id()
			if err := all(tx, step(`SELECT set_config('app.tenant_id', $1, true)`, tenant.String()), step(insert, tenant)); err != nil {
				t.Fatal(err)
			}
			failsWith(t, exec(tx, down), "reverting would drop it")
		})
	}
}
