package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The forms' pick lists (product owner 2026-12-27, ADR-0087; lane lk0) in
// a browser against the real API: an expense report entered by picking
// its employee, its currencies and its cost center from the lists their
// fields offer, each found by typing the start of a name or of a code.

// pickExpenses is company 2000 with its expense type, a cost center
// named for travel and an employee with a name, for an accountant who
// may read the lists the form offers.
func pickExpenses(t *testing.T) fixture.Env {
	t.Helper()
	f := fixture.NewWith(t, nil, expenseTypes, append([]string{"tenancy.org.read", "payables.expense.read", "payables.expense.write",
		"partner.supplier.read", "ledger.rate.read", "ledger.rate.maintain"}, fixture.InvoicePermissions...)...)
	f.CostCenterFrom(t, f.DE, "CC-TRAVEL", "2026-01-01", nil)
	f.CostCenterFrom(t, f.DE, "CC-OFFICE", "2026-01-01", nil)
	pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'Dana Fieldwork', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, f.Supplier)
	return f
}

// offered waits until the list with the id offers the value, shown with
// the words.
func offered(t *testing.T, ctx context.Context, list, value, words string) {
	t.Helper()
	var got string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		listed, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(
			`Array.from(document.querySelectorAll('#%s option')).map(o => o.value + "=" + o.label).join('|')`, list)))
		got = listed
		return err == nil && strings.Contains("|"+got+"|", "|"+value+"="+words+"|")
	}, "the list %s did not offer %s as %q: %s", list, value, words, lastSeen{&got})
}

// pick types the text in the field as a person does and waits for the
// field's list to offer the value under the words; then it takes the
// offer as the browser's own list does when a person chooses it there:
// the option's value becomes the field's, with an input event. Headless
// Chrome draws no suggestion list to press keys in, so the choosing
// itself is the browser's, not tested here.
func pick(t *testing.T, ctx context.Context, id, list, typed, value, words string) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Focus(chromedp.CSS("#"+id)), chromedp.SendKeys(chromedp.CSS("#"+id), typed)); err != nil {
		t.Fatal(err)
	}
	offered(t, ctx, list, value, words)
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](fmt.Sprintf(`(() => {
		const field = document.getElementById(%q);
		const option = Array.from(field.list.options).find(o => o.value === %q);
		field.value = option.value;
		field.dispatchEvent(new InputEvent("input", {bubbles: true, inputType: "insertReplacementText"}));
	})()`, id, value))); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, ctx, id, value)
}

// holdsValue waits until the field holds the value.
func holdsValue(t *testing.T, ctx context.Context, id, value string) {
	t.Helper()
	var got string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		held, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(`document.getElementById(%q).value`, id)))
		got = held
		return err == nil && got == value
	}, "the field %s does not hold %s: %s", id, value, lastSeen{&got})
}

// TestExpensePickListsInTheBrowser: the accountant opens the form for
// company 2000, whose currency the drop-down already holds; picks the
// employee by the start of the name, the currency a line was paid in by
// the start of its code and the line's cost center by the start of its
// name, each from the list the field offers; and sends the report, which
// the API holds with the employee, the currency and the cost center
// picked. The form passes axe with its lists.
func TestExpensePickListsInTheBrowser(t *testing.T) {
	f := pickExpenses(t)
	f.Must(201, "POST", "/v1/exchange-rates",
		`{"rate_type": "average", "from_currency": "AED", "to_currency": "EUR", "valid_from": "2026-01-01", "rate": "0.25", "source": "ECB"}`, "")
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+ui.NewExpensePath+"?"+ui.FieldCompany+"="+f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#expense-submit"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	holdsValue(t, desk, "expense-currency", "EUR")
	pick(t, desk, "expense-employee", "expense-employee-list", "dana", "BP90000001", "BP90000001 Dana Fieldwork")
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#expense-text"), "Customer visit, Dubai"),
		chromedp.SetValue(chromedp.CSS("#expense-line-1-exp_date"), "2026-03-10"),
		chromedp.SendKeys(chromedp.CSS("#expense-line-1-exp_type"), "TRAVEL"),
		chromedp.SendKeys(chromedp.CSS("#expense-line-1-exp_amount"), "1000.00")); err != nil {
		t.Fatal(err)
	}
	pick(t, desk, "expense-line-1-exp_currency", "expense-currencies", "ae", "AED", "AED")
	pick(t, desk, "expense-line-1-exp_center", "expense-line-1-exp_center-list", "cost center t", "CC-TRAVEL", "CC-TRAVEL Cost center CC-TRAVEL")
	if err := chromedp.Do(desk, chromedp.Evaluate[chromedp.Void](`document.querySelector('#expense-submit').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#expense-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=created", "The expense report is entered")
	report := dubaiReport(t, s, f)
	if report == nil {
		t.Fatal("the API holds no report")
	}
	line := report["lines"].([]any)[0].(map[string]any)
	if got, want := fmt.Sprintf("%v %v %v %v", report["employee_number"], line["paid_amount"], line["cost_center_code"], report["gross_amount"]),
		"BP90000001 map[amount:1000.00 currency:AED] CC-TRAVEL map[amount:250.00 currency:EUR]"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
