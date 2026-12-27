package e2e

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An expense paid in another currency (ADR-0074 As built V115; lane
// scrfin) against the real API: the form both ways, sent and read back on
// the page and through the API, and refused with the message at the
// line's field and what was typed kept.

// foreignExpenses is company 2000 with its expense type and an average
// rate of 0.25 euros a dirham since January; it has no krona rate.
func foreignExpenses(t *testing.T) fixture.Env {
	t.Helper()
	f := fixture.NewWith(t, nil, expenseTypes, append([]string{"tenancy.org.read", "payables.expense.read", "payables.expense.write", "payables.expense.post",
		"partner.supplier.read", "ledger.rate.read", "ledger.rate.maintain"}, fixture.InvoicePermissions...)...)
	f.Must(201, "POST", "/v1/exchange-rates",
		`{"rate_type": "average", "from_currency": "AED", "to_currency": "EUR", "valid_from": "2026-01-01", "rate": "0.25", "source": "ECB"}`, "")
	return f
}

// dubaiReport is the stack's expense report of the description, nil
// before it is entered.
func dubaiReport(t *testing.T, s stack, f fixture.Env) map[string]any {
	t.Helper()
	for _, r := range apiItems(t, s, f.Tenant.Human, "/v1/expense-reports?page_size=100") {
		if r["description"] == "Customer visit, Dubai" {
			return r
		}
	}
	return nil
}

// TestRoundTripsOfExpensesPaidInAnotherCurrency: a hotel paid in a
// currency the company has no rate for is refused by the API, its message
// at the line's currency and everything typed kept, nothing entered; paid
// in dirhams, the report is entered, and its page, the list and the API
// hold what was paid, the rate and the amount the API converted.
func TestRoundTripsOfExpensesPaidInAnotherCurrency(t *testing.T) {
	endToEnd(t)
	f := foreignExpenses(t)
	s := stackFor(t, f.Tenant, f.Approver)
	v := visiting(t, s)
	form := formOf(t, v.get(ui.NewExpensePath), "expense")
	typed := map[string]string{ui.FieldCompany: f.DE.String(), ui.FieldExpEmployee: "BP90000001", ui.FieldExpCurrency: "EUR",
		ui.FieldExpText: "Customer visit, Dubai", ui.FieldExpLineDate: "2026-03-10", ui.FieldExpLineType: "TRAVEL", ui.FieldExpLineAmount: "1000.00",
		ui.FieldExpLineCurrency: "SEK"}
	for name, value := range typed {
		form.set(t, name, value)
	}
	r := form.submit(v, nil)
	if r.status != 422 {
		t.Fatalf("a currency without a rate: got %d, want 422 and the form again (%s)", r.status, mainText(r))
	}
	again := formOf(t, r, "expense")
	if msg := fieldMessage(again, ui.FieldExpLineCurrency); msg == "" {
		t.Errorf("a currency without a rate: got no message at the line's currency (%s)", mainText(r))
	}
	for name, value := range typed {
		if !again.holds(t, name, value) {
			t.Errorf("a currency without a rate: field %s does not show %q as typed", name, value)
		}
	}
	if got := dubaiReport(t, s, f); got != nil {
		t.Fatalf("a currency without a rate: the API holds %v, want nothing entered", got)
	}
	again.set(t, ui.FieldExpLineCurrency, "AED")
	r = again.submit(v, nil)
	if r.status != 303 {
		t.Fatalf("paid in dirhams: got %d, want 303 on to the report (%s)", r.status, mainText(r))
	}
	shows(t, v.follow(r), "The expense report is entered", "Customer visit, Dubai", "Paid", "Exchange rate", "1,000.00 AED", "0.25", "250.00 EUR")
	shows(t, v.get(ui.ExpensesPath+"?status=entered"), "BP90000001", "250.00")
	report := dubaiReport(t, s, f)
	if report == nil {
		t.Fatal("paid in dirhams: the API holds no report")
	}
	line := report["lines"].([]any)[0].(map[string]any)
	if got, want := fmt.Sprintf("%v %v %v %v", line["paid_amount"], line["exchange_rate"], line["amount"], report["gross_amount"]),
		"map[amount:1000.00 currency:AED] 0.25 map[amount:250.00 currency:EUR] map[amount:250.00 currency:EUR]"; got != want {
		t.Errorf("paid in dirhams: the API holds %q, want %q", got, want)
	}
}

// checkScrfinPages checks the lane's pages in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkScrfinPages(t *testing.T, s stack, paths []string, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestExpensesPaidInAnotherCurrencyInTheBrowser: a report with a line
// paid in dirhams and the form with its line's currency, in English,
// French and the right-to-left pseudo-locale.
func TestExpensesPaidInAnotherCurrencyInTheBrowser(t *testing.T) {
	f := foreignExpenses(t)
	made, _ := f.Must(201, "POST", "/v1/expense-reports", fmt.Sprintf(`{"legal_entity_id": %q, "employee_id": %q, "description": "Customer visit, Dubai",
		"lines": [{"expense_date": "2026-03-10", "expense_type": "TRAVEL", "amount": {"amount": "1000.00", "currency": "AED"}, "description": "Hotel"},
		{"expense_date": "2026-03-11", "expense_type": "TRAVEL", "amount": {"amount": "30.00", "currency": "EUR"}, "description": "Taxi"}]}`, f.DE, f.Supplier), "")
	s := stackFor(t, f.Tenant, f.Approver)
	checkScrfinPages(t, s, []string{ui.ExpensePath(fmt.Sprint(made["id"])), ui.NewExpensePath},
		[]lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}
