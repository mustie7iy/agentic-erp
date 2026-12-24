package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// billingPartyRows are a confirmed order of the customer with the parties
// given (nil for none stored, as before V251) and its billing document
// with the bill-to party and payer given (nil for none, as the previous
// version writes one).
type billingPartyRows struct{ tenant, company, customer, order, doc, inv uuid.UUID }

func (r billingPartyRows) ordered(billTo, payer *uuid.UUID) []stmt {
	return []stmt{step(`INSERT INTO sales.sales_order (tenant_id, id, document_number, legal_entity_id, customer_id, order_date,
			currency, payment_term_code, net_amount, status, created_by, updated_by, ship_to_id, bill_to_id, payer_id)
			VALUES ($1, $2, 'SO1', $3, $4, '2026-03-01', 'EUR', 'NT30', 1000, 'draft', $1, $1,
				CASE WHEN $6::uuid IS NULL THEN NULL ELSE $4::uuid END, $5, $6)`, r.tenant, r.order, r.company, r.customer, billTo, payer),
		step(`INSERT INTO sales.sales_order_item (tenant_id, sales_order_id, item_no, description, quantity, uom_code, unit_price, price_unit,
			net_amount, account_id) VALUES ($1, $2, 1, 'Installation', 1, 'EA', 1000, 1, 1000, gen_random_uuid())`, r.tenant, r.order),
		step(`UPDATE sales.sales_order SET status = 'confirmed', version = version + 1, updated_by = tenant_id WHERE id = $1`, r.order)}
}

func (r billingPartyRows) document(billTo, payer *uuid.UUID) stmt {
	return step(`INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id, sales_order_id, billing_date,
			currency, net_amount, status, created_by, updated_by, bill_to_id, payer_id)
			VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 1000, 'created', $1, $1, $6, $7)`,
		r.tenant, r.doc, r.company, r.customer, r.order, billTo, payer)
}

func (r billingPartyRows) invoice(customer uuid.UUID, soldTo, source any) stmt {
	return step(`INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
			currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by, source_document_id, source_document_number, sold_to_id)
			VALUES ($1, $2, 'CI1', $3, $4, 'invoice', '2026-03-15', 'EUR', 1000, 50, 1050, 'draft', $1, $1, $5::uuid,
				CASE WHEN $5::uuid IS NULL THEN NULL ELSE 'BD1' END, $6::uuid)`, r.tenant, r.inv, r.company, customer, source, soldTo)
}

