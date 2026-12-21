package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestSalesHeaderConditionsRules (V266, migration 000591; ADR-0067 §11,
// As built V266): a quotation's and a sales order's header conditions are
// a list, empty when none is given.
func TestSalesHeaderConditionsRules(t *testing.T) {
	need(t)
	const quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by, header_conditions)
		VALUES ($1, gen_random_uuid(), 'Q1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 100, 'open', $1, $1, $2::jsonb)`
	const order = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
		payment_term_code, net_amount, status, created_by, updated_by, header_conditions)
		VALUES ($1, gen_random_uuid(), 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', 'EUR', 'NT30', 100, 'draft', $1, $1, $2::jsonb)`
	const list = `[{"condition_type": "HA00", "name": "Order discount", "kind": "discount_percent", "percent": "2"}]`
	cases := []struct {
		name, statement, conditions string
		want                        string // empty: allowed
	}{
		{"a quotation's list", quotation, list, ""},
		{"a quotation's empty list", quotation, `[]`, ""},
		{"a quotation's object", quotation, `{"condition_type": "HA00"}`, "quotation_header_conditions_list"},
		{"a sales order's list", order, list, ""},
		{"a sales order's text", order, `"HA00"`, "sales_order_header_conditions_list"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant := id()
			err := asApp(t, tenant, func(tx pgx.Tx) error { return all(tx, step(c.statement, tenant, c.conditions)) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("none given", func(t *testing.T) {
		tenant := id()
		var got string
		err := asApp(t, tenant, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date,
				valid_until, currency, net_amount, status, created_by, updated_by)
				VALUES ($1, gen_random_uuid(), 'Q2', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 100, 'open', $1, $1)`,
				tenant); err != nil {
				return err
			}
			return tx.QueryRow(t.Context(), `SELECT header_conditions::text FROM sales.quotation WHERE document_number = 'Q2'`).Scan(&got)
		})
		if err != nil {
			t.Fatalf("got %v, want no error", err)
		}
		if got != "[]" {
			t.Errorf("header conditions: got %s, want []", got)
		}
	})
}

// TestSalesHeaderConditionsDown (V266, migration 000591's down; review
// round 4): the revert is refused, before it changes anything, while a
// quotation or a sales order holds header conditions, which would go
// with the columns.
func TestSalesHeaderConditionsDown(t *testing.T) {
	need(t)
	for name, insert := range map[string]string{
		"a quotation's": `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
			currency, net_amount, status, created_by, updated_by, header_conditions)
			VALUES ($1, gen_random_uuid(), 'Q1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 100, 'open', $1, $1,
			'[{"condition_type": "HA00", "kind": "discount_percent", "percent": "2"}]')`,
		"a sales order's": `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
			payment_term_code, net_amount, status, created_by, updated_by, header_conditions)
			VALUES ($1, gen_random_uuid(), 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', 'EUR', 'NT30', 100, 'draft', $1, $1,
			'[{"condition_type": "HA00", "kind": "discount_percent", "percent": "2"}]')`,
	} {
		t.Run(name, func(t *testing.T) {
			tenant := id()
			downRefused(t, migrationNamed(t, "000591_sales_header_conditions").Down, tenant, []stmt{step(insert, tenant)}, "header_conditions_kept")
		})
	}
}
