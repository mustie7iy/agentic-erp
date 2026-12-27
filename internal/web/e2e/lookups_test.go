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

// The forms' pick lists (product owner 2026-12-27, ADR-0087) in a browser
// against the real API: an expense report entered without typing a code,
// its employee, its currencies, its expense type and its cost center
// picked from the lists their fields offer, which are the entries the
// API's lookup answers.

// pickExpenses is company 2000 with its expense type, a cost center
// named for travel and an employee with a name, for an accountant who
// holds the lookup's two permissions and no read of the cost centers'
// or the configuration's own.
func pickExpenses(t *testing.T) fixture.Env {
	t.Helper()
	f := fixture.NewWith(t, nil, expenseTypes, append([]string{"tenancy.org.read", "payables.expense.read", "payables.expense.write",
		"lookup.code.read", "lookup.party.read", "ledger.rate.read", "ledger.rate.maintain"}, fixture.InvoicePermissions...)...)
	f.CostCenterFrom(t, f.DE, "CC-TRAVEL", "2026-01-01", nil)
	f.CostCenterFrom(t, f.DE, "CC-OFFICE", "2026-01-01", nil)
	pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'Dana Fieldwork', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, f.Supplier)
	return f
}

// sameAsTheOperation holds the options under the selector, the empty
// choice aside, against the entries the API's lookup answers at the
// path: the same codes in the same order, each shown with its name.
func sameAsTheOperation(t *testing.T, ctx context.Context, s stack, f fixture.Env, selector, path string) {
	t.Helper()
	var want []string
	for _, e := range apiItems(t, s, f.Tenant.Human, path) {
		label := fmt.Sprint(e["code"])
		if e["name"] != e["code"] {
			label += " " + fmt.Sprint(e["name"])
		}
		want = append(want, fmt.Sprintf("%v=%s", e["code"], label))
	}
	if len(want) == 0 {
		t.Fatalf("%s: the API answers no entry, want some to compare", path)
	}
	var got string
	pgtest.Eventually(t, 20*time.Second, func() bool {
		listed, err := chromedp.Run(ctx, chromedp.Evaluate[string](fmt.Sprintf(
			`Array.from(document.querySelectorAll(%q)).filter(o => o.value !== "").map(o => o.value + "=" + o.label).join('|')`, selector)))
		got = listed
		return err == nil && got == strings.Join(want, "|")
	}, "%s offers other entries than %s answers (%s): %s", selector, path, strings.Join(want, "|"), lastSeen{&got})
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
// employee by the start of the name, the line's expense type from its
// drop-down, the currency the line was paid in by the start of its code
// and the line's cost center by the start of its name, each from the
// list the field offers, typing no code; and sends the report, which the
// API holds with the employee, the type, the currency and the cost
// center picked. Each list offers what the API's lookup answers for it.
// The form passes axe with its lists.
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
	de := "legal_entity_id=" + f.DE.String()
	holdsValue(t, desk, "expense-currency", "EUR")
	sameAsTheOperation(t, desk, s, f, "#expense-currency option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#expense-currencies option", "/v1/lookups/currency?page_size=500")
	sameAsTheOperation(t, desk, s, f, "#expense-line-1-exp_type option", "/v1/lookups/expense_type?page_size=500&"+de)
	sameAsTheOperation(t, desk, s, f, "#expense-line-1-exp_tax option", "/v1/lookups/input_tax_code?page_size=500&"+de)
	pick(t, desk, "expense-employee", "expense-employee-list", "dana", "BP90000001", "BP90000001 Dana Fieldwork")
	sameAsTheOperation(t, desk, s, f, "#expense-employee-list option", "/v1/lookups/employee?page_size=20&q=dana")
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#expense-text"), "Customer visit, Dubai"),
		chromedp.SetValue(chromedp.CSS("#expense-line-1-exp_date"), "2026-03-10"),
		chromedp.SetValue(chromedp.CSS("#expense-line-1-exp_type"), "TRAVEL"),
		chromedp.SendKeys(chromedp.CSS("#expense-line-1-exp_amount"), "1000.00")); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, desk, "expense-line-1-exp_type", "TRAVEL")
	pick(t, desk, "expense-line-1-exp_currency", "expense-currencies", "ae", "AED", "AED UAE dirham")
	pick(t, desk, "expense-line-1-exp_center", "expense-line-1-exp_center-list", "cost center t", "CC-TRAVEL", "CC-TRAVEL Cost center CC-TRAVEL")
	sameAsTheOperation(t, desk, s, f, "#expense-line-1-exp_center-list option", "/v1/lookups/cost_center?page_size=20&q=cost+center+t&"+de)
	for _, id := range []string{"expense-employee", "expense-currency", "expense-line-1-exp_type", "expense-line-1-exp_tax", "expense-line-1-exp_currency",
		"expense-line-1-exp_center"} {
		mode, err := chromedp.Run(desk, chromedp.Evaluate[string](fmt.Sprintf(`document.getElementById(%q).dataset.erpPick || ""`, id)))
		if err != nil || (mode != "search" && mode != "list") {
			t.Errorf("%s: got the field's pick %q (%v), want a list or a search: no code is typed on this form", id, mode, err)
		}
	}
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
	if got, want := fmt.Sprintf("%v %v %v %v %v", report["employee_number"], line["expense_type"], line["paid_amount"], line["cost_center_code"], report["gross_amount"]),
		"BP90000001 TRAVEL map[amount:1000.00 currency:AED] CC-TRAVEL map[amount:250.00 currency:EUR]"; got != want {
		t.Errorf("the API holds %q, want %q", got, want)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
