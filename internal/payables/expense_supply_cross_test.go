package payables_test

import (
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestExpenseReceiptTaxOnTheDateOfSupply (batch 150: V115b's receipt tax
// and date of supply × V115's line paid in another currency and the
// expense tax by line date, batch 149; unsigned as both are): an April
// expense of 110.00 USD supplied in March, whose receipt shows 9.99 USD
// of tax. R9 is 10% until March and 12% from April, and a dollar is 0.9
// EUR until March and 0.8 from April. The receipt's tax is held to the
// tax of the date of supply (10.00 USD), not to the expense date's
// (11.79 USD), converted at the date of supply's rate (8.99 EUR) while
// the gross stays at the expense date's (88.00 EUR), and posted as a tax
// item dated the date of supply, the period it is reported in. A receipt
// showing the tax of the expense date's rate is refused.
func TestExpenseReceiptTaxOnTheDateOfSupply(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "average", "USD", "EUR", "2026-04-01", "0.8")
	const supplied = `, "tax_code": "R9", "supply_date": "2026-03-20"`
	r, tag := e.Must(201, "POST", "/v1/expense-reports",
		e.report(e.Supplier, paidLine("USD", "2026-04-10", "TRAVEL", "110.00", supplied+receipt("USD", "tax", "9.99"))), "")
	want := "88.00 8.99 79.01 DE - 2026-03-20 tax=9.99USD tax_code_in_foreign_currency"
	if got := supplyLines(r); got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	if got := supplyLines(posted); got != want {
		t.Errorf("posted: got %s, want %s", got, want)
	}
	var items string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || tax_date || ' ' || trim_scale(rate_pct) || ' ' || tax_lc, ', ' ORDER BY tax_date, tax_lc)
		FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if want := "R9 2026-03-20 10 899"; items != want {
		t.Errorf("tax items: got %s, want %s", items, want)
	}
	p := e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports",
		e.report(e.Supplier, paidLine("USD", "2026-04-10", "TRAVEL", "110.00", supplied+receipt("USD", "tax", "11.79"))), "")
	if got := refusedField(p); got != "lines[0].receipt_tax[0].amount.amount" {
		t.Errorf("the expense date's tax on the receipt, refused field: got %s, want lines[0].receipt_tax[0].amount.amount", got)
	}
}
