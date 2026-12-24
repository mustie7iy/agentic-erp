package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// billingTaxDateRows are an order and a billing document of it dated
// 2026-03-15 with the tax date, supply date and warnings given, and a
// customer invoice dated 2026-03-15 with the tax date and source given.
type billingTaxDateRows struct{ tenant, company, customer, order, doc, inv uuid.UUID }

func (r billingTaxDateRows) document(taxDate, warnings string) []stmt {
	return []stmt{step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
			currency, payment_term_code, net_amount, status, created_by, updated_by)
			VALUES ($1, $2, 'SO1', $3, $4, '2026-03-01', 'EUR', 'NT30', 1000, 'draft', $1, $1)`, r.tenant, r.order, r.company, r.customer),
		step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
			net_amount, account_id) VALUES ($1, $2, 1, 'Installation', 1, 'EA', 1000, 1, 1000, gen_random_uuid())`, r.tenant, r.order),
		step(`UPDATE sales.sales_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`, r.order),
		step(`INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
			currency, net_amount, status, created_by, updated_by, tax_date, supply_date, tax_date_warnings)
			VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 1000, 'created', $1, $1, $6::date, '2026-03-01', $7::jsonb)`,
			r.tenant, r.doc, r.company, r.customer, r.order, taxDate, warnings)}
}

func (r billingTaxDateRows) invoice(taxDate, source any) []stmt {
	return []stmt{step(`INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
			currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, source_document_id, source_document_number, tax_date)
			VALUES ($1, $2, 'CI1', $3, $4, 'invoice', '2026-03-15', 'EUR', 1000, 50, 1050, 'draft', $1, $1, $5::uuid,
				CASE WHEN $5::uuid IS NULL THEN NULL ELSE 'BD1' END, $6::date)`, r.tenant, r.inv, r.company, r.customer, source, taxDate)}
}

// TestBillingTaxDateRules (V294, migrations 000653 and 000654; ADR-0067,
// As built V294): a billing document's tax date is never after its billing
// date and its warnings are a list; a customer invoice's tax date is never
// after its invoice date and only one entered from a source document has
// one; neither is changed by the application.
func TestBillingTaxDateRules(t *testing.T) {
	need(t)
	cases := []struct {
		name string
		run  func(r billingTaxDateRows) []stmt
		want string // empty: allowed
	}{
		{"a tax date before the billing date, warned of", func(r billingTaxDateRows) []stmt {
			return r.document("2026-03-01", `[{"code": "invoice_late"}]`)
		}, ""},
		{"a billing document as the previous version writes it", func(r billingTaxDateRows) []stmt {
			return append(r.document("2026-03-15", "[]")[:3], step(`INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id,
				customer_id, sales_order_id, billing_date, currency, net_amount, status, created_by, updated_by)
				VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 1000, 'created', $1, $1)`, r.tenant, r.doc, r.company, r.customer, r.order))
		}, ""},
		{"a tax date after the billing date", func(r billingTaxDateRows) []stmt { return r.document("2026-03-16", "[]") }, "billing_document_tax_date"},
		{"warnings that are no list", func(r billingTaxDateRows) []stmt {
			return r.document("2026-03-15", `{"code": "invoice_late"}`)
		}, "billing_document_tax_date_warnings"},
		{"a billing document's tax date changed by the application", func(r billingTaxDateRows) []stmt {
			return append(r.document("2026-03-15", "[]"), step(`UPDATE sales.billing_document SET tax_date = '2026-03-01' WHERE id = $1`, r.doc))
		}, "permission denied"},
		{"an invoice's tax date from its source document", func(r billingTaxDateRows) []stmt { return r.invoice("2026-03-01", r.doc) }, ""},
		{"an invoice without a tax date", func(r billingTaxDateRows) []stmt { return r.invoice(nil, nil) }, ""},
		{"an invoice's tax date after its invoice date", func(r billingTaxDateRows) []stmt {
			return r.invoice("2026-03-16", r.doc)
		}, "customer_invoice_tax_date"},
		{"an invoice's tax date without a source document", func(r billingTaxDateRows) []stmt {
			return r.invoice("2026-03-01", nil)
		}, "customer_invoice_tax_date"},
		{"an invoice's tax date changed by the application", func(r billingTaxDateRows) []stmt {
			return append(r.invoice("2026-03-01", r.doc), step(`UPDATE receivables.customer_invoice SET tax_date = '2026-03-02' WHERE id = $1`, r.inv))
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := billingTaxDateRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
			err := asApp(t, r.tenant, func(tx pgx.Tx) error { return all(tx, c.run(r)...) })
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

// TestBillingTaxDateDownRefused (V294, migration 000653): the down
// refuses, rather than drops, a tax date other than its document's date,
// which the previous version would read as the document's date, and a
// document whose invoice was warned late (06 §6.4), reading every
// tenant's rows.
func TestBillingTaxDateDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000653_billing_tax_date").Down
	for name, rows := range map[string]func(r billingTaxDateRows) []stmt{
		"a billing document's earlier tax date": func(r billingTaxDateRows) []stmt { return r.document("2026-03-01", "[]") },
		"a billing document warned of":          func(r billingTaxDateRows) []stmt { return r.document("2026-03-15", `[{"code": "invoice_late"}]`) },
		"a customer invoice's earlier tax date": func(r billingTaxDateRows) []stmt { return r.invoice("2026-03-01", r.doc) },
	} {
		t.Run(name, func(t *testing.T) {
			r := billingTaxDateRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
			downRefused(t, down, r.tenant, rows(r), "have a tax date other than their date")
		})
	}
}