// TestBillingPartyRules (V251 billing, migrations 000682 and 000683;
// ADR-0067 As built V251 billing): a billing document stores its order's
// bill-to party and payer, the customer for an order without parties, or
// neither; never one alone, never another; and never changes them. A
// customer invoice names a sold-to party only when entered from a source
// document and another than its customer, and never changes it.
func TestBillingPartyRules(t *testing.T) {
	need(t)
	billTo, payer, other := id(), id(), id()
	cases := []struct {
		name string
		run  func(r billingPartyRows) []stmt
		want string // empty: allowed
	}{
		{"the order's parties", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&billTo, &payer))
		}, ""},
		{"the customer, of an order without parties", func(r billingPartyRows) []stmt {
			return append(r.ordered(nil, nil), r.document(&r.customer, &r.customer))
		}, ""},
		{"none, as the previous version writes it", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(nil, nil))
		}, ""},
		{"a payer alone", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(nil, &payer))
		}, "billing_document_parties"},
		{"a bill-to party alone", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&billTo, nil))
		}, "billing_document_parties"},
		{"another payer than the order's", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&billTo, &other))
		}, "bill-to party and payer are not its sales order's"},
		{"another bill-to party than the order's", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&other, &payer))
		}, "bill-to party and payer are not its sales order's"},
		{"the customer, of an order naming another payer", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&r.customer, &r.customer))
		}, "bill-to party and payer are not its sales order's"},
		{"a payer changed", func(r billingPartyRows) []stmt {
			return append(r.ordered(&billTo, &payer), r.document(&billTo, &payer),
				step(`UPDATE sales.billing_document SET payer_id = $1 WHERE id = $2`, other, r.doc))
		}, "permission denied"},
		{"an invoice to the payer, sold to the customer", func(r billingPartyRows) []stmt {
			return []stmt{r.invoice(payer, r.customer, r.doc)}
		}, ""},
		{"a sold-to party that is the invoice's customer", func(r billingPartyRows) []stmt {
			return []stmt{r.invoice(payer, payer, r.doc)}
		}, "customer_invoice_sold_to"},
		{"a sold-to party without a source document", func(r billingPartyRows) []stmt {
			return []stmt{r.invoice(payer, r.customer, nil)}
		}, "customer_invoice_sold_to"},
		{"a sold-to party changed", func(r billingPartyRows) []stmt {
			return []stmt{r.invoice(payer, r.customer, r.doc), step(`UPDATE receivables.customer_invoice SET sold_to_id = $1 WHERE id = $2`, other, r.inv)}
		}, "permission denied"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := billingPartyRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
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

// TestBillingPartiesOfOrderAsOwner (000682): the trigger holds a billing
// document's parties to its order's for the tables' owner too.
func TestBillingPartiesOfOrderAsOwner(t *testing.T) {
	need(t)
	r := billingPartyRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
	billTo, payer := id(), id()
	err := asApp(t, r.tenant, asOwner(func(tx pgx.Tx) error {
		return all(tx, append(r.ordered(&billTo, &payer), r.document(&billTo, &r.customer))...)
	}))
	failsWith(t, err, "bill-to party and payer are not its sales order's")
}

// TestBillingPartiesBackfilled (000682): a billing document stored before
// the migration is billed as its order says when it is not yet posted,
// and keeps the customer it was addressed and posted to once posted or
// cancelled; an order without parties gives its customer. The backfill
// moves no document's updated_at.
func TestBillingPartiesBackfilled(t *testing.T) {
	conn := emptyDatabase(t)
	migrateBefore(t, conn, "000682_billing_parties")
	billTo, payer := id(), id()
	scenes := []struct {
		name          string
		parties       bool // the order names billTo and payer
		status        string
		billTo, payer *uuid.UUID // want; nil: the customer
	}{
		{"created, of an order with parties", true, "created", &billTo, &payer},
		{"posted, of an order with parties", true, "posted", nil, nil},
		{"cancelled, of an order with parties", true, "cancelled", nil, nil},
		{"created, of an order without parties", false, "created", nil, nil},
	}
	rows := make([]billingPartyRows, len(scenes))
	for i, s := range scenes {
		r := billingPartyRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id()}
		rows[i] = r
		inTenant(t, conn, r.tenant, func(tx pgx.Tx) error {
			order := r.ordered(nil, nil)
			if s.parties {
				order = r.ordered(&billTo, &payer)
			}
			return all(tx, append(order, step(`INSERT INTO sales.billing_document (tenant_id, id, document_number, legal_entity_id, customer_id,
				sales_order_id, billing_date, currency, net_amount, status, created_by, updated_by, updated_at)
				VALUES ($1, $2, 'BD1', $3, $4, $5, '2026-03-15', 'EUR', 1000, 'created', $1, $1, '2026-03-15T10:00:00Z')`,
				r.tenant, r.doc, r.company, r.customer, r.order),
				// The status as posting or cancelling left it, set past the triggers that would move updated_at and ask for the cancellation's row.
				step(`ALTER TABLE sales.billing_document DISABLE TRIGGER USER`),
				step(`UPDATE sales.billing_document SET status = $2, customer_invoice_id = CASE WHEN $2 = 'created' THEN NULL ELSE gen_random_uuid() END,
					customer_invoice_number = CASE WHEN $2 = 'created' THEN NULL ELSE 'CI1' END,
					posting_date = CASE WHEN $2 = 'created' THEN NULL ELSE '2026-03-15'::date END,
					journal_entry_id = CASE WHEN $2 = 'created' THEN NULL ELSE gen_random_uuid() END,
					journal_entry_year = CASE WHEN $2 = 'created' THEN NULL ELSE 2026 END WHERE id = $1`, r.doc, s.status),
				step(`ALTER TABLE sales.billing_document ENABLE TRIGGER USER`))...)
		})
	}
	if _, err := Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	for i, s := range scenes {
		t.Run(s.name, func(t *testing.T) {
			r := rows[i]
			var gotBillTo, gotPayer uuid.UUID
			var touched bool
			inTenant(t, conn, r.tenant, func(tx pgx.Tx) error {
				return tx.QueryRow(context.Background(), `SELECT bill_to_id, payer_id, updated_at <> '2026-03-15T10:00:00Z'
					FROM sales.billing_document WHERE id = $1`, r.doc).Scan(&gotBillTo, &gotPayer, &touched)
			})
			wantBillTo, wantPayer := r.customer, r.customer
			if s.billTo != nil {
				wantBillTo, wantPayer = *s.billTo, *s.payer
			}
			if gotBillTo != wantBillTo {
				t.Errorf("bill-to party: got %s, want %s", gotBillTo, wantBillTo)
			}
			if gotPayer != wantPayer {
				t.Errorf("payer: got %s, want %s", gotPayer, wantPayer)
			}
			if touched {
				t.Errorf("updated_at: got it moved by the backfill, want it as it was")
			}
		})
	}
}

// TestBillingPartiesDownRefused (000682): the down refuses, rather than
// drops, a billing document's party other than its customer and a
// customer invoice's sold-to party, which the previous version cannot
// hold (06 §6.4).
func TestBillingPartiesDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000682_billing_parties").Down
	const refused = "billing documents name a bill-to party or payer other than their customer"
	t.Run("a payer other than the customer", func(t *testing.T) {
		r := billingPartyRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
		billTo, payer := id(), id()
		downRefused(t, down, r.tenant, append(r.ordered(&billTo, &payer), r.document(&billTo, &payer)), refused)
	})
	t.Run("a sold-to party", func(t *testing.T) {
		r := billingPartyRows{tenant: id(), company: id(), customer: id(), order: id(), doc: id(), inv: id()}
		downRefused(t, down, r.tenant, []stmt{r.invoice(id(), r.customer, r.doc)}, refused)
	})
}
