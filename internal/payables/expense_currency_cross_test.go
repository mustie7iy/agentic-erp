package payables_test

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestExpenseForeignTaxByLineDate (batch 149: V115 × the expense tax by
// line date, product owner 2026-11-13): two lines paid in USD with the
// code R9, one before its rate changes (10% to March) and one after (12%
// from April), are each taxed at the rate of their own expense date and
// converted at the average rate of that date (0.9, then 0.8): 110.00 USD
// hold 10.00 USD of tax, 9.00 EUR; 112.00 USD hold 12.00 USD, 9.60 EUR.
// The posting carries one tax item per date, each dated its line's day,
// the period it is reported in, in the company's currency.
func TestExpenseForeignTaxByLineDate(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "average", "USD", "EUR", "2026-04-01", "0.8")
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier,
		paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`), paidLine("USD", "2026-04-10", "TRAVEL", "112.00", `, "tax_code": "R9"`)), "")
	const lines = "99.00 EUR 9.00 90.00 110.00 USD at 0.9, 89.60 EUR 9.60 80.00 112.00 USD at 0.8"
	if got := paidLines(r); got != lines {
		t.Errorf("entered: got %s, want %s", got, lines)
	}
	if got, want := fmt.Sprint(r["gross_amount"], r["tax_amount"], r["net_amount"]),
		"map[amount:188.60 currency:EUR] map[amount:18.60 currency:EUR] map[amount:170.00 currency:EUR]"; got != want {
		t.Errorf("totals: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	if got := paidLines(posted); got != lines {
		t.Errorf("posted: got %s, want %s", got, lines)
	}
	var taxItems string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || tax_date || ' ' || trim_scale(rate_pct) || ' ' || base_tc || '/' || tax_tc || ' ' || base_lc || '/' || tax_lc, ', ' ORDER BY tax_date)
		FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &taxItems)
	if want := "R9 2026-03-20 10 9000/900 9000/900, R9 2026-04-10 12 8000/960 8000/960"; taxItems != want {
		t.Errorf("tax items: got %s, want %s", taxItems, want)
	}
}
