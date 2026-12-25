package db

import (
	"context"
	"testing"
)

// TestKeysetPageIndexes (ADR-0045 As built keyset fix; migrations 000684,
// 000685): the page indexes of a company's supplier invoices by invoice
// date and of a company's bank statements by closing date exist, valid
// (built concurrently, a failed build leaves an invalid one), on the
// columns of the listings' order, the sort column then id after the
// tenant and the company.
func TestKeysetPageIndexes(t *testing.T) {
	ctx := context.Background()
	for name, want := range map[string]string{
		"supplier_invoice_page_date":  "CREATE INDEX supplier_invoice_page_date ON payables.supplier_invoice USING btree (tenant_id, legal_entity_id, invoice_date, id)",
		"bank_statement_page_company": "CREATE INDEX bank_statement_page_company ON payments.bank_statement USING btree (tenant_id, legal_entity_id, closing_date, id)",
	} {
		t.Run(name, func(t *testing.T) {
			var def string
			var valid bool
			if err := testDB.QueryRow(ctx, `SELECT x.indexdef, i.indisvalid FROM pg_indexes x JOIN pg_index i
				ON i.indexrelid = (quote_ident(x.schemaname) || '.' || quote_ident(x.indexname))::regclass WHERE x.indexname = $1`, name).Scan(&def, &valid); err != nil {
				t.Fatalf("index %s: %v", name, err)
			}
			if def != want {
				t.Errorf("index %s: got %q, want %q", name, def, want)
			}
			if !valid {
				t.Errorf("index %s valid: got false, want true", name)
			}
		})
	}
}
