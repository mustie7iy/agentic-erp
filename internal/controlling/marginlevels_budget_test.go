package controlling_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
)

// TestMarginLevelReportBudget holds a company's margin levels of a year to
// the week 3 budget of a report read (p95 3 s) at the margin report's
// volume (TestMarginReportBudget): 5,000 accounts with 360,000 period
// balances and 100 queued entries, grouped as revenue and cost of goods
// sold closing contribution margin I.
func TestMarginLevelReportBudget(t *testing.T) {
	nfr.Measure(t)
	p := setup(t)
	marginBudgetData(t, p)
	p.nameCostOfSales(t, `[{"chart": "2000", "cost_of_sales_accounts": [{"from": "E0", "to": "EZ"}], "account_groups": [
		{"code": "REVENUE", "name": "Revenue", "accounts": [{"from": "400000"}, {"from": "R0", "to": "RZ"}]},
		{"code": "COGS", "name": "Cost of goods sold", "accounts": [{"from": "E0", "to": "EZ"}], "level": {"code": "CM1", "name": "Contribution margin I"}}]}]`)
	var times []time.Duration
	for range 10 {
		start := time.Now()
		got := p.levels(t, "&fiscal_period_to=12")
		times = append(times, time.Since(start))
		// As the margin report's totals (TestMarginReportBudget).
		want := []string{"REVENUE Revenue true", "594100.00 EUR", "COGS Cost of goods sold false", "354000.00 EUR", "= CM1 Contribution margin I: 240100.00 EUR"}
		lines := strings.Join(got, "\n")
		for _, w := range want {
			if !strings.Contains(lines, w) {
				t.Fatalf("got %s, want it to hold %q", lines, w)
			}
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("margin levels of 5,000 accounts over 360,000 balances and 100 queued entries: median %v, p95 %v", times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}

// TestMarginLevelReportComparedBudget holds the same margin levels compared
// with the year before (V165) to the same budget: the year before's
// balances (marginBudgetData writes 2024 to 2026) read in the same
// statement.
func TestMarginLevelReportComparedBudget(t *testing.T) {
	nfr.Measure(t)
	p := setup(t)
	marginBudgetData(t, p)
	p.nameCostOfSales(t, `[{"chart": "2000", "cost_of_sales_accounts": [{"from": "E0", "to": "EZ"}], "account_groups": [
		{"code": "REVENUE", "name": "Revenue", "accounts": [{"from": "400000"}, {"from": "R0", "to": "RZ"}]},
		{"code": "COGS", "name": "Cost of goods sold", "accounts": [{"from": "E0", "to": "EZ"}], "level": {"code": "CM1", "name": "Contribution margin I"}}]}]`)
	var times []time.Duration
	for range 10 {
		start := time.Now()
		got := p.compared(t, "&compare_with=previous_year&fiscal_period_to=12")
		times = append(times, time.Since(start))
		// The year before's balances are the year's, without its queued
		// entries.
		if !strings.HasPrefix(got[1], "REVENUE: 594100.00, was ") || !strings.HasPrefix(got[3], "CM1: 240100.00, was ") {
			t.Fatalf("got %s, want the year's revenue and contribution margin I beside the year before's", strings.Join(got, "\n"))
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("margin levels compared with the year before, 5,000 accounts over 360,000 balances and 100 queued entries: median %v, p95 %v", times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}
