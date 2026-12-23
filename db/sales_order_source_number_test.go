package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// soWithSource writes a draft sales order of company $3 that had number
// $4 in SAP (null: an order created here).
const soWithSource = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
	payment_term_code, net_amount, status, created_by, updated_by, source_document_number)
	VALUES ($1, $2, 'SO' || left(gen_random_uuid()::text, 8), $3, gen_random_uuid(), '2026-03-10', 'EUR', 'NT30', 100, 'draft', $1, $1, $4)`

// TestSalesOrderSourceNumberRules (V258, migration 000659; ADR-0067 As
// built V258): the number an order had in SAP is not white space and at
// most 35 characters, names one order of a company (another company's
// order, or an order created here, does not compete), and is never
// changed: the application role is not granted the column.
func TestSalesOrderSourceNumberRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(tenant, le uuid.UUID) []stmt
		want string // empty: allowed
	}{
		{"an order taken over and two created here", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, "12345"), step(soWithSource, tenant, id(), le, nil),
				step(soWithSource, tenant, id(), le, nil)}
		}, ""},
		{"one SAP number in two companies", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, "12345"), step(soWithSource, tenant, id(), id(), "12345")}
		}, ""},
		{"one SAP number twice in a company", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, "12345"), step(soWithSource, tenant, id(), le, "12345")}
		}, "sales_order_one_per_source_document"},
		{"a number of white space", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, " ")}
		}, "sales_order_source_document_number_check"},
		{"a number of 35 characters", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, strings.Repeat("9", 35))}
		}, ""},
		{"a number of 36 characters", func(tenant, le uuid.UUID) []stmt {
			return []stmt{step(soWithSource, tenant, id(), le, strings.Repeat("9", 36))}
		}, "sales_order_source_document_number_check"},
		{"the number changed", func(tenant, le uuid.UUID) []stmt {
			doc := id()
			return []stmt{step(soWithSource, tenant, doc, le, "12345"),
				step(`UPDATE sales.sales_order SET source_document_number = '54321' WHERE id = $1`, doc)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant := id()
			err := asApp(t, tenant, func(tx pgx.Tx) error { return all(tx, c.run(tenant, id())...) })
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

// TestSalesOrderSourceNumberDown (V258, migration 000659's down): the
// revert is refused, before it changes anything, while an order keeps
// the number it had in SAP, which would go with the column.
func TestSalesOrderSourceNumberDown(t *testing.T) {
	need(t)
	tenant := id()
	downRefused(t, migrationNamed(t, "000659_sales_order_source_number").Down, tenant,
		[]stmt{step(soWithSource, tenant, id(), id(), "12345")}, "sales_order_source_numbers_kept")
}
