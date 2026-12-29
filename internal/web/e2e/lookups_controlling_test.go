package e2e

import (
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// The pick lists of the Controlling screens (lookup roll-out, wave 3,
// lane lc; ADR-0087) in a browser against the real API, on the lane's
// two busiest forms: an allocation cycle created and plan lines entered
// without typing the code of a cost center, an account, a fiscal year
// or a period.

// pickControlling is the fixture's company 2000 with its cost centers
// (fixture.CostCenters), for a controller who sets up cycles and plans
// and reads the lists through the lookup.
func pickControlling(t *testing.T) (fixture.Env, fixture.Centers) {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read", "controlling.allocation.read", "controlling.allocation.write",
		"controlling.plan.read", "controlling.plan.write"}, lookupPermissions...)...)
	return f, f.CostCenters(t, nil)
}

// TestAllocationCyclePickListsInTheBrowser: the controller creates a
// distribution cycle of company 2000: the sender and the receiver found
// by the start of their codes, each from the list its field offers,
// which is the lookup's answer for the company's cost centers; the
// cycle is created, and the API holds it with the cost centers picked.
// The form passes axe with its lists.
func TestAllocationCyclePickListsInTheBrowser(t *testing.T) {
	f, c := pickControlling(t)
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/allocation-cycles/new?legal_entity_id="+f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#alloc-cycle-form"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	picksOnly(t, desk, "alloc-cycle-sender", "alloc-cycle-account", "line-1-receiver")
	typedIn(t, desk, "alloc-cycle-code", "SHARED")
	typedIn(t, desk, "alloc-cycle-name", "Shared services")
	pickCode(t, desk, "alloc-cycle-sender", "10", "1000")
	pickCode(t, desk, "line-1-receiver", "20", "2000")
	typedIn(t, desk, "line-1-percentage", "100")
	refocus(t, desk)
	audit(t, desk, src, "en", "ltr", 1280)
	send(t, desk, "alloc-cycle-form")
	waitForText(t, desk, "?done=created", "The cycle was created.")
	cycles := apiItems(t, s, f.Tenant.Human, "/v1/allocation-cycles?legal_entity_id="+f.DE.String())
	if len(cycles) != 1 || cycles[0]["sender_cost_center_id"] != c.Admin.String() {
		t.Fatalf("the cycle: got %v, want one sent by the cost center picked, %s", cycles, c.Admin)
	}
	if receivers, _ := cycles[0]["receivers"].([]any); len(receivers) != 1 || receivers[0].(map[string]any)["cost_center_id"] != c.Sales.String() {
		t.Errorf("the cycle's receivers: got %v, want the cost center picked, %s", cycles[0]["receivers"], c.Sales)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}

// TestPlanBatchPickListsInTheBrowser: the controller enters a line of
// plan version PLAN for company 2000: the fiscal year a drop-down of
// what the API's lookup answers for the company, the line's cost center
// and account found by the start of their codes in the company's lists,
// its period taken from the drop-down of the company's period numbers;
// the batch is applied, and the API holds the line with the cost
// center, the account and the period picked. The form passes axe with
// its lists.
func TestPlanBatchPickListsInTheBrowser(t *testing.T) {
	f, c := pickControlling(t)
	expense := f.Account(t, "2000", "610000")
	plan := f.Plan(t, "PLAN", f.DE, 2026, "seed-plan", fixture.PlanLine(c.Sales, false, expense, 1, "40.00", "EUR"))
	s := stackFor(t, f.Tenant, f.Approver)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	desk, console := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/plan-lines/new?legal_entity_id="+f.DE.String()+"&plan_category_id="+plan.String()),
		chromedp.WaitVisible(chromedp.CSS("#costplan-batch-form"))); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	const line = "costplan-line-1-line_"
	picksOnly(t, desk, "costplan-batch-year", line+"cost_center", line+"profit_center", line+"account", line+"period")
	sameAsTheOperation(t, desk, s, f, "#costplan-batch-year option", "/v1/lookups/fiscal_year?page_size=500&legal_entity_id="+f.DE.String())
	pickCode(t, desk, line+"cost_center", "10", "1000")
	pickCode(t, desk, line+"account", "61", "610000")
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#costplan-batch-year"), "2026"),
		chromedp.SetValue(chromedp.CSS("#"+line+"period"), "3")); err != nil {
		t.Fatal(err)
	}
	holdsValue(t, desk, line+"period", "3")
	typedIn(t, desk, line+"amount", "250.00")
	refocus(t, desk)
	audit(t, desk, src, "en", "ltr", 1280)
	send(t, desk, "costplan-batch-form")
	waitForText(t, desk, "done=applied", "The batch was applied")
	lines := apiItems(t, s, f.Tenant.Human, "/v1/plan-lines?legal_entity_id="+f.DE.String()+"&plan_category_id="+plan.String()+
		"&fiscal_year=2026&cost_center_id="+c.Admin.String())
	if len(lines) != 1 || lines[0]["account_id"] != expense.String() || lines[0]["fiscal_period"] != float64(3) {
		t.Errorf("the plan lines of the cost center picked: got %v, want one on account %s in period 3", lines, expense)
	}
	for _, e := range console.errors() {
		t.Errorf("console: %s", e)
	}
}
