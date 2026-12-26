package payables_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// An expense line's country of supply, date of supply and receipt tax
// (the V115 correction slice, ADR-0074 As built V115b). Company 2000 is
// German and keeps its books in EUR.

// withTaxTolerance sets company 2000's tolerance for a stated tax, in
// minor units per code.
func (e expenseEnv) withTaxTolerance(t *testing.T, units int) {
	t.Helper()
	b, err := json.Marshal(config.Tolerance{TaxUnitsPerCode: &units})
	if err != nil {
		t.Fatal(err)
	}
	pgtest.Exec(t, `INSERT INTO config.config_version (tenant_id, id, number, document, hash, source, restored_from, activated_by)
		SELECT v.tenant_id, gen_random_uuid(), v.number + 1, jsonb_set(v.document, '{companies,1,invoice_tolerance}', $2::jsonb), v.hash, 'rollback',
			v.number, v.activated_by
		FROM config.config_version v JOIN config.active_version a ON a.tenant_id = v.tenant_id AND a.number = v.number WHERE v.tenant_id = $1`,
		e.Tenant.ID, string(b))
	pgtest.Exec(t, `UPDATE config.active_version SET number = number + 1, version = version + 1 WHERE tenant_id = $1`, e.Tenant.ID)
}

// receipt is a line's extra fields stating its receipt's tax: pairs of a
// component and its amount, in the currency.
func receipt(currency string, pairs ...string) string {
	var parts []string
	for k := 0; k < len(pairs); k += 2 {
		parts = append(parts, fmt.Sprintf(`{"component": %q, "amount": {"amount": %q, "currency": %q}}`, pairs[k], pairs[k+1], currency))
	}
	return `, "receipt_tax": [` + strings.Join(parts, ", ") + `]`
}

// supplyLines are a report's lines as gross tax net, the country, region
// and date of supply, the receipt's tax and the warnings' codes, "-" for
// none.
func supplyLines(r map[string]any) string {
	var out []string
	for _, l := range r["lines"].([]any) {
		m := l.(map[string]any)
		amount := func(f string) any { return m[f].(map[string]any)["amount"] }
		region, stated, warnings := "-", "-", "-"
		if v, ok := m["supply_region"]; ok {
			region = fmt.Sprint(v)
		}
		if v, ok := m["receipt_tax"].([]any); ok {
			var parts []string
			for _, t := range v {
				a := t.(map[string]any)["amount"].(map[string]any)
				parts = append(parts, fmt.Sprintf("%v=%v%v", t.(map[string]any)["component"], a["amount"], a["currency"]))
			}
			stated = strings.Join(parts, "+")
		}
		if v := m["warnings"].([]any); len(v) > 0 {
			warnings = fmt.Sprint(v[0].(map[string]any)["code"])
		}
		out = append(out, fmt.Sprintf("%v %v %v %v %s %v %s %s", amount("amount"), amount("tax_amount"), amount("net_amount"), m["supply_country"], region,
			m["supply_date"], stated, warnings))
	}
	return strings.Join(out, ", ")
}

// refusedField is the first field a problem names.
func refusedField(p map[string]any) string {
	errs, _ := p["errors"].([]any)
	if len(errs) == 0 {
		return ""
	}
	return fmt.Sprint(errs[0].(map[string]any)["field"])
}

