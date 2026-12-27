package payables_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Expenses paid in another currency (approved list V115, ADR-0074 As
// built V115): a line keeps what was paid and is converted into the
// company's currency at the average rate of its expense date when the
// report is entered; the report, its tax and its posting stay in the
// company's currency.

// exchangeRate records a rate of the type from a currency into another,
// valid from the day.
func (e expenseEnv) exchangeRate(t *testing.T, rateType, from, to, validFrom, rate string) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO ledger.exchange_rate (tenant_id, id, rate_type, from_currency, to_currency, valid_from, rate, source, created_by)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, $5::date, $6::numeric, 'ECB', $7)`, e.Tenant.ID, rateType, from, to, validFrom, rate, e.Tenant.Human.ID)
}

// paidLine is expenseLine with its amount in the currency.
func paidLine(currency, date, expenseType, amount, extra string) string {
	return strings.Replace(expenseLine(date, expenseType, amount, extra), `"EUR"`, `"`+currency+`"`, 1)
}

// paidLines are a report's lines as gross tax net in the company's
// currency, then what was paid and the rate, "-" for a line paid in the
// company's currency.
func paidLines(r map[string]any) string {
	var out []string
	for _, l := range r["lines"].([]any) {
		m := l.(map[string]any)
		amount := func(f string) any { return m[f].(map[string]any)["amount"] }
		paid := "-"
		if p, ok := m["paid_amount"].(map[string]any); ok {
			paid = fmt.Sprintf("%v %v at %v", p["amount"], p["currency"], m["exchange_rate"])
		}
		out = append(out, fmt.Sprintf("%v %v %v %v %s", amount("amount"), m["amount"].(map[string]any)["currency"], amount("tax_amount"), amount("net_amount"), paid))
	}
	return strings.Join(out, ", ")
}

// TestExpensePaidInAnotherCurrency: lines paid in USD are converted into
// the company's EUR at the average rate of each line's own expense date
// (0.9 in March, 0.8 from April), keep what was paid and the rate, and
// have their tax taken out of what was paid and converted at the same
// rate; the report's totals, its posting and the employee's open item
// are in EUR, the two taxed lines of one date and currency posting one
// tax line; reading the report again and posting it convert nothing
// again.
func TestExpensePaidInAnotherCurrency(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "average", "USD", "EUR", "2026-04-01", "0.8")
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier,
		paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`), paidLine("USD", "2026-04-10", "MEALS", "100.00", ""),
		expenseLine(e.today, "MEALS", "50.00", ""), paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`)), "")
	const lines = "99.00 EUR 9.00 90.00 110.00 USD at 0.9, 80.00 EUR 0.00 80.00 100.00 USD at 0.8, 50.00 EUR 0.00 50.00 -, 99.00 EUR 9.00 90.00 110.00 USD at 0.9"
	const totals = "map[amount:328.00 currency:EUR] map[amount:18.00 currency:EUR] map[amount:310.00 currency:EUR]"
	check := func(name string, r map[string]any) {
		t.Helper()
		if got := paidLines(r); got != lines {
			t.Errorf("%s, lines: got %s, want %s", name, got, lines)
		}
		if got := fmt.Sprint(r["gross_amount"], r["tax_amount"], r["net_amount"]); got != totals {
			t.Errorf("%s, totals: got %s, want %s", name, got, totals)
		}
	}
	check("entered", r)
	// A rate recorded since for the lines' date changes nothing entered.
	e.exchangeRate(t, "average", "USD", "EUR", "2026-03-01", "0.5")
	read, _ := e.Must(200, "GET", "/v1/expense-reports/"+id(r), "", "")
	check("read again", read)
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	check("posted", posted)
	want := []string{fmt.Sprintf("%s 90.00 R9 - -", e.expense), fmt.Sprintf("%s 90.00 R9 - -", e.expense), fmt.Sprintf("%s 80.00 - - -", e.meals),
		fmt.Sprintf("%s 50.00 - - -", e.meals), fmt.Sprintf("%s 18.00 R9 - -", e.tax), fmt.Sprintf("%s -328.00 - - %s", e.ap, e.Supplier)}
	slices.Sort(want)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, want) {
		t.Errorf("entry lines: got %v, want %v", got, want)
	}
	var items, currencies string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || tax_date || ' ' || trim_scale(rate_pct) || ' ' || base_tc || '/' || tax_tc || ' ' || base_lc || '/' || tax_lc, ', ')
		FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if want := "R9 2026-03-20 10 18000/1800 18000/1800"; items != want {
		t.Errorf("tax items: got %s, want %s", items, want)
	}
	pgtest.Scan(t, `SELECT currency_tc FROM ledger.journal_entry WHERE id = $1`, []any{posted["journal_entry_id"]}, &currencies)
	if currencies != "EUR" {
		t.Errorf("the entry's currency: got %s, want EUR", currencies)
	}
}

// TestExpensePaidInAnotherCurrencyRefused: what a line paid in another
// currency is refused for names its amount or its currency; nothing is
// entered.
func TestExpensePaidInAnotherCurrencyRefused(t *testing.T) {
	e := setupExpenses(t)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "average", "JPY", "EUR", "2026-01-01", "0.004")
	e.exchangeRate(t, "average", "GBP", "EUR", "2026-01-01", "1.2")
	e.exchangeRate(t, "average", "EUR", "CHF", "2026-01-01", "3000000000000")
	for name, c := range map[string]struct {
		status      int
		line        string
		code, field string
	}{
		"a currency the platform does not know":  {422, paidLine("XQQ", e.today, "TRAVEL", "10.00", ""), "payables.unknown_currency", "lines[0].amount.currency"},
		"no rate on the expense's date":          {422, paidLine("USD", "2025-12-31", "TRAVEL", "10.00", ""), "ledger.no_exchange_rate", "lines[0].amount.currency"},
		"no rate for the currency":               {422, paidLine("CAD", e.today, "TRAVEL", "10.00", ""), "ledger.no_exchange_rate", "lines[0].amount.currency"},
		"a rate of zero to twelve decimals":      {422, paidLine("CHF", e.today, "TRAVEL", "10.00", ""), "ledger.rate_not_recordable", "lines[0].amount.currency"},
		"zero":                                   {422, paidLine("USD", e.today, "TRAVEL", "0.00", ""), "payables.invalid_amount", "lines[0].amount.amount"},
		"the company's currency, three decimals": {400, paidLine("EUR", e.today, "TRAVEL", "10.001", ""), "request.invalid_amount", "lines[0].amount.amount"},
		"the wrong number of decimals":           {400, paidLine("JPY", e.today, "TRAVEL", "10.00", ""), "request.invalid_amount", "lines[0].amount.amount"},
		"an amount that converts to nothing":     {422, paidLine("JPY", e.today, "TRAVEL", "1", ""), "payables.invalid_amount", "lines[0].amount.amount"},
		"an amount that converts out of range":   {422, paidLine("GBP", e.today, "TRAVEL", "90000000000000000.00", ""), "payables.amount_too_large", ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.in(t).Problem(c.status, c.code, "POST", "/v1/expense-reports", e.report(e.Supplier, c.line), "")
			if c.field == "" {
				return
			}
			errs, _ := p["errors"].([]any)
			if len(errs) == 0 || errs[0].(map[string]any)["field"] != c.field {
				t.Errorf("refused field: got %v, want %s", p["errors"], c.field)
			}
		})
	}
	page, _ := e.Must(200, "GET", "/v1/expense-reports", "", "")
	if n := len(page["items"].([]any)); n != 0 {
		t.Errorf("reports entered: got %d, want 0", n)
	}
}

// TestExpenseForeignTaxAtTheTaxSettingsRateType: the tax of a line paid
// in another currency is converted at the rate type the company's tax
// settings name, on the line's date (ADR-0049 §8), while its gross stays
// at the average rate: bank_selling's 0.8 against the average 0.9 makes
// the tax of 10.00 USD 8.00 EUR and the expense 91.00 of the 99.00 owed.
// Without a rate of the type the line is refused, entered or posted; a
// report entered at another rate type's tax is refused at posting as its
// tax changed; and rates so far apart that the tax converts to the gross
// or more are refused.
func TestExpenseForeignTaxAtTheTaxSettingsRateType(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	body := e.report(e.Supplier, paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`))
	average, averageTag := e.Must(201, "POST", "/v1/expense-reports", body, "")
	if got, want := paidLines(average), "99.00 EUR 9.00 90.00 110.00 USD at 0.9"; got != want {
		t.Errorf("entered at the average: got %s, want %s", got, want)
	}
	e.withTaxSettings(t, config.TaxSettings{RateType: "bank_selling"})
	p := e.Problem(422, "ledger.no_exchange_rate", "POST", "/v1/expense-reports", body, "")
	if got := p["errors"].([]any)[0].(map[string]any)["field"]; got != "lines[0].amount.currency" {
		t.Errorf("refused field without a rate of the type: got %v, want lines[0].amount.currency", got)
	}
	p = e.Problem(422, "ledger.no_exchange_rate", "POST", "/v1/expense-reports/"+id(average)+":post", "", averageTag)
	if got := p["errors"]; got != nil {
		t.Errorf("fields named by a posting refused without a rate of the type: got %v, want none (its request has no lines)", got)
	}
	e.exchangeRate(t, "bank_selling", "USD", "EUR", "2026-01-01", "0.8")
	e.Problem(409, "payables.tax_changed", "POST", "/v1/expense-reports/"+id(average)+":post", "", averageTag)
	r, tag := e.Must(201, "POST", "/v1/expense-reports", body, "")
	if got, want := paidLines(r), "99.00 EUR 8.00 91.00 110.00 USD at 0.9"; got != want {
		t.Errorf("entered at the bank selling rate: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	want := []string{fmt.Sprintf("%s 91.00 R9 - -", e.expense), fmt.Sprintf("%s 8.00 R9 - -", e.tax), fmt.Sprintf("%s -99.00 - - %s", e.ap, e.Supplier)}
	slices.Sort(want)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, want) {
		t.Errorf("entry lines: got %v, want %v", got, want)
	}
	var items string
	pgtest.Scan(t, `SELECT string_agg(base_lc || '/' || tax_lc, '; ') FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if items != "8000/800" {
		t.Errorf("the tax item's base and tax: got %s, want 8000/800 at the bank selling rate 0.8", items)
	}
	e.exchangeRate(t, "bank_selling", "USD", "EUR", "2026-03-10", "30")
	p = e.Problem(422, "payables.invalid_amount", "POST", "/v1/expense-reports", body, "")
	if got := fmt.Sprint(p["errors"].([]any)[0].(map[string]any)["field"], " ", p["errors"].([]any)[0].(map[string]any)["code"]); got != "lines[0].amount.amount tax_not_below_amount" {
		t.Errorf("tax not below the gross: got %s, want lines[0].amount.amount tax_not_below_amount", got)
	}
}

// TestExpenseTaxPerCurrencyOfADate: the coded lines of one date are
// taxed per currency paid in: the line in the company's currency has its
// tax taken out of its gross as it is, the dollar line's is taken out of
// the dollars and converted, and the entry carries a tax item of the
// code and date for each.
func TestExpenseTaxPerCurrencyOfADate(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier, expenseLine("2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`),
		paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`)), "")
	if got, want := paidLines(r), "110.00 EUR 10.00 100.00 -, 99.00 EUR 9.00 90.00 110.00 USD at 0.9"; got != want {
		t.Errorf("lines: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	var items string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || tax_date || ' ' || base_lc || '/' || tax_lc, ', ' ORDER BY base_lc) FROM ledger.tax_item
		WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if want := "R9 2026-03-20 9000/900, R9 2026-03-20 10000/1000"; items != want {
		t.Errorf("tax items: got %s, want %s", items, want)
	}
}

// TestExpenseAtTheReciprocalRate: with only the reverse pair recorded,
// EUR to USD at 1.1, a dollar line's gross is converted at the exact
// reciprocal (100.00 / 1.1 = 90.91), the line shows the reciprocal to
// twelve decimals, its tax is converted at the rate kept on the line,
// and the report posts with the tax it was entered with.
func TestExpenseAtTheReciprocalRate(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "EUR", "USD", "2026-01-01", "1.1")
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier, paidLine("USD", "2026-03-20", "TRAVEL", "100.00", `, "tax_code": "R9"`)), "")
	if got, want := paidLines(r), "90.91 EUR 8.26 82.65 100.00 USD at 0.909090909091"; got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	want := []string{fmt.Sprintf("%s 82.65 R9 - -", e.expense), fmt.Sprintf("%s 8.26 R9 - -", e.tax), fmt.Sprintf("%s -90.91 - - %s", e.ap, e.Supplier)}
	slices.Sort(want)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, want) {
		t.Errorf("entry lines: got %v, want %v", got, want)
	}
}

// TestExpenseSubmittedInAnotherCurrency: an employee's own report is
// converted as an accountant's is, and its approval is asked for the
// gross in the company's currency.
func TestExpenseSubmittedInAnotherCurrency(t *testing.T) {
	e := setupExpenses(t)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	ben := e.Person(t, "Ben Buyer")
	e.name(t, ben.ID)
	r, _ := e.As(ben).Must(201, "POST", "/v1/me/expense-reports", e.own(paidLine("USD", e.today, "TRAVEL", "119.00", `, "tax_code": "V1"`)), "")
	if got, want := paidLines(r), "107.10 EUR 17.10 90.00 119.00 USD at 0.9"; got != want || r["status"] != "submitted" {
		t.Errorf("submitted: got %s %v, want %s submitted", got, r["status"], want)
	}
	if title := fmt.Sprint(e.Pending(t, id(r))["title"]); !strings.HasSuffix(title, ": 107.10 EUR") {
		t.Errorf("the approval request: got %q, want it for 107.10 EUR", title)
	}
}

// TestExpenseForeignTaxOutOfRange: a code of two components whose
// converted parts are each an amount but do not add up to one is refused
// (422 payables.amount_too_large), not entered with a tax of nothing:
// of 5.2e18 minor units at two parts of 80%, the base is 2e18 and each
// part 1.6e18, which at the bank selling rate 3 are 6e18 and 4.8e18
// each, in range, while the two parts together are not.
func TestExpenseForeignTaxOutOfRange(t *testing.T) {
	e := setupExpenses(t)
	doc := inputCodes(t, e.env)
	fixture.TaxCodes(t, e.Tenant, doc, config.TaxCode{Code: "V8", Description: "Two parts", Components: []config.TaxComponent{
		{Key: "federal", AccountKey: config.KeyInput, Account: "140000", Rates: []config.TaxRate{rate("80", "2026-01-01", "")}},
		{Key: "provincial", AccountKey: config.KeyInput, Account: "140000", Rates: []config.TaxRate{rate("80", "2026-01-01", "")}}}})
	e.withTaxSettings(t, config.TaxSettings{RateType: "bank_selling"})
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "1")
	e.exchangeRate(t, "bank_selling", "USD", "EUR", "2026-01-01", "3")
	e.Problem(422, "payables.amount_too_large", "POST", "/v1/expense-reports",
		e.report(e.Supplier, paidLine("USD", "2026-03-20", "TRAVEL", "52000000000000000.00", `, "tax_code": "V8"`)), "")
}

// TestExpenseCurrencyDatabaseFailures enters and posts a report with a
// line paid in another currency, taxed at a rate type of its own, with
// each database statement failing in turn.
func TestExpenseCurrencyDatabaseFailures(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "bank_selling", "USD", "EUR", "2026-01-01", "0.8")
	e.withTaxSettings(t, config.TaxSettings{RateType: "bank_selling"})
	h := endpoints(nil)
	entered, _ := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier, paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`)), "")
	u := uuid.MustParse(id(entered))
	lines := []gen.ExpenseReportLineCreate{{ExpenseDate: date("2026-03-20"), ExpenseType: "TRAVEL", Amount: gen.Money{Amount: "110.00", Currency: "USD"},
		TaxCode: gen.NewOptString("R9")}}
	for name, call := range map[string]func(ctx context.Context) error{
		"create": func(ctx context.Context) error {
			_, err := h.CreateExpenseReport(ctx, &gen.ExpenseReportCreate{LegalEntityID: e.DE, EmployeeID: e.Supplier, Lines: lines}, gen.CreateExpenseReportParams{})
			return err
		},
		"post": func(ctx context.Context) error {
			_, err := h.PostExpenseReport(ctx, gen.OptExpenseReportPost{}, gen.PostExpenseReportParams{ID: u, IfMatch: "*"})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			apitest.EveryFailure(t, e.Tenant, e.Tenant.Human, name, call)
		})
	}
}
