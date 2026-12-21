package db

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// The rows of every table and column batch 141's migrations added, of one
// tenant: a profitability segment with its further characteristics and a
// journal line carrying it (000599, 000605), its balance (000604), a
// movement and a delivery item with an item key (000602), a cancelled
// draft customer invoice with an item key and a removed item (000601,
// 000617), a price batch and its record of a fixed amount (000609,
// 000614), a quotation with header conditions, a pricing date and a
// converted item (000610, 000611, 000613), and a reversed recognition run
// with its posting's reversal (000619).
const (
	erase141Quotation = `INSERT INTO sales.quotation (tenant_id, id, document_number, legal_entity_id, customer_id, quotation_date, valid_until,
		currency, net_amount, status, created_by, updated_by, header_conditions, pricing_date)
		VALUES ($1, $2, 'Q1', gen_random_uuid(), gen_random_uuid(), '2026-03-10', '2026-04-10', 'CHF', 3120, 'open', $1, $1,
		'[{"condition_type": "HA00", "kind": "discount_percent", "percent": "2", "total": 0}]', '2026-03-12')`
	erase141QuotationItem = `INSERT INTO sales.quotation_item (tenant_id, quotation_id, item_no, description, quantity, uom_code, unit_price, price_unit,
		net_amount, account_id, price_source, price_conversion) VALUES ($1, $2, 1, 'Valve', 10, 'EA', 312, 1, 3120, gen_random_uuid(), 'price_list', $3::jsonb)`
	erase141Invoice = `INSERT INTO receivables.customer_invoice (tenant_id, id, document_number, legal_entity_id, customer_id, kind, invoice_date,
		currency, net_amount, tax_amount, gross_amount, status, created_by, updated_by)
		VALUES ($1, $2, 'CI1', gen_random_uuid(), gen_random_uuid(), 'invoice', '2026-03-10', 'EUR', 100, 0, 100, 'draft', $1, $1)`
	erase141InvoiceItem = `INSERT INTO receivables.customer_invoice_item (tenant_id, customer_invoice_id, item_no, account_id, net_amount, tax_amount, item_key)
		VALUES ($1, $2, $3, gen_random_uuid(), 100, 0, 'BRACKET-M8')`
	erase141Batch = `INSERT INTO sales.price_batch (tenant_id, id, legal_entity_id, origin, reason, records, created_by)
		VALUES ($1, $2, gen_random_uuid(), 'upload', 'Price list 2027', 1, $1)`
	erase141Fee = `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, condition_type, currency, amount, valid_from, created_by, batch_id)
		VALUES ($1, gen_random_uuid(), gen_random_uuid(), 'BRACKET-M8', 'ZFEE', 'EUR', 250, '2026-03-10', $1, $2)`
	erase141Run = `INSERT INTO revenue.recognition_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date, currency, contract_count,
		posting_count, recognized_amount, billed_amount, contract_asset_amount, contract_liability_amount, revenue_amount, created_by, reads_in_force)
		VALUES ($1, $2, gen_random_uuid(), 2026, 2, '2026-02-28', 'EUR', 1, 1, 0, 0, 0, 0, 0, $1, true)`
	erase141Contract = `INSERT INTO revenue.contract (tenant_id, id, legal_entity_id, customer_id, sales_order_id, sales_order_number, currency,
		transaction_price, status, created_by, updated_by) VALUES ($1, $2, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 'SO1', 'EUR', 100, 'draft', $1, $1)`
	erase141Posting = `INSERT INTO revenue.recognition_posting (tenant_id, run_id, contract_id, id, recognized_amount, billed_amount, revenue_amount,
		journal_entry_id, journal_entry_year, document_number) VALUES ($1, $2, $3, gen_random_uuid(), 0, 0, 0, gen_random_uuid(), 2026, '100001')`
	erase141Reversal = `INSERT INTO revenue.recognition_posting_reversal (tenant_id, run_id, contract_id, journal_entry_id, journal_entry_year, document_number)
		VALUES ($1, $2, $3, gen_random_uuid(), 2026, '100002')`
	erase141Reverse = `UPDATE revenue.recognition_run SET reversed_at = now(), reversed_by = $1, reversal_reason = 'Wrong period.', version = 2
		WHERE tenant_id = $1 AND id = $2`
)

