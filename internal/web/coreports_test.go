package web

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// coReportData is what coReportStack's tenant holds.
type coReportData struct {
	f        fixture.Env
	c        fixture.Centers
	plan     uuid.UUID    // version PLAN: 1,000.00 of account 520000 on center 1000 in March 2026
	forecast uuid.UUID    // version FORECAST: 1,200.00 of the same line
	reader   pgtest.Actor // may read plans, centers, the ledger, accounts, the margin and the profitability
	planner  pgtest.Actor // may read plans alone
}

// coReportStack is the workspace in front of a configured tenant whose
// company 2000 has its centers, two plan versions of 2026 and an actual
// cost of 300.00 on account 520000, center 1000, posted on 10 March 2026.
func coReportStack(t *testing.T) (*stack, *coReportData) {
	t.Helper()
	d := &coReportData{}
	// The tenant's human is given the centers' and the plans' permissions
	// by the fixture.
	perms := []string{permReadEntries, permReadAccounts, permCoReportMargin, permCoReportProfitability, "sales.billing.read", "ledger.entry.post"}
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		d.f, d.c = f, f.CostCenters(t, nil)
		office := f.Account(t, "2000", "520000")
		d.plan = f.Plan(t, "PLAN", f.DE, 2026, "B1", fixture.PlanLine(d.c.Admin, false, office, 3, "1000.00", "EUR"))
		d.forecast = f.Plan(t, "FORECAST", f.DE, 2026, "B1", fixture.PlanLine(d.c.Admin, false, office, 3, "1200.00", "EUR"))
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-10", "posting_date": "2026-03-10",
			"currency": "EUR", "lines": [{"account_id": %q, "cost_center_id": %q, "amount": {"amount": "300.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-300.00", "currency": "EUR"}}]}`, f.DE, office, d.c.Admin, f.Account(t, "2000", "100000")), "")
		d.reader = roleHolder(t, f, "reader", append(perms[:5:5], permReadPlans, permReadCenters, permReadCompanies)...)
		d.planner = roleHolder(t, f, "planner", permReadPlans, permReadCompanies)
	}})
	return s, d
}

// TestCoReportsAgainstTheAPI: a controller reads the management reports
// of company 2000 in 2026 against the real API: plan against actual of
// center 1000 (1,000.00 planned, 300.00 posted), the comparison of PLAN
// with FORECAST (200.00 more), the center's March balance, the margin and
// the profitability; each page calls only the operations its inventory
// lists. A person who may read plans alone is refused the margin by the
// API.
func TestCoReportsAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s, d := coReportStack(t)
	b := s.as(d.reader)
	rec := recordCalls(t, s)
	q := "?legal_entity_id=" + d.f.DE.String() + "&fiscal_year=2026"
	for _, tc := range []struct {
		route, path string
		want        []string
	}{
		{"GET /plan-actual", "/plan-actual" + q + "&plan_category_id=" + d.plan.String(), []string{"1000", "520000", "1,000.00 EUR", "300.00 EUR", "(700.00) EUR"}},
		{"GET /plan-actual/profit-centers", "/plan-actual/profit-centers" + q, []string{"Plan/actual"}},
		{"GET /plan-comparison", "/plan-comparison" + q + "&plan_category_id=" + d.plan.String() + "&compare_plan_category_id=" + d.forecast.String(),
			[]string{"1000", "1,000.00 EUR", "1,200.00 EUR", "200.00 EUR"}},
		{"GET /plan-comparison/profit-centers", "/plan-comparison/profit-centers" + q, []string{"Plan comparison"}},
		{"GET /plan-comparison/accounts", "/plan-comparison/accounts" + q + "&account=520000", []string{"Plan comparison"}},
		{"GET /center-balances", "/center-balances" + q + "&account=520000", []string{"3 1000 520000", "300.00 EUR"}},
		{"GET /center-balances/profit-centers", "/center-balances/profit-centers" + q, []string{"PC1"}},
		{"GET /margin-report", "/margin-report" + q, []string{"Margin"}},
		{"GET /profitability", "/profitability" + q, []string{"Profitability"}},
		{"GET /segment-margin", "/segment-margin" + q, []string{"Contribution margin by segment"}},
		{"GET /margin-levels", "/margin-levels" + q, []string{"Margin levels", "Period result"}},
	} {
		r := b.get(tc.path)
		status(t, tc.path, r, http.StatusOK)
		holds(t, tc.path, r.page(t).mainText(), tc.want...)
		inventoried(t, tc.route, rec.take())
	}
	status(t, "the margin for a planner", s.as(d.planner).get("/margin-report"+q), http.StatusForbidden)
}
