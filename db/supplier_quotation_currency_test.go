package db

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A supplier quotation in its own currency (T82k, migration
// 000572_supplier_quotation_currency): the currency is a known one, set
// when the quotation is recorded and never changed; null is the RFQ's.

const quotationInCurrencySQL = `INSERT INTO procurement.supplier_quotation (tenant_id, id, rfq_id, supplier_id, supplier_reference, valid_until, currency,
		status, created_by, updated_by) VALUES ($1, $2, $3, $4, 'Q-USD', '2026-12-31', $5, 'recorded', $6, $6)`

func TestSupplierQuotationCurrency(t *testing.T) {
	need(t)
	f := newQuotations(t)
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"an unknown currency": {quotationInCurrencySQL, []any{f.tenant, id(), f.other, f.supplier, "XXX", f.actor}, "supplier_quotation_currency_fkey"},
		"the currency changed": {`UPDATE procurement.supplier_quotation SET currency = 'USD', version = version + 1 WHERE id = $1`,
			[]any{f.quotation}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("a quotation in another currency than its RFQ's, and one in none", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			if err := exec(tx, quotationInCurrencySQL, f.tenant, id(), f.other, f.supplier, "JPY", f.actor); err != nil {
				return err
			}
			return exec(tx, quotationInCurrencySQL, f.tenant, id(), f.other, f.otherSupplier, nil, f.actor)
		})
	})
}

// TestSupplierQuotationCurrencyRevert (000572's down): the revert is
// refused while a quotation is in another currency than its RFQ's, which
// the previous version would read as priced in the RFQ's; one in the
// RFQ's own currency does not stop it.
func TestSupplierQuotationCurrencyRevert(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000572_supplier_quotation_currency").Down
	for name, c := range map[string]struct {
		currency string
		refused  bool
	}{"in its RFQ's currency": {"EUR", false}, "in another": {"USD", true}} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			tx, err := testDB.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }() // the test only reads the outcome; nothing is kept
			tenant, rfq, actor := id(), id(), id()
			// The scene without the triggers (the foreign keys' among them).
			if err := all(tx, step(`SET LOCAL session_replication_role = replica`),
				// Other tests' quotations in another currency, which would refuse every revert; rolled back with the rest.
				step(`DELETE FROM procurement.supplier_quotation q USING procurement.rfq r WHERE r.tenant_id = q.tenant_id AND r.id = q.rfq_id
						AND q.currency <> r.currency`), step(rfqSQL, tenant, rfq, "RQ1", id(), "EUR", "published", actor),
				step(quotationInCurrencySQL, tenant, id(), rfq, id(), c.currency, actor), step(`SET LOCAL session_replication_role = DEFAULT`)); err != nil {
				t.Fatal(err)
			}
			err = exec(tx, down)
			if c.refused {
				failsWith(t, err, "000572 cannot be reverted")
			} else if err != nil {
				t.Errorf("the revert: got %v, want none", err)
			}
		})
	}
}

// TestRFQAwardInQuotationCurrency (000572's check_rfq): an RFQ in EUR is
// awarded to a quotation in USD and a contract in USD, never to a
// contract in the RFQ's currency.
func TestRFQAwardInQuotationCurrency(t *testing.T) {
	need(t)
	f := newQuotations(t)
	usdQuotation, eurContract, usdContract := id(), id(), id()
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		if err := exec(tx, quotationInCurrencySQL, f.tenant, usdQuotation, f.other, f.otherSupplier, "USD", f.actor); err != nil {
			return err
		}
		if err := f.contractIn(tx, eurContract, f.entity, f.otherSupplier, "EUR"); err != nil {
			return err
		}
		return f.contractIn(tx, usdContract, f.entity, f.otherSupplier, "USD")
	})
	t.Run("a contract in the RFQ's currency", func(t *testing.T) {
		failsWith(t, asApp(t, f.tenant, awarding(usdQuotation, f.other, eurContract)), "is awarded to one of its quotations")
	})
	t.Run("a contract in the quotation's", func(t *testing.T) {
		mustApp(t, f.tenant, awarding(usdQuotation, f.other, usdContract))
	})
}
