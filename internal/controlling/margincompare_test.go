package controlling_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The margin levels compared with the year before and with a plan (V165,
// ADR-0075 As built V165), on the margined tenant with levelSection.

// compared reads the company's 2026 margin levels with a comparison as
// lines: what was compared, each line as "code: amount, was comparison,
// variance (percent)", then the comparison's not_grouped and result.
func (p plan) compared(t *testing.T, query string) []string {
	t.Helper()
	r, _ := p.Must(200, "GET", "/v1/margin-level-report?legal_entity_id="+p.DE.String()+"&fiscal_year=2026"+query, "", "")
	amount := func(v any) any { return v.(map[string]any)["amount"] }
	c := r["comparison"].(map[string]any)
	out := []string{fmt.Sprintf("%v %v %v %v %v", c["basis"], c["fiscal_year"], c["plan_category_code"], c["plan_category_name"], c["plan_centers"])}
	for _, l := range r["lines"].([]any) {
		line := l.(map[string]any)
		percent := "none"
		if v, ok := line["variance_percent"]; ok {
			percent = fmt.Sprint(v, "%")
		}
		out = append(out, fmt.Sprintf("%v: %v, was %v, variance %v (%s)", line["code"], amount(line["amount"]), amount(line["comparison_amount"]),
			amount(line["variance"]), percent))
	}
	return append(out, fmt.Sprintf("was: not grouped %v, result %v", amount(c["not_grouped"]), amount(c["period_result"])))
}

// TestMarginLevelReportComparedWithPreviousYear: the same periods of the
// year before, read as the year's own figures, beside each line; a line
// without a report figure the year before has no percent.
func TestMarginLevelReportComparedWithPreviousYear(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	fixture.Project(t)
	// 2025's figures are May 2026's (revenue 100, materials 60), as the
	// projector would have kept them; the fixture sets up 2026 alone.
	pgtest.Exec(t, `INSERT INTO ledger.period_balance (tenant_id, ledger_id, legal_entity_id, account_id, fiscal_year, fiscal_period, currency_tc,
			debit_tc, credit_tc, debit_lc, credit_lc, debit_gc, credit_gc)
		SELECT tenant_id, ledger_id, legal_entity_id, account_id, 2025, fiscal_period, currency_tc, debit_tc, credit_tc, debit_lc, credit_lc, debit_gc, credit_gc
		FROM ledger.period_balance WHERE tenant_id = $1 AND fiscal_year = 2026 AND fiscal_period = 5`, m.Tenant.ID)
	wantList(t, "the year against the year before", m.compared(t, "&compare_with=previous_year"), []string{"previous_year 2025 <nil> <nil> <nil>",
		"REVENUE: 200.00, was 100.00, variance 100.00 (100.00%)",
		"COGS: 100.00, was 60.00, variance 40.00 (66.67%)",
		"CM1: 100.00, was 40.00, variance 60.00 (150.00%)",
		"WAGES: 7.00, was 0.00, variance 7.00 (none)",
		"CM2: 93.00, was 40.00, variance 53.00 (132.50%)",
		"was: not grouped 0.00, result 40.00"})
	wantList(t, "June against June before", m.compared(t, "&compare_with=previous_year&fiscal_period_from=6&fiscal_period_to=6")[1:3], []string{
		"REVENUE: 100.00, was 0.00, variance 100.00 (none)", "COGS: 40.00, was 0.00, variance 40.00 (none)"})
}

// TestMarginLevelReportComparedWithPlan: a plan category's current plan of
// the year and periods, one kind of its lines at a time, credit plan
// amounts as revenue; a plan line outside the periods does not count.
func TestMarginLevelReportComparedWithPlan(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	cat := m.category(t, "BUDGET")
	m.batch(t, cat, "b1", pcLine(m.c.Profit, m.revenue, 5, "-150.00"), pcLine(m.pc2, m.revenue, 6, "-30.00"), pcLine(m.c.Profit, m.materials, 5, "80.00"),
		pcLine(m.c.Profit, m.revenue, 8, "-1000.00"), line(m.c.Admin, m.materials, 5, "999.00"), acctLine(m.wages, 6, "5.00"))
	query := "&compare_with=plan&fiscal_period_to=6&plan_category_id=" + cat + "&plan_centers="
	wantList(t, "the profit centers' plan", m.compared(t, query+"profit"), []string{"plan 2026 BUDGET Category BUDGET profit",
		"REVENUE: 200.00, was 180.00, variance 20.00 (11.11%)",
		"COGS: 100.00, was 80.00, variance 20.00 (25.00%)",
		"CM1: 100.00, was 100.00, variance 0.00 (0.00%)",
		"WAGES: 7.00, was 0.00, variance 7.00 (none)",
		"CM2: 93.00, was 100.00, variance -7.00 (-7.00%)",
		"was: not grouped 0.00, result 100.00"})
	wantList(t, "the cost centers' plan", m.compared(t, query+"cost")[1:], []string{
		"REVENUE: 200.00, was 0.00, variance 200.00 (none)",
		"COGS: 100.00, was 999.00, variance -899.00 (-89.99%)",
		"CM1: 100.00, was -999.00, variance 1099.00 (110.01%)",
		"WAGES: 7.00, was 0.00, variance 7.00 (none)",
		"CM2: 93.00, was -999.00, variance 1092.00 (109.31%)",
		"was: not grouped 0.00, result -999.00"})
	wantList(t, "the plan without a center", m.compared(t, query+"account")[4:], []string{
		"WAGES: 7.00, was 5.00, variance 2.00 (40.00%)",
		"CM2: 93.00, was -5.00, variance 98.00 (1960.00%)",
		"was: not grouped 0.00, result -5.00"})
	m.batch(t, cat, "b2", pcLine(m.c.Profit, m.revenue, 5, "-200.00"))
	want(t, "a line replaced by a later batch", m.compared(t, query+"profit")[1], "REVENUE: 200.00, was 230.00, variance -30.00 (-13.04%)")
}

// TestMarginLevelReportComparisonRefusals: an unknown basis, a plan's
// parameters missing or given without a plan, an unknown kind of plan
// line or category, and a plan to a reader who may not read plans, who may
// still compare with the year before.
func TestMarginLevelReportComparisonRefusals(t *testing.T) {
	m := setupMargined(t)
	cat := m.category(t, "BUDGET")
	path := "/v1/margin-level-report?fiscal_year=2026&legal_entity_id=" + m.DE.String()
	for name, c := range map[string]struct{ query, field string }{
		"an unknown basis":                  {"&compare_with=forecast", "compare_with"},
		"a plan without a category":         {"&compare_with=plan&plan_centers=profit", "plan_category_id"},
		"a plan without a kind of line":     {"&compare_with=plan&plan_category_id=" + cat, "plan_centers"},
		"a category with the year before":   {"&compare_with=previous_year&plan_category_id=" + cat, "plan_category_id"},
		"a kind of line without a plan":     {"&plan_centers=cost", "plan_centers"},
		"an unknown kind of line":           {"&compare_with=plan&plan_centers=order&plan_category_id=" + cat, "plan_centers"},
		"a category without any comparison": {"&plan_category_id=" + cat, "plan_category_id"},
		"a plan with neither":               {"&compare_with=plan", "plan_category_id plan_centers"},
		"the year before with both":         {"&compare_with=previous_year&plan_centers=cost&plan_category_id=" + cat, "plan_category_id plan_centers"},
	} {
		t.Run(name, func(t *testing.T) {
			p := m.Problem(400, "request.invalid_parameter", "GET", path+c.query, "", "")
			var fields []string
			for _, e := range p["errors"].([]any) {
				fields = append(fields, e.(map[string]any)["field"].(string))
			}
			want(t, "the fields refused, in order", strings.Join(fields, " "), c.field)
		})
	}
	p := m.Problem(422, "request.reference_not_found", "GET", path+"&compare_with=plan&plan_centers=profit&plan_category_id="+uuid.NewString(), "", "")
	want(t, "the unknown category's field", p["errors"].([]any)[0].(map[string]any)["field"], any("plan_category_id"))
	pgtest.Exec(t, `DELETE FROM identity.role_permission WHERE tenant_id = $1 AND permission_code = 'controlling.plan.read'`, m.Tenant.ID)
	m.Problem(403, "identity.permission_missing", "GET", path+"&compare_with=plan&plan_centers=profit&plan_category_id="+cat, "", "")
	m.Must(200, "GET", path+"&compare_with=previous_year", "", "")
}

// TestMarginLevelComparisonDatabaseFailures: every statement of a read
// compared with a plan, and with the year before, failing in turn fails
// it.
func TestMarginLevelComparisonDatabaseFailures(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	cat := uuid.MustParse(m.category(t, "BUDGET"))
	m.batch(t, cat.String(), "b1", pcLine(m.c.Profit, m.revenue, 5, "-150.00"))
	h := endpoints(t)
	for name, params := range map[string]gen.GetMarginLevelReportParams{
		"a plan": {LegalEntityID: m.DE, FiscalYear: 2026, CompareWith: gen.NewOptString("plan"), PlanCategoryID: gen.NewOptUUID(cat),
			PlanCenters: gen.NewOptString("profit")},
		"the year before": {LegalEntityID: m.DE, FiscalYear: 2026, CompareWith: gen.NewOptString("previous_year")},
	} {
		t.Run(name, func(t *testing.T) {
			apitest.EveryFailure(t, m.Tenant, m.Tenant.Human, "margin levels compared with "+name, func(ctx context.Context) error {
				_, err := h.GetMarginLevelReport(ctx, params)
				return err
			})
		})
	}
}

// TestMarginLevelReportComparedIsExactOrFails: a variance beyond what an
// amount holds fails the read; it is never shown wrapped.
func TestMarginLevelReportComparedIsExactOrFails(t *testing.T) {
	m := setupMargined(t)
	m.nameCostOfSales(t, levelSection)
	fixture.Project(t)
	// The year's revenue 9e18 and the year before's -9e18: each fits, their
	// difference does not.
	pgtest.Exec(t, `UPDATE ledger.period_balance SET credit_lc = 9000000000000000000 WHERE tenant_id = $1 AND account_id = $2 AND fiscal_year = 2026 AND fiscal_period = 5`,
		m.Tenant.ID, m.revenue)
	pgtest.Exec(t, `INSERT INTO ledger.period_balance (tenant_id, ledger_id, legal_entity_id, account_id, fiscal_year, fiscal_period, currency_tc, debit_lc)
		SELECT tenant_id, ledger_id, legal_entity_id, account_id, 2025, 5, currency_tc, 9000000000000000000
		FROM ledger.period_balance WHERE tenant_id = $1 AND account_id = $2 AND fiscal_year = 2026 AND fiscal_period = 5`, m.Tenant.ID, m.revenue)
	h := endpoints(t)
	err := apitest.InRequest(t, m.Tenant, m.Tenant.Human, func(ctx context.Context) error {
		_, err := h.GetMarginLevelReport(ctx, gen.GetMarginLevelReportParams{LegalEntityID: m.DE, FiscalYear: 2026, CompareWith: gen.NewOptString("previous_year")})
		return err
	})
	if !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("a variance that does not fit: got %v, want money.ErrOverflow", err)
	}
}