// TestBatch141Erasure (batch 141's cross check): platform.erase_tenant
// erases a tenant holding a row of every table and column batch 141's
// migrations added, through their insert-only and draft-only triggers
// (a customer invoice's items are deleted only by the erasure, 000617)
// and their foreign keys (journal lines and balances to segments, records
// to their batch, a posting's reversal to its run). Nothing of the tenant
// is left in those tables.
func TestBatch141Erasure(t *testing.T) {
	need(t)
	f := newFixture(t)
	c := centerFixture{fixture: f}
	segment, invoice, quotation, batch, run, contract := id(), id(), id(), id(), id(), id()
	moved := inventoryScene{tenant: f.tenant, company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
	shipped := shippingScene{tenant: f.tenant, company: id(), delivery: id()}
	key, reason := "BRACKET-M8", "Entered twice."
	var je uuid.UUID
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		var err error
		if err = exec(tx, furtherSegmentSQL, f.tenant, segment, id(), key, "DE-BY", id(), "PUMPS"); err == nil {
			je, err = f.segmentEntry(tx, &segment)
		}
		return err
	})
	c.enqueue(t, je)
	c.projectAll(t)
	mustApp(t, f.tenant, asOwner(func(tx pgx.Tx) error {
		return all(tx, moved.valuation(), moved.document(moved.doc, "MD1", "561", nil), moved.stockRow(), moved.segmentMovement(&f.supplier, &key),
			shipped.header("OD1", "created"), step(`INSERT INTO shipping.outbound_delivery_item (tenant_id, outbound_delivery_id, item_no,
				order_item_no, material_id, description, quantity, uom_code, item_key) VALUES ($1, $2, 1, 1, gen_random_uuid(), 'Bracket', 5, 'BOX', $3)`,
				f.tenant, shipped.delivery, key),
			step(erase141Invoice, f.tenant, invoice), step(erase141InvoiceItem, f.tenant, invoice, 1), step(erase141InvoiceItem, f.tenant, invoice, 2),
			step(`UPDATE receivables.customer_invoice_item SET is_removed = true WHERE customer_invoice_id = $1 AND item_no = 2`, invoice),
			step(`UPDATE receivables.customer_invoice SET status = 'cancelled', cancellation_reason = $2, version = version + 1 WHERE id = $1`, invoice, &reason),
			step(erase141Batch, f.tenant, batch), step(erase141Fee, f.tenant, batch),
			step(erase141Quotation, f.tenant, quotation), step(erase141QuotationItem, f.tenant, quotation, conversionJSON),
			step(erase141Run, f.tenant, run), step(erase141Contract, f.tenant, contract), step(erase141Posting, f.tenant, run, contract),
			step(erase141Reversal, f.tenant, run, contract), step(erase141Reverse, f.tenant, run))
	}))
	var erased map[string]any
	if err := testDB.QueryRow(context.Background(), `SELECT platform.erase_tenant($1)`, f.tenant).Scan(&erased); err != nil {
		t.Fatalf("erase: got %v, want the tenant erased", err)
	}
	for table, left := range map[string]string{
		"ledger.profitability_segment":         `SELECT count(*) FROM ledger.profitability_segment WHERE tenant_id = $1 AND region IS NOT NULL`,
		"ledger.journal_line":                  `SELECT count(*) FROM ledger.journal_line WHERE tenant_id = $1 AND profitability_segment_id IS NOT NULL`,
		"ledger.profitability_segment_balance": `SELECT count(*) FROM ledger.profitability_segment_balance WHERE tenant_id = $1`,
		"inventory.movement":                   `SELECT count(*) FROM inventory.movement WHERE tenant_id = $1 AND item_key IS NOT NULL`,
		"shipping.outbound_delivery_item":      `SELECT count(*) FROM shipping.outbound_delivery_item WHERE tenant_id = $1 AND item_key IS NOT NULL`,
		"receivables.customer_invoice":         `SELECT count(*) FROM receivables.customer_invoice WHERE tenant_id = $1 AND status = 'cancelled'`,
		"receivables.customer_invoice_item":    `SELECT count(*) FROM receivables.customer_invoice_item WHERE tenant_id = $1 AND (is_removed OR item_key IS NOT NULL)`,
		"sales.price_batch":                    `SELECT count(*) FROM sales.price_batch WHERE tenant_id = $1`,
		"sales.price":                          `SELECT count(*) FROM sales.price WHERE tenant_id = $1 AND batch_id IS NOT NULL AND amount IS NOT NULL`,
		"sales.quotation":                      `SELECT count(*) FROM sales.quotation WHERE tenant_id = $1 AND pricing_date IS NOT NULL AND header_conditions <> '[]'`,
		"sales.quotation_item":                 `SELECT count(*) FROM sales.quotation_item WHERE tenant_id = $1 AND price_conversion IS NOT NULL`,
		"revenue.recognition_run":              `SELECT count(*) FROM revenue.recognition_run WHERE tenant_id = $1 AND reversed_at IS NOT NULL`,
		"revenue.recognition_posting_reversal": `SELECT count(*) FROM revenue.recognition_posting_reversal WHERE tenant_id = $1`,
	} {
		t.Run(table, func(t *testing.T) {
			if n, _ := erased[table].(float64); n < 1 {
				t.Errorf("rows erased: got %v, want at least 1 (counts %v)", erased[table], erased)
			}
			var n int
			if err := testDB.QueryRow(context.Background(), left, f.tenant).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("the batch's rows left: got %d, want 0", n)
			}
		})
	}
}

// TestCustomerInvoiceItemErasedOnlyByItsTenants (000617): a customer
// invoice item is deleted only while app.erasing names its own tenant;
// the erasure of another tenant, or none, still refuses it.
func TestCustomerInvoiceItemErasedOnlyByItsTenants(t *testing.T) {
	need(t)
	for name, c := range map[string]struct {
		erasing func(tenant uuid.UUID) string
		want    string
	}{
		"its own tenant's erasure": {func(tenant uuid.UUID) string { return tenant.String() }, ""},
		"another tenant's erasure": {func(uuid.UUID) string { return id().String() }, "no item is deleted"},
		"no erasure":               {func(uuid.UUID) string { return "" }, "no item is deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			tenant, invoice := id(), id()
			err := asApp(t, tenant, asOwner(func(tx pgx.Tx) error {
				return all(tx, step(erase141Invoice, tenant, invoice), step(erase141InvoiceItem, tenant, invoice, 1),
					step(`SELECT set_config('app.erasing', $1, true)`, c.erasing(tenant)),
					step(`DELETE FROM receivables.customer_invoice_item WHERE customer_invoice_id = $1`, invoice))
			}))
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want the item deleted", err)
			}
		})
	}
}
