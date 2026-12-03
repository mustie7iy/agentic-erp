package controlling_test

import (
	"slices"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/nfr"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestPlanComparisonBudget holds two versions compared by cost center to
// the week 3 budget of a report read (p95 3 s, as TestMarginReportBudget)
// among as many plan lines as plan against actual's rows were measured at
// (2.4 million, plancall, review:T57d): two categories with a plan of
// 120,000 lines in each of ten years, 100 cost centers, 100 accounts and
// 12 periods, the second 1.00 more on every tenth account. A version of
// 120,000 lines is more than twice what a copy, the way a version is
// made (T93a), may write (50,000). Each measured read is the first page
// of 500 rows with the totals of every line (100 accounts) and the page
// after it. Plan against actual has no budget test (ADR-0050 §8), so this
// one sets the comparison's.
func TestPlanComparisonBudget(t *testing.T) {
	nfr.Measure(t)
	v := versions{plan: setup(t)}
	v.first, v.second = v.category(t, "PLAN"), v.category(t, "REV")
	comparisonBudgetData(t, v)
	var times []time.Duration
	for range 10 {
		start := time.Now()
		first := v.compare(t, "cost", "&page_size=500")
		second := v.compare(t, "cost", "&page_size=500&page_token="+first.next)
		times = append(times, time.Since(start))
		if len(first.rows) != 500 || len(second.rows) != 500 || len(first.totals) != 101 {
			t.Fatalf("got %d and %d rows and %d totals, want 500, 500 and 101", len(first.rows), len(second.rows), len(first.totals))
		}
		if got, want := first.totals[100], "total 1200000.00 EUR 1212000.00 EUR 12000.00 EUR"; got != want {
			t.Fatalf("totals: got %s, want %s", got, want)
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("two versions of 120,000 lines among 2.4 million compared, the first page of 500 with the totals and the next: median %v, p95 %v", times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}

// comparisonBudgetData loads the budget's accounts (P1 to P100, expense
// accounts of company 2000), cost centers (B1 to B100, beside Admin in the
// standard hierarchy) and the two categories' lines, each year's plan one
// batch.
func comparisonBudgetData(t *testing.T, v versions) {
	t.Helper()
	pgtest.Exec(t, `WITH a AS (
			INSERT INTO ledger.gl_account (tenant_id, id, chart_id, number, name, account_type, cost_element, status, created_by, updated_by)
			SELECT $1, gen_random_uuid(), o.chart_id, 'P' || n, 'Account ' || n, 'expense', 'primary_cost', 'active', $3, $3
			FROM generate_series(1, 100) n, ledger.gl_account o WHERE o.tenant_id = $1 AND o.id = $4 RETURNING id)
		INSERT INTO ledger.company_account (tenant_id, legal_entity_id, account_id, created_by, updated_by) SELECT $1, $2, id, $3, $3 FROM a`,
		v.Tenant.ID, v.DE, v.Tenant.Human.ID, v.office)
	pgtest.Exec(t, `WITH c AS (
			INSERT INTO ledger.cost_center (tenant_id, id, legal_entity_id, code, name, responsible, status, created_by, updated_by)
			SELECT $1, gen_random_uuid(), $2, 'B' || n, 'CC ' || n, 'J', 'active', $3, $3 FROM generate_series(1, 100) n RETURNING id)
		INSERT INTO ledger.hierarchy_member (tenant_id, id, hierarchy_id, kind, node_id, cost_center_id, created_by, updated_by)
		SELECT $1, gen_random_uuid(), m.hierarchy_id, 'cost_center', m.node_id, c.id, $3, $3
		FROM c, ledger.hierarchy_member m WHERE m.tenant_id = $1 AND m.cost_center_id = $4`, v.Tenant.ID, v.DE, v.Tenant.Human.ID, v.c.Admin)
	for i, category := range []string{v.first, v.second} {
		pgtest.Exec(t, `WITH b AS (
				INSERT INTO controlling.plan_batch (tenant_id, id, category_id, legal_entity_id, fiscal_year, batch_key, digest, line_count, replaced_count,
					created_by)
				SELECT $1, gen_random_uuid(), $2, $3, y, 'budget', repeat('0', 64), 120000, 0, $4 FROM generate_series(2017, 2026) y RETURNING id, fiscal_year)
			INSERT INTO controlling.plan_line (tenant_id, id, batch_id, category_id, legal_entity_id, fiscal_year, fiscal_period, cost_center_id, account_id,
				amount, created_by)
			SELECT $1, gen_random_uuid(), b.id, $2, $3, b.fiscal_year, p, c.id, a.id,
				CASE WHEN $5 AND substr(a.number, 2)::int % 10 = 0 THEN 1100 ELSE 1000 END, $4
			FROM b, ledger.cost_center c, ledger.gl_account a, generate_series(1, 12) p
			WHERE c.tenant_id = $1 AND c.code ~ '^B[0-9]+$' AND a.tenant_id = $1 AND a.number ~ '^P[0-9]+$'`,
			v.Tenant.ID, category, v.DE, v.Tenant.Human.ID, i == 1)
	}
	pgtest.Exec(t, `ANALYZE controlling.plan_line, controlling.plan_category, ledger.cost_center, ledger.gl_account`)
	t.Log("loaded 2,400,000 plan lines: two categories' plans of ten years")
}
