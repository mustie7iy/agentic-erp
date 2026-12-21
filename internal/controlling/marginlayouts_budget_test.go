package controlling_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// budgetLevels are the margin levels the budgets of the layouts read:
// revenue and cost of goods sold closing contribution margin I
// (TestMarginLevelReportBudget).
const budgetLevels = `[{"chart": "2000", "cost_of_sales_accounts": [{"from": "E0", "to": "EZ"}], "account_groups": [
	{"code": "REVENUE", "name": "Revenue", "accounts": [{"from": "400000"}, {"from": "R0", "to": "RZ"}]},
	{"code": "COGS", "name": "Cost of goods sold", "accounts": [{"from": "E0", "to": "EZ"}], "level": {"code": "CM1", "name": "Contribution margin I"}}]}]`

// TestSegmentMarginLevelReportBudget holds a company's margin levels by
// profitability segment (V164) of a year to the week 3 budget of a report
// read (p95 3 s) at the segment margin report's volume
// (TestSegmentMarginReportBudget: 21,000 segments over 1,008,000 segment
// balances, the margin report's 360,000 period balances and 100 queued
// entries). The first page of 100 segments is read; every page adds up
// every segment and the company.
func TestSegmentMarginLevelReportBudget(t *testing.T) {
	nfr.Measure(t)
	p := setupWith(t, nil, "controlling.profitability.read")
	marginBudgetData(t, p)
	segmentBudgetData(t, p)
	p.nameCostOfSales(t, budgetLevels)
	measureLayout(t, "margin levels by segment, a page of 100 of 21,000 segments over 1,008,000 segment balances, 360,000 period balances and 100 queued entries",
		func() []string { return p.segmentLevels(t, p.DE, "&fiscal_period_to=12&page_size=100") })
}

// TestHierarchyMarginLevelReportBudget holds a company's margin levels by
// hierarchy node (V164) to the same budget at the margin report's volume
// (TestMarginReportBudget: 100 profit centers over 360,000 balances by
// account and 360,000 by assignment, 100 queued entries), in a hierarchy
// of a root, 10 inner nodes and 100 leaves, a profit center at each leaf.
// A page of 100 nodes is read; every page adds up every node below the one
// asked for.
func TestHierarchyMarginLevelReportBudget(t *testing.T) {
	nfr.Measure(t)
	p := setup(t)
	marginBudgetData(t, p)
	p.nameCostOfSales(t, budgetLevels)
	h, root := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy (tenant_id, id, kind, code, name, is_standard, created_by, updated_by)
		VALUES ($1, $2, 'profit_center', 'BUDGET', 'Budget', false, $3, $3)`, p.Tenant.ID, h, p.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy_node (tenant_id, id, hierarchy_id, parent_id, code, name, position, created_by, updated_by)
		VALUES ($1, $2, $3, NULL, 'ROOT', 'Root', 0, $4, $4)`, p.Tenant.ID, root, h, p.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO ledger.hierarchy_node (tenant_id, id, hierarchy_id, parent_id, code, name, position, created_by, updated_by)
		SELECT $1, gen_random_uuid(), $2, $3, 'G' || g, 'Group ' || g, g, $4, $4 FROM generate_series(1, 10) g`, p.Tenant.ID, h, root, p.Tenant.Human.ID)
	pgtest.Exec(t, `WITH leaf AS (
			INSERT INTO ledger.hierarchy_node (tenant_id, id, hierarchy_id, parent_id, code, name, position, created_by, updated_by)
			SELECT $1, gen_random_uuid(), $2, g.id, 'L' || n, 'Leaf ' || n, n, $3, $3
			FROM generate_series(1, 100) n JOIN ledger.hierarchy_node g ON g.tenant_id = $1 AND g.hierarchy_id = $2 AND g.code = 'G' || ((n - 1) / 10 + 1)
			RETURNING id, code)
		INSERT INTO ledger.hierarchy_member (tenant_id, id, hierarchy_id, kind, node_id, profit_center_id, created_by, updated_by)
		SELECT $1, gen_random_uuid(), $2, 'profit_center', leaf.id, pc.id, $3, $3
		FROM leaf JOIN ledger.profit_center pc ON pc.tenant_id = $1 AND pc.code = 'Q' || substr(leaf.code, 2)`, p.Tenant.ID, h, p.Tenant.Human.ID)
	pgtest.Exec(t, `ANALYZE ledger.hierarchy_node, ledger.hierarchy_member`)
	m := managed{margined: margined{plan: p}, hierarchy: h}
	measureLayout(t, "margin levels by node, a page of 100 of 111 nodes over 100 profit centers, 720,000 balances and 100 queued entries",
		func() []string { return m.nodeLevels(t, "&fiscal_period_to=12&page_size=100") })
}

// measureLayout reads a layout's first page ten times, each holding a
// head, the figures, 100 rows and a next page's token, and holds its p95
// to the budget.
func measureLayout(t *testing.T, what string, read func() []string) {
	t.Helper()
	var times []time.Duration
	for range 10 {
		start := time.Now()
		page := read()
		times = append(times, time.Since(start))
		if last := page[len(page)-1]; !strings.HasPrefix(last, "next:") || len(page) < 102 {
			t.Fatalf("got %d lines ending %q, want the figures, 100 rows and a next page", len(page), last)
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("%s: median %v, p95 %v", what, times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}