// TestExpenseCountryOfSupply: a tax code of the company is refused on a
// supply in another country, whatever currency the line was paid in; a
// supply at home paid in another currency keeps its code and is warned
// of; a line names the company's country unless it says another, and may
// name a region of the country of supply. The line keeps the country
// only when it is another than the company's or has a region.
func TestExpenseCountryOfSupply(t *testing.T) {
	e := setupExpenses(t)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	for name, c := range map[string]struct {
		line        string
		code, field string
	}{
		"a tax code on a supply abroad":                      {expenseLine(e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "supply_country": "AE"`), "payables.tax_code_foreign_supply", "lines[0].tax_code"},
		"a tax code on a supply abroad, paid in dollars":     {paidLine("USD", e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "supply_country": "AE"`), "payables.tax_code_foreign_supply", "lines[0].tax_code"},
		"a country the platform does not know":               {expenseLine(e.today, "TRAVEL", "119.00", `, "supply_country": "XQ"`), "payables.unknown_country", "lines[0].supply_country"},
		"a region of another country than the company's":     {expenseLine(e.today, "TRAVEL", "119.00", `, "supply_region": "FR-75"`), "payables.invalid_supply_region", "lines[0].supply_region"},
		"a region of another country than the one of supply": {expenseLine(e.today, "TRAVEL", "119.00", `, "supply_country": "AE", "supply_region": "DE-HH"`), "payables.invalid_supply_region", "lines[0].supply_region"},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.in(t).Problem(422, c.code, "POST", "/v1/expense-reports", e.report(e.Supplier, c.line), "")
			if got := refusedField(p); got != c.field {
				t.Errorf("refused field: got %s, want %s", got, c.field)
			}
		})
	}
	r, _ := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier,
		expenseLine(e.today, "TRAVEL", "100.00", `, "supply_country": "AE", "supply_region": "AE-DU"`),
		expenseLine(e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "supply_region": "DE-HH"`),
		paidLine("USD", e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "supply_country": "DE"`),
		expenseLine(e.today, "MEALS", "50.00", `, "supply_country": "AE"`), expenseLine(e.today, "MEALS", "50.00", "")), "")
	want := strings.ReplaceAll("100.00 0.00 100.00 AE AE-DU @ - -, 119.00 19.00 100.00 DE DE-HH @ - -, 107.10 17.10 90.00 DE - @ - tax_code_in_foreign_currency, "+
		"50.00 0.00 50.00 AE - @ - -, 50.00 0.00 50.00 DE - @ - -", "@", e.today)
	if got := supplyLines(r); got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	read, _ := e.Must(200, "GET", "/v1/expense-reports/"+id(r), "", "")
	if got := supplyLines(read); got != want {
		t.Errorf("read again: got %s, want %s", got, want)
	}
	var kept string
	pgtest.Scan(t, `SELECT string_agg(coalesce(supply_country, '-') || ' ' || coalesce(supply_region, '-'), ', ' ORDER BY line_no)
		FROM payables.expense_report_line WHERE expense_report_id = $1`, []any{id(r)}, &kept)
	if want := "AE AE-DU, DE DE-HH, - -, AE -, - -"; kept != want {
		t.Errorf("the countries and regions kept: got %s, want %s", kept, want)
	}
	ben := e.Person(t, "Ben Buyer")
	e.name(t, ben.ID)
	p := e.As(ben).Problem(422, "payables.tax_code_foreign_supply", "POST", "/v1/me/expense-reports",
		e.own(expenseLine(e.today, "TRAVEL", "119.00", `, "tax_code": "V1", "supply_country": "AE"`)), "")
	if got := refusedField(p); got != "lines[0].tax_code" {
		t.Errorf("an employee's own report, refused field: got %s, want lines[0].tax_code", got)
	}
}

