package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestSalesPricingDateRules (V275, migration 000592; ADR-0067, As built
// V275): a quotation's and a sales order's pricing date is never before
// the document's own date, and changes only with a kept revision of the
// quotation or a kept change of the order, not with an update the
// documents' own rules allow otherwise (an acceptance, a confirmation),
// the rule holding for the tables' owner too.
func TestSalesPricingDateRules(t *testing.T) {
	need(t)
	const quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by, pricing_date)
		VALUES ($1, $2, 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 300, 'open', $1, $1, $3::date)`
	const revision = `INSERT INTO sales.quotation_revision (tenant_id, id, quotation_id, revision, quotation_version, net_amount_before,
		net_amount_after, valid_until_before, valid_until_after, items, created_by, created_by_name)
		VALUES ($1, gen_random_uuid(), $2, 2, 2, 300, 300, '2026-04-10', '2026-04-10', '[]', $1, 'Sally Sales')`
	const revised = `UPDATE sales.quotation SET pricing_date = '2026-03-20', revision = $2, version = version + 1 WHERE id = $1`
	const order = `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
		payment_term_code, net_amount, status, created_by, updated_by, pricing_date)
		VALUES ($1, $2, 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', 'EUR', 'NT30', 100, 'draft', $1, $1, $3::date)`
	const change = `INSERT INTO sales.sales_order_change (tenant_id, id, sales_order_id, change_no, order_version, net_amount_before, net_amount_after,
		credit_block_before, credit_block_after, items, created_by) VALUES ($1, gen_random_uuid(), $2, 1, 2, 100, 100, 'none', 'none', '[]', $1)`
	const changed = `UPDATE sales.sales_order SET pricing_date = '2026-03-20', changes = $2, version = version + 1 WHERE id = $1`
	const accepted = `UPDATE sales.quotation SET status = 'accepted', pricing_date = '2026-03-20', version = version + 1 WHERE id = $1`
	const confirmed = `UPDATE sales.sales_order SET status = 'confirmed', pricing_date = '2026-03-20', version = version + 1 WHERE id = $1`
	owner := step(`SET LOCAL ROLE erp_owner`)
	cases := []struct {
		name string
		run  func(tenant, doc uuid.UUID) []stmt
		want string // empty: allowed
	}{
		{"a quotation repriced with its revision kept", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(quotation, tenant, doc, nil), step(revision, tenant, doc), step(revised, doc, 2)}
		}, ""},
		{"a quotation's pricing date moved as it is accepted", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(quotation, tenant, doc, nil), step(accepted, doc)}
		}, "the pricing date changes with a kept revision"},
		{"a quotation's pricing date moved as it is accepted, by the tables' owner", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(quotation, tenant, doc, nil), owner, step(accepted, doc)}
		}, "the pricing date changes with a kept revision"},
		{"a quotation priced before its date", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(quotation, tenant, doc, "2026-03-09")}
		}, "quotation_pricing_date_check"},
		{"an order repriced with its change kept", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(order, tenant, doc, nil), step(change, tenant, doc), step(changed, doc, 1)}
		}, ""},
		{"an order's pricing date moved as it is confirmed", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(order, tenant, doc, nil), step(confirmed, doc)}
		}, "the pricing date changes with a kept change"},
		{"an order's pricing date moved as it is confirmed, by the tables' owner", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(order, tenant, doc, nil), owner, step(confirmed, doc)}
		}, "the pricing date changes with a kept change"},
		{"an order priced before its date", func(tenant, doc uuid.UUID) []stmt {
			return []stmt{step(order, tenant, doc, "2026-03-09")}
		}, "sales_order_pricing_date_check"},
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

// TestSalesPricingDateDown (V275, migration 000592's down; review:batch-
// pricing): the revert is refused, before it changes anything, while a
// quotation or a sales order keeps a pricing date, which would go with
// the columns.
func TestSalesPricingDateDown(t *testing.T) {
	need(t)
	cases := []struct{ name, insert string }{
		{"a quotation's", `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
			currency, net_amount, status, created_by, updated_by, pricing_date)
			VALUES ($1, gen_random_uuid(), 'QT1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'EUR', 300, 'open', $1, $1,
			'2026-03-20')`},
		{"a sales order's", `INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date, currency,
			payment_term_code, net_amount, status, created_by, updated_by, pricing_date)
			VALUES ($1, gen_random_uuid(), 'SO1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', 'EUR', 'NT30', 100, 'draft', $1, $1,
			'2026-03-20')`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tenant := id()
			downRefused(t, migrationNamed(t, "000592_sales_pricing_date").Down, tenant, []stmt{step(c.insert, tenant)}, "pricing_dates_kept")
		})
	}
}
