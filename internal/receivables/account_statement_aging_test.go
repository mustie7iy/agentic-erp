package receivables_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestAccountStatementAgreesWithTheAging (batch 107F's cross check of
// T75p with the AR aging, T75e and T75l): the statement's closing balance
// on a key date is what the aging, open on that key date, says the
// customer owes. The aging is in the company's currency, so it is the
// statement's closing balances in the company's currency (each document
// currency's own, never their document amounts) added up that it equals.
// Northwind has an invoice of EUR 120.00 paid by a receipt of GBP 100.00
// (a clearing across currencies, at 1.20), an invoice of EUR 50.00 paid in
// EUR, an invoice of EUR 30.00 left open and an item of GBP 25.00 left
// open (EUR 30.00); on 20 March nothing is paid yet. A customer whose
// personal data is blocked is masked in both reads alike.
func TestAccountStatementAgreesWithTheAging(t *testing.T) {
	e := setupTolerance(t)
	e.rate(t, "GBP", "2026-03-01", "1.20")
	cross := e.invoiced(t, e.customer, "120.00", "2026-03-10")
	paid := e.invoiced(t, e.customer, "50.00", "2026-03-11")
	e.invoiced(t, e.customer, "30.00", "2026-03-12")
	e.owedIn(t, 2500, "GBP", "2026-03-15")
	gbp := e.foreignReceipt(t, 10000, "GBP", "2026-03-21")
	e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, gbp.ID, "2026-03-21", cross), "")
	eur := e.receipt(t, 5000, "2026-03-22")
	e.Must(201, "POST", "/v1/incoming-payments", e.payment(e.customer, eur.ID, "2026-03-22", paid), "")
	for _, c := range []struct {
		keyDate string
		owed    money.Minor
	}{
		{"2026-03-20", 23000}, // 120 + 50 + 30 + GBP 25 at 1.20
		{"2026-03-21", 11000}, // the invoice of 120 paid across currencies
		{"2026-03-31", 6000},  // and the one of 50 in EUR
	} {
		t.Run(c.keyDate, func(t *testing.T) {
			statement := e.statement(t, e.customer, "2026-03-01", c.keyDate, "")
			var closing money.Minor
			raw, _ := statement["balances"].([]any)
			if len(raw) == 0 {
				t.Fatalf("the statement's balances: got %v, want one per currency", statement["balances"])
			}
			for _, r := range raw {
				b, _ := r.(map[string]any)
				lc, currency := minor(t, b, "closing_lc")
				if currency != "EUR" {
					t.Fatalf("%v's closing balance in the company's currency: got it in %s, want EUR", b["currency"], currency)
				}
				closing += lc
			}
			row := e.agingRow(t, c.keyDate)
			aged, currency := minor(t, row, "amount")
			if currency != "EUR" {
				t.Fatalf("the aging's amount: got it in %s, want EUR", currency)
			}
			if closing != aged {
				t.Errorf("the statement's closing balance: got %d, want the aging's %d", closing, aged)
			}
			if aged != c.owed {
				t.Errorf("the aging's amount: got %d, want %d", aged, c.owed)
			}
		})
	}
	pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', personal_data_blocked_at = now(), version = version + 1
		WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.customer)
	if got := e.statement(t, e.customer, "2026-03-01", "2026-03-31", "")["customer_name"]; got != partner.MaskedText {
		t.Errorf("the blocked customer's name on the statement: got %v, want %s", got, partner.MaskedText)
	}
	if got := e.agingRow(t, "2026-03-31")["customer_name"]; got != partner.MaskedText {
		t.Errorf("the blocked customer's name in the aging: got %v, want %s", got, partner.MaskedText)
	}
}

// agingRow is Northwind's row of company 2000's aging on the key date,
// the items open on it.
func (e env) agingRow(t *testing.T, keyDate string) map[string]any {
	t.Helper()
	got, _ := e.Must(200, "GET", "/v1/receivables-aging?legal_entity_id="+e.DE.String()+"&key_date="+keyDate+"&open_on=key_date", "", "")
	for _, row := range items(t, got) {
		if row["customer_id"] == e.customer.String() {
			return row
		}
	}
	t.Fatalf("the aging on %s: got no row of the customer, want one", keyDate)
	return nil
}