// TestExpenseDateOfSupply: a line's date of supply is its tax date in
// place of its expense date. R9 is 10% until March and 12% from April,
// and a dollar is 0.9 EUR until March and 0.8 from April: an April
// expense supplied in March holds 10%, its tax converted at March's
// rate while its gross stays at April's, and its tax item is dated in
// March; an April expense without a date of supply holds 12% at April's
// rate. A date of supply that is the expense's is not kept; one after
// today, or without a rate to convert the tax at, is refused.
func TestExpenseDateOfSupply(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	e.exchangeRate(t, "average", "USD", "EUR", "2026-04-01", "0.8")
	e.exchangeRate(t, "average", "GBP", "EUR", "2026-04-01", "1.2")
	const march = `, "tax_code": "R9", "supply_date": "2026-03-20"`
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier, paidLine("USD", "2026-04-10", "TRAVEL", "110.00", march),
		expenseLine("2026-04-10", "TRAVEL", "110.00", march), paidLine("USD", "2026-04-10", "TRAVEL", "112.00", `, "tax_code": "R9", "supply_date": "2026-04-10"`),
		// Paid in the first line's currency on its date of supply: a group
		// of its own, converting at its own expense date's rate.
		paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`)), "")
	want := "88.00 9.00 79.00 DE - 2026-03-20 - tax_code_in_foreign_currency, 110.00 10.00 100.00 DE - 2026-03-20 - -, " +
		"89.60 9.60 80.00 DE - 2026-04-10 - tax_code_in_foreign_currency, 99.00 9.00 90.00 DE - 2026-03-20 - tax_code_in_foreign_currency"
	if got := supplyLines(r); got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	var kept int
	pgtest.Scan(t, `SELECT count(supply_date) FROM payables.expense_report_line WHERE expense_report_id = $1`, []any{id(r)}, &kept)
	if kept != 2 {
		t.Errorf("dates of supply kept: got %d, want 2, the third line's being its expense date", kept)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	var items string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || tax_date || ' ' || trim_scale(rate_pct) || ' ' || tax_lc, ', ' ORDER BY tax_date, tax_lc)
		FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if want := "R9 2026-03-20 10 900, R9 2026-03-20 10 900, R9 2026-03-20 10 1000, R9 2026-04-10 12 960"; items != want {
		t.Errorf("tax items: got %s, want %s", items, want)
	}
	p := e.Problem(422, "payables.supply_date_in_future", "POST", "/v1/expense-reports",
		e.report(e.Supplier, expenseLine(e.today, "TRAVEL", "110.00", `, "supply_date": "2999-01-01"`)), "")
	if got := refusedField(p); got != "lines[0].supply_date" {
		t.Errorf("a date of supply after today, refused field: got %s, want lines[0].supply_date", got)
	}
	p = e.Problem(422, "ledger.no_exchange_rate", "POST", "/v1/expense-reports", e.report(e.Supplier, paidLine("GBP", "2026-04-10", "TRAVEL", "110.00", march)), "")
	if got := refusedField(p); got != "lines[0].amount.currency" {
		t.Errorf("no rate on the date of supply, refused field: got %s, want lines[0].amount.currency", got)
	}
}

// TestExpenseReceiptTax: the tax a receipt shows is posted in the
// calculated tax's place, per component of the code, and the expense
// takes the rest of the gross: GST 5.01 and QST 9.97 of 114.98, where
// the rates give 5.00 and 9.98; of a meal's 18.99, half recoverable,
// 9.50 is recovered, never more than stated. A receipt with a tip is two
// lines, the tip without a tax code.
func TestExpenseReceiptTax(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier,
		expenseLine("2026-03-20", "TRAVEL", "114.98", `, "tax_code": "QC"`+receipt("EUR", "gst", "5.01", "qst", "9.97")),
		expenseLine("2026-03-20", "MEALS", "119.00", `, "tax_code": "M5"`+receipt("EUR", "tax", "18.99")),
		expenseLine("2026-03-20", "MEALS", "107.00", `, "tax_code": "V7"`+receipt("EUR", "tax", "7.00")), expenseLine("2026-03-20", "MEALS", "15.00", "")), "")
	want := "114.98 14.98 100.00 DE - 2026-03-20 gst=5.01EUR+qst=9.97EUR -, 119.00 18.99 100.01 DE - 2026-03-20 tax=18.99EUR -, " +
		"107.00 7.00 100.00 DE - 2026-03-20 tax=7.00EUR -, 15.00 0.00 15.00 DE - 2026-03-20 - -"
	if got := supplyLines(r); got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(r["gross_amount"], r["tax_amount"], r["net_amount"]),
		"map[amount:355.98 currency:EUR] map[amount:40.97 currency:EUR] map[amount:315.01 currency:EUR]"; got != want {
		t.Errorf("totals: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	if got := supplyLines(posted); got != want {
		t.Errorf("posted: got %s, want %s", got, want)
	}
	entry := []string{fmt.Sprintf("%s 100.00 QC - -", e.expense), fmt.Sprintf("%s 5.01 QC - -", e.tax), fmt.Sprintf("%s 9.97 QC - -", e.tax),
		fmt.Sprintf("%s 109.50 M5 - -", e.meals), fmt.Sprintf("%s 9.50 M5 - -", e.tax), fmt.Sprintf("%s 100.00 V7 - -", e.meals),
		fmt.Sprintf("%s 7.00 V7 - -", e.tax), fmt.Sprintf("%s 15.00 - - -", e.meals), fmt.Sprintf("%s -355.98 - - %s", e.ap, e.Supplier)}
	slices.Sort(entry)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, entry) {
		t.Errorf("entry lines: got %v, want %v", got, entry)
	}
	var items string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || component || ' ' || tax_tc || '/' || recoverable_tc, ', ' ORDER BY code, component)
		FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if want := "M5 tax 1899/950, QC gst 501/501, QC qst 997/997, V7 tax 700/700"; items != want {
		t.Errorf("tax items: got %s, want %s", items, want)
	}
}

// TestExpenseReceiptTaxTolerance: a receipt's tax is held to the
// calculated tax of its component within the company's tolerance, one
// minor unit unless configured, on both sides; beyond it the line is
// refused naming the stated amount and both figures. A receipt whose
// gross holds a tip is beyond it as one line.
func TestExpenseReceiptTaxTolerance(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	line := func(gross, stated string) string {
		return e.report(e.Supplier, expenseLine("2026-03-20", "MEALS", gross, `, "tax_code": "V7"`+receipt("EUR", "tax", stated)))
	}
	try := func(name string, wantStatus int, gross, stated string) {
		t.Helper()
		if wantStatus == 201 {
			r, _ := e.Must(201, "POST", "/v1/expense-reports", line(gross, stated), "")
			if got := r["tax_amount"].(map[string]any)["amount"]; got != stated {
				t.Errorf("%s: tax: got %v, want the stated %s", name, got, stated)
			}
			return
		}
		p := e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports", line(gross, stated), "")
		if got := refusedField(p); got != "lines[0].receipt_tax[0].amount.amount" {
			t.Errorf("%s: refused field: got %s, want lines[0].receipt_tax[0].amount.amount", name, got)
		}
		detail := fmt.Sprint(p["detail"])
		if !strings.Contains(detail, "states tax of "+stated+" EUR") {
			t.Errorf("%s: detail: got %q, want the stated %s EUR", name, detail, stated)
		}
		if gross == "107.00" && !strings.Contains(detail, "is 7.00 EUR") {
			t.Errorf("%s: detail: got %q, want the calculated 7.00 EUR", name, detail)
		}
	}
	try("one unit above", 201, "107.00", "7.01")
	try("one unit below", 201, "107.00", "6.99")
	try("two units above", 422, "107.00", "7.02")
	try("two units below", 422, "107.00", "6.98")
	try("a tip in the gross", 422, "122.00", "7.00")
	e.withTaxTolerance(t, 0)
	try("no tolerance, the calculated tax", 201, "107.00", "7.00")
	try("no tolerance, one unit above", 422, "107.00", "7.01")
	e.withTaxTolerance(t, 2)
	try("two units of tolerance, two above", 201, "107.00", "7.02")
	try("two units of tolerance, three below", 422, "107.00", "6.97")
	// The tolerance is the code's: components each within it whose sum is
	// beyond it are refused naming the two totals.
	e.withTaxTolerance(t, 1)
	both := e.report(e.Supplier, expenseLine("2026-03-20", "TRAVEL", "114.98", `, "tax_code": "QC"`+receipt("EUR", "gst", "5.01", "qst", "9.99")))
	p := e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports", both, "")
	if got := refusedField(p); got != "lines[0].receipt_tax" {
		t.Errorf("each component a unit above, refused field: got %s, want lines[0].receipt_tax", got)
	}
	detail := fmt.Sprint(p["detail"])
	if !strings.Contains(detail, "states tax in all of 15.00 EUR") {
		t.Errorf("each component a unit above, detail: got %q, want the stated total 15.00 EUR", detail)
	}
	if !strings.Contains(detail, "is 14.98 EUR") {
		t.Errorf("each component a unit above, detail: got %q, want the calculated total 14.98 EUR", detail)
	}
}

// TestExpenseReceiptTaxRefused: what a receipt's tax is refused for
// names its entry; nothing is entered.
func TestExpenseReceiptTaxRefused(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	const day = "2026-03-20"
	for name, c := range map[string]struct {
		status      int
		line        string
		code, field string
	}{
		"without a tax code":                     {422, expenseLine(day, "MEALS", "107.00", receipt("EUR", "tax", "7.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax"},
		"a currency neither paid in nor kept":    {422, expenseLine(day, "MEALS", "107.00", `, "tax_code": "V7"`+receipt("USD", "tax", "7.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[0].amount.currency"},
		"a third currency on a dollar line":      {422, paidLine("USD", day, "MEALS", "107.00", `, "tax_code": "V7"`+receipt("GBP", "tax", "7.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[0].amount.currency"},
		"two currencies":                         {422, paidLine("USD", day, "TRAVEL", "114.98", `, "tax_code": "QC", "receipt_tax": [{"component": "gst", "amount": {"amount": "5.00", "currency": "USD"}}, {"component": "qst", "amount": {"amount": "8.98", "currency": "EUR"}}]`), "payables.invalid_receipt_tax", "lines[0].receipt_tax[1].amount.currency"},
		"a component twice":                      {422, expenseLine(day, "TRAVEL", "114.98", `, "tax_code": "QC"`+receipt("EUR", "gst", "5.00", "gst", "9.98")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[1].component"},
		"an amount below zero":                   {422, expenseLine(day, "MEALS", "107.00", `, "tax_code": "V7"`+receipt("EUR", "tax", "-7.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[0].amount.amount"},
		"three decimals":                         {400, expenseLine(day, "MEALS", "107.00", `, "tax_code": "V7"`+receipt("EUR", "tax", "7.001")), "request.invalid_amount", "lines[0].receipt_tax[0].amount.amount"},
		"a component the code has not":           {422, expenseLine(day, "MEALS", "107.00", `, "tax_code": "V7"`+receipt("EUR", "tax", "7.00", "gst", "0.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[1].component"},
		"a component of the code left out":       {422, expenseLine(day, "TRAVEL", "114.98", `, "tax_code": "QC"`+receipt("EUR", "gst", "5.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax"},
		"a self-assessed component":              {422, expenseLine(day, "TRAVEL", "100.00", `, "tax_code": "RC"`+receipt("EUR", "claim", "5.00")), "payables.invalid_receipt_tax", "lines[0].receipt_tax[0].component"},
		"beyond the tolerance, in dollars":       {422, paidLine("USD", day, "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("USD", "tax", "10.02")), "payables.tax_mismatch", "lines[0].receipt_tax[0].amount.amount"},
		"beyond the tolerance, in the company's": {422, paidLine("USD", day, "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("EUR", "tax", "9.02")), "payables.tax_mismatch", "lines[0].receipt_tax[0].amount.amount"},
	} {
		t.Run(name, func(t *testing.T) {
			p := e.in(t).Problem(c.status, c.code, "POST", "/v1/expense-reports", e.report(e.Supplier, c.line), "")
			if got := refusedField(p); got != c.field {
				t.Errorf("refused field: got %s, want %s", got, c.field)
			}
		})
	}
	p := e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports",
		e.report(e.Supplier, paidLine("USD", day, "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("USD", "tax", "10.02"))), "")
	if detail := fmt.Sprint(p["detail"]); !strings.Contains(detail, "10.02 USD") || !strings.Contains(detail, "is 10.00 USD") {
		t.Errorf("stated in dollars, detail: got %q, want 10.02 USD and 10.00 USD", detail)
	}
	p = e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports",
		e.report(e.Supplier, paidLine("USD", day, "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("EUR", "tax", "9.02"))), "")
	if detail := fmt.Sprint(p["detail"]); !strings.Contains(detail, "9.02 EUR") || !strings.Contains(detail, "is 9.00 EUR") {
		t.Errorf("stated in the company's currency, detail: got %q, want 9.02 EUR and 9.00 EUR", detail)
	}
	page, _ := e.Must(200, "GET", "/v1/expense-reports", "", "")
	if n := len(page["items"].([]any)); n != 0 {
		t.Errorf("reports entered: got %d, want 0", n)
	}
}

// TestExpenseReceiptTaxInAnotherCurrency: on a line paid in dollars a
// receipt's tax stated in dollars is converted once, from the amount as
// stated (9.99 USD at 0.9 is 8.99 EUR); stated in the company's
// currency it is kept as stated, not converted (9.01 EUR), and posted.
// A report whose stated tax the rates no longer bear out is refused at
// posting.
func TestExpenseReceiptTaxInAnotherCurrency(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	body := e.report(e.Supplier, paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("USD", "tax", "9.99")),
		paidLine("USD", "2026-03-20", "TRAVEL", "110.00", `, "tax_code": "R9"`+receipt("EUR", "tax", "9.01")))
	r, tag := e.Must(201, "POST", "/v1/expense-reports", body, "")
	want := "99.00 8.99 90.01 DE - 2026-03-20 tax=9.99USD tax_code_in_foreign_currency, 99.00 9.01 89.99 DE - 2026-03-20 tax=9.01EUR tax_code_in_foreign_currency"
	if got := supplyLines(r); got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	again, againTag := e.Must(201, "POST", "/v1/expense-reports", body, "")
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	entry := []string{fmt.Sprintf("%s 90.01 R9 - -", e.expense), fmt.Sprintf("%s 89.99 R9 - -", e.expense), fmt.Sprintf("%s 18.00 R9 - -", e.tax),
		fmt.Sprintf("%s -198.00 - - %s", e.ap, e.Supplier)}
	slices.Sort(entry)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, entry) {
		t.Errorf("entry lines: got %v, want %v", got, entry)
	}
	var items string
	pgtest.Scan(t, `SELECT string_agg(tax_lc || '/' || recoverable_lc, ', ') FROM ledger.tax_item WHERE journal_entry_id = $1`, []any{posted["journal_entry_id"]}, &items)
	if items != "1800/1800" {
		t.Errorf("the tax item: got %s, want 1800/1800, the two stated taxes in EUR", items)
	}
	// The tax settings now convert tax at the bank's selling rate, 0.8: the
	// calculated tax is 8.00 EUR, which the stated 9.01 EUR is not within
	// a unit of.
	e.withTaxSettings(t, config.TaxSettings{RateType: "bank_selling"})
	e.exchangeRate(t, "bank_selling", "USD", "EUR", "2026-01-01", "0.8")
	p := e.Problem(422, "payables.tax_mismatch", "POST", "/v1/expense-reports/"+id(again)+":post", "", againTag)
	if got := refusedField(p); got != "lines[1].receipt_tax[0].amount.amount" {
		t.Errorf("refused at posting, field: got %s, want lines[1].receipt_tax[0].amount.amount", got)
	}
}

// TestExpenseTaxRoundedOnce: the tax of a line paid in another currency
// is kept unrounded through its conversion and rounded once, in the
// company's currency, and the expense takes the remainder of the
// converted gross. 1.00 USD at 3.6725 holds 0.0435 USD of GST and 0.0868
// of QST: 0.16 and 0.32 EUR, where the tax rounded in dollars first, 0.04
// and 0.09, would convert to 0.15 and 0.33. The tip beside it holds
// none, and tax and expense add up to the gross converted.
func TestExpenseTaxRoundedOnce(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "3.6725")
	r, tag := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier, paidLine("USD", "2026-03-20", "MEALS", "1.00", `, "tax_code": "QC"`),
		paidLine("USD", "2026-03-20", "MEALS", "0.50", "")), "")
	if got, want := paidLines(r), "3.67 EUR 0.48 3.19 1.00 USD at 3.6725, 1.84 EUR 0.00 1.84 0.50 USD at 3.6725"; got != want {
		t.Errorf("entered: got %s, want %s", got, want)
	}
	posted, _ := e.Must(200, "POST", "/v1/expense-reports/"+id(r)+":post", "", tag)
	var items string
	pgtest.Scan(t, `SELECT string_agg(component || ' ' || tax_lc, ', ' ORDER BY component) FROM ledger.tax_item WHERE journal_entry_id = $1`,
		[]any{posted["journal_entry_id"]}, &items)
	if items != "gst 16, qst 32" {
		t.Errorf("tax items: got %s, want gst 16, qst 32", items)
	}
	entry := []string{fmt.Sprintf("%s 3.19 QC - -", e.meals), fmt.Sprintf("%s 1.84 - - -", e.meals), fmt.Sprintf("%s 0.16 QC - -", e.tax),
		fmt.Sprintf("%s 0.32 QC - -", e.tax), fmt.Sprintf("%s -5.51 - - %s", e.ap, e.Supplier)}
	slices.Sort(entry)
	if got := e.entryLines(t, posted["journal_entry_id"]); !slices.Equal(got, entry) {
		t.Errorf("entry lines: got %v, want %v", got, entry)
	}
}

// TestExpenseSupplyDatabaseFailures enters and posts a report naming a
// country and a date of supply and a receipt's tax, with each database
// statement failing in turn.
func TestExpenseSupplyDatabaseFailures(t *testing.T) {
	e := setupExpenses(t)
	inputCodes(t, e.env)
	e.exchangeRate(t, "average", "USD", "EUR", "2026-01-01", "0.9")
	h := endpoints(nil)
	lines := []gen.ExpenseReportLineCreate{
		{ExpenseDate: date("2026-04-10"), ExpenseType: "TRAVEL", Amount: gen.Money{Amount: "110.00", Currency: "USD"}, TaxCode: gen.NewOptString("R9"),
			SupplyDate: gen.NewOptDate(date("2026-03-20")), ReceiptTax: []gen.ExpenseReceiptTax{{Component: "tax", Amount: gen.Money{Amount: "9.01", Currency: "EUR"}}}},
		{ExpenseDate: date("2026-03-20"), ExpenseType: "TRAVEL", Amount: gen.Money{Amount: "100.00", Currency: "EUR"}, SupplyCountry: gen.NewOptString("AE")}}
	entered, _ := e.Must(201, "POST", "/v1/expense-reports", e.report(e.Supplier,
		paidLine("USD", "2026-04-10", "TRAVEL", "110.00", `, "tax_code": "R9", "supply_date": "2026-03-20"`+receipt("EUR", "tax", "9.01")),
		expenseLine("2026-03-20", "TRAVEL", "100.00", `, "supply_country": "AE"`)), "")
	u := uuid.MustParse(id(entered))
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
