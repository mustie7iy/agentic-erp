package controlling_test

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// Batch 112F's integration: cycles of several senders and segments
// (T60t) beside the period lock (ADR-0058) and parallel ledgers
// (ADR-0045).

// chain is a cycle of two segments: 1000 and 4000 send to 2000, which
// sends on to 5000.
func (p plan) chain(t *testing.T) (path string, fourth, fifth uuid.UUID) {
	t.Helper()
	fourth, fifth = p.center(t, "4000", "2026-01-01"), p.center(t, "5000", "2026-01-01")
	c, _ := p.Must(201, "POST", "/v1/allocation-cycles", withSegments(cycleBody(p.DE, "CHAIN", "distribution", p.c.Admin, share{p.c.Sales, "100"}),
		[]uuid.UUID{fourth}, segmentJSON([]uuid.UUID{p.c.Sales}, share{fifth, "100"})), "")
	return fmt.Sprint("/v1/allocation-cycles/", c["id"]), fourth, fifth
}

// TestSegmentRunPeriodNotOpen: a run of a cycle of two segments into a
// period closed, or locked as a signed-off period is, is refused with the
// ledger's own problem (409 ledger.period_not_open) as a one-segment
// cycle's is: its one entry posts nothing and no run is recorded.
func TestSegmentRunPeriodNotOpen(t *testing.T) {
	for _, status := range []string{"closed", "locked"} {
		t.Run(status, func(t *testing.T) {
			p := setup(t)
			path, fourth, _ := p.chain(t)
			p.post(t, "2026-05-10", on(p.office, 10000, &p.c.Admin), on(p.office, 5000, &fourth), on(p.bank, -15000, nil))
			periods, _ := p.Must(200, "GET", fmt.Sprintf("/v1/fiscal-periods?legal_entity_id=%s&fiscal_year=2026&order_by=period&page_size=5", p.DE), "", "")
			may := periods["items"].([]any)[4].(map[string]any)
			period := "/v1/fiscal-periods/" + may["id"].(string)
			_, tag := p.Must(200, "POST", period+":close", "", fmt.Sprintf(`"%v"`, may["version"]))
			if status == "locked" {
				p.Tenant.Grant(t, "ledger.period.lock", p.Tenant.Human)
				p.Must(200, "POST", period+":lock", "", tag)
			}
			p.Problem(409, "ledger.period_not_open", "POST", path+":run", settleBody(2026, 5), `"1"`)
			var runs, posted int
			pgtest.Scan(t, `SELECT (SELECT count(*) FROM controlling.allocation_run WHERE tenant_id = $1),
				(SELECT count(*) FROM ledger.journal_entry WHERE tenant_id = $1 AND source_context = 'controlling')`, []any{p.Tenant.ID}, &runs, &posted)
			want(t, "the runs and entries", fmt.Sprint(runs, " ", posted), "0 0")
		})
	}
}

// TestSegmentRunInParallelLedgers: a company that keeps the leading
// ledger 0L and a parallel 2L runs a cycle of two segments as one
// posting into both, the same lines in each, the senders' costs read
// from the leading ledger as every cycle's are (ADR-0064 §5).
func TestSegmentRunInParallelLedgers(t *testing.T) {
	e := fixture.NewWith(t, nil, fixture.Parallel, perms...)
	p := plan{Env: e, c: e.CostCenters(t, withAssessmentAccount), office: e.Account(t, "2000", "520000"), revenue: e.Account(t, "2000", "400000"),
		bank: e.Account(t, "2000", "100000"), assessed: e.Account(t, "2000", "695000")}
	path, fourth, _ := p.chain(t)
	p.post(t, "2026-05-10", on(p.office, 10000, &p.c.Admin), on(p.office, 5000, &fourth), on(p.bank, -15000, nil))
	may, _ := p.Must(200, "POST", path+":run", settleBody(2026, 5), `"1"`)
	want(t, "the run", ranLine(may), "CHAIN distribution 2026/5 on 2026-05-31 from 1000: 300.00 EUR on 3 account(s)")
	var lines string
	pgtest.Scan(t, `SELECT string_agg(code || ' ' || n || ' lines ' || moved, '; ' ORDER BY code) FROM (SELECT g.code, count(*) AS n,
			sum(abs(l.amount_lc)) AS moved FROM ledger.journal_line l JOIN ledger.ledger g ON g.tenant_id = l.tenant_id AND g.id = l.ledger_id
			JOIN ledger.journal_entry j ON j.tenant_id = l.tenant_id AND j.fiscal_year = l.fiscal_year AND j.id = l.journal_entry_id
			WHERE l.tenant_id = $1 AND j.source_context = 'controlling' GROUP BY g.code) x`, []any{p.Tenant.ID}, &lines)
	// 100.00 and 50.00 sent to 2000 and 150.00 on to 5000: six lines, 600.00 moved, in each ledger.
	want(t, "the run's lines by ledger", lines, "0L 6 lines 60000; 2L 6 lines 60000")
}
