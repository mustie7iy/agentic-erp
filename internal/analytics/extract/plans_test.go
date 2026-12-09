package extract_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// planLineRow is what a reader sees of a plan line (T56i3).
type planLineRow struct {
	Company      string  `parquet:"company"`
	PlanCategory string  `parquet:"plan_category"`
	CenterKind   string  `parquet:"center_kind"`
	PeriodStart  int32   `parquet:"period_start,date"`
	Account      string  `parquet:"account"`
	CostCenter   *string `parquet:"cost_center,optional"`
	ProfitCenter *string `parquet:"profit_center,optional"`
	AmountMinor  int64   `parquet:"amount_minor"`
	Currency     string  `parquet:"currency"`
	Exponent     int32   `parquet:"exponent"`
}

// planLines renders the run's plan lines as "company category kind start
// account cost profit amount currency exponent", "-" where null, in file
// order.
func (e env) planLines(t *testing.T, key string) []string {
	t.Helper()
	var out []string
	for _, r := range read[planLineRow](t, e, e.manifest(t, key), "plan_lines") {
		start := time.Unix(int64(r.PeriodStart)*86400, 0).UTC().Format(time.DateOnly)
		out = append(out, fmt.Sprintf("%s %s %s %s %s %s %s %d %s %d", r.Company, r.PlanCategory, r.CenterKind, start, r.Account, opt(r.CostCenter),
			opt(r.ProfitCenter), r.AmountMinor, r.Currency, r.Exponent))
	}
	return out
}

// TestPlanLines: the current plan lines of every category are extracted,
// a cost center's by the center's code and a profit center's by its own,
// one without a center (V169) of the kind account,
// each dated the first day of its fiscal period, in the company's
// currency, ordered by that day; a line a later batch replaced is not
// (ADR-0050 §8, ADR-0044 As built T56i3). A line whose period its company
// no longer has fails the run rather than lose the line's plan.
func TestPlanLines(t *testing.T) {
	e := setup(t)
	e.centerEntry(t) // CC100 of 2000 and PC10
	var cost, profit uuid.UUID
	pgtest.Scan(t, `SELECT id FROM ledger.cost_center WHERE tenant_id = $1 AND code = 'CC100'`, []any{e.Tenant.ID}, &cost)
	pgtest.Scan(t, `SELECT id FROM ledger.profit_center WHERE tenant_id = $1 AND code = 'PC10'`, []any{e.Tenant.ID}, &profit)
	expense, revenue := e.Account(t, "2000", "610000"), e.Account(t, "2000", "400000")
	e.Plan(t, "PLAN", e.DE, 2026, "b1", fixture.PlanLine(cost, false, expense, 3, "120.00", "EUR"), fixture.PlanLine(profit, true, revenue, 3, "-50.00", "EUR"),
		fmt.Sprintf(`{"account_id": %q, "fiscal_period": 3, "amount": {"amount": "-20.00", "currency": "EUR"}}`, revenue)) // without a center (V169)
	e.Plan(t, "FC", e.DE, 2026, "f1", fixture.PlanLine(cost, false, expense, 4, "10.00", "EUR"))
	e.Plan(t, "PLAN", e.DE, 2026, "b2", fixture.PlanLine(cost, false, expense, 3, "130.00", "EUR")) // replaces CC100's line of b1
	res := e.run(t)
	want := []string{
		"2000 PLAN profit_center 2026-03-01 400000 - PC10 -5000 EUR 2",
		"2000 PLAN account 2026-03-01 400000 - - -2000 EUR 2",
		"2000 PLAN cost_center 2026-03-01 610000 CC100 - 13000 EUR 2",
		"2000 FC cost_center 2026-04-01 610000 CC100 - 1000 EUR 2",
	}
	if got := e.planLines(t, res.ManifestKey); !slices.Equal(got, want) {
		t.Errorf("plan lines:\n got %q\nwant %q", got, want)
	}

	t.Run("a period gone", func(t *testing.T) {
		pgtest.Exec(t, `DELETE FROM ledger.period_status WHERE tenant_id = $1 AND legal_entity_id = $2 AND fiscal_year = 2026 AND period = 4`, e.Tenant.ID, e.DE)
		_, err := e.x.Run(context.Background(), e.Tenant.ID)
		pgtest.CheckErr(t, err, "its company has no such period")
	})
}
