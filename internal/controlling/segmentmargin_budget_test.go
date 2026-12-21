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

// TestSegmentMarginReportBudget holds a company's contribution margin by
// profitability segment of a year to the week 3 budget of a report read
// (p95 3 s) at the profitability report's 21,000 segments
// (TestProfitabilityReportBudget) over the margin report's accounts and
// period balances (TestMarginReportBudget: 5,000 accounts, 360,000 period
// balances, 100 entries the projector has not reached yet): each segment
// with a revenue and a cost of sales account in 12 periods of the year and
// of the year before, 1,008,000 segment balances. The first page of 100
// segments is read; every page computes every segment and the totals.
func TestSegmentMarginReportBudget(t *testing.T) {
	nfr.Measure(t)
	p := setupWith(t, nil, "controlling.profitability.read")
	marginBudgetData(t, p)
	segmentBudgetData(t, p)
	var times []time.Duration
	for range 10 {
		start := time.Now()
		page := p.segmentReport(t, p.DE, "&fiscal_period_to=12&page_size=100")
		times = append(times, time.Since(start))
		// The selection, 100 segments, the totals and the next page.
		if len(page) != 103 || !strings.HasPrefix(page[102], "next:") {
			t.Fatalf("got %d lines ending %q, want the selection, 100 segments, the totals and a next page", len(page), page[len(page)-1])
		}
	}
	slices.Sort(times)
	p95 := times[len(times)*95/100]
	t.Logf("segment margin report, a page of 100 of 21,000 segments over 1,008,000 segment balances, 360,000 period balances and 100 queued entries: median %v, p95 %v",
		times[len(times)/2], p95)
	if budget := nfr.Budget(3 * time.Second); p95 > budget {
		t.Fatalf("p95 %v exceeds the %v budget (3 s scaled by ERP_BUDGET_SCALE)", p95, budget)
	}
}

// segmentBudgetData adds the budget's 21,000 segments, item keys ITEM-1 to
// ITEM-21000, segment n with balances on revenue account R(n mod 2,500 + 1)
// and cost of sales account E(n mod 2,500 + 1) in the 12 periods of 2025
// and 2026, as the projector writes them.
func segmentBudgetData(t *testing.T, p plan) {
	t.Helper()
	var chart uuid.UUID
	pgtest.Scan(t, `SELECT id FROM ledger.chart_of_accounts WHERE tenant_id = $1 AND code = '2000'`, []any{p.Tenant.ID}, &chart)
	pgtest.Exec(t, `INSERT INTO ledger.profitability_segment (tenant_id, id, item_key)
		SELECT $1, gen_random_uuid(), 'ITEM-' || n FROM generate_series(1, 21000) n`, p.Tenant.ID)
	pgtest.Exec(t, `INSERT INTO ledger.profitability_segment_balance (tenant_id, ledger_id, legal_entity_id, account_id, profitability_segment_id,
			fiscal_year, fiscal_period, currency_tc, debit_lc, credit_lc)
		SELECT $1, l.id, $2, a.id, s.id, y, m, 'EUR', CASE WHEN a.account_type = 'revenue' THEN 10 ELSE 600 END,
			CASE WHEN a.account_type = 'revenue' THEN 1000 ELSE 10 END
		FROM ledger.profitability_segment s
		JOIN ledger.gl_account a ON a.chart_id = $3 AND a.number IN ('R' || (substr(s.item_key, 6)::int % 2500 + 1), 'E' || (substr(s.item_key, 6)::int % 2500 + 1)),
			ledger.ledger l, generate_series(2025, 2026) y, generate_series(1, 12) m
		WHERE s.tenant_id = $1 AND l.tenant_id = $1 AND l.is_leading ORDER BY y, m`, p.Tenant.ID, p.DE, chart)
	pgtest.Exec(t, `ANALYZE ledger.profitability_segment, ledger.profitability_segment_balance`)
	t.Log("loaded 21,000 segments and 1,008,000 segment balances")
}
