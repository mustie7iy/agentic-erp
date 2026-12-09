package extract

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The plans (dataset plan_lines v1, T56i3; ADR-0050 §8, ADR-0044 As built
// T56i3): the current plan lines of every category, a batch's lines that
// no later batch replaced, as GET /v1/plan-lines lists them, each dated
// the first day of its fiscal period so the semantic calendar puts it in
// the month its actuals are posted in. A batch replaces lines, so the plan
// is rewritten by every run.

// planLineRow is a row of dataset plan_lines v1
// (analytics/datasets/v1/plan_lines.yaml).
type planLineRow struct {
	TenantID     uuid.UUID   `parquet:"tenant_id,uuid"`
	LineID       uuid.UUID   `parquet:"line_id,uuid"`
	Company      string      `parquet:"company"`
	PlanCategory string      `parquet:"plan_category"`
	CenterKind   string      `parquet:"center_kind"`
	PeriodStart  int32       `parquet:"period_start,date"`
	Account      string      `parquet:"account"`
	CostCenter   *string     `parquet:"cost_center,optional"`
	ProfitCenter *string     `parquet:"profit_center,optional"`
	AmountMinor  money.Minor `parquet:"amount_minor"`
	Currency     string      `parquet:"currency"`
	Exponent     int32       `parquet:"exponent"`
}

// planLinesSQL reads the current plan lines; row-level security limits it
// to the tenant. A line's period is one of its year's in the company's
// calendar (the ledger's PlanObjects checks it when the batch is applied,
// and periods are never removed); its first day is the earliest of the
// company's ledgers' periods of that year and number, as the database path
// takes it from GET /v1/fiscal-periods (ledger.Setup gives every ledger of
// a company one calendar's periods, ADR-0045). The amount is in the
// company's local currency, the plan's (ADR-0050 §8).
const planLinesSQL = `SELECT l.tenant_id, l.id, le.code, c.code, CASE WHEN l.cost_center_id IS NOT NULL THEN 'cost_center' WHEN l.profit_center_id IS NOT NULL THEN 'profit_center' ELSE 'account' END,
		(SELECT min(f.start_date) FROM ledger.period_status s
			JOIN ledger.fiscal_period f ON f.tenant_id = s.tenant_id AND f.calendar_id = s.calendar_id AND f.fiscal_year = s.fiscal_year AND f.period = s.period
			WHERE s.tenant_id = l.tenant_id AND s.legal_entity_id = l.legal_entity_id AND s.fiscal_year = l.fiscal_year AND s.period = l.fiscal_period) AS period_start,
		a.number, cc.code, pc.code, l.amount, le.local_currency, cur.exponent
	FROM controlling.plan_line l
	JOIN controlling.plan_category c ON c.tenant_id = l.tenant_id AND c.id = l.category_id
	JOIN tenancy.legal_entity le ON le.tenant_id = l.tenant_id AND le.id = l.legal_entity_id
	JOIN ledger.gl_account a ON a.tenant_id = l.tenant_id AND a.id = l.account_id
	LEFT JOIN ledger.cost_center cc ON cc.tenant_id = l.tenant_id AND cc.id = l.cost_center_id
	LEFT JOIN ledger.profit_center pc ON pc.tenant_id = l.tenant_id AND pc.id = l.profit_center_id
	JOIN ref.currency cur ON cur.code = le.local_currency
	WHERE l.replaced_by_batch_id IS NULL
	ORDER BY period_start, l.id`

func (r *run) planLines(ctx context.Context, tx pgx.Tx) error {
	var l planLineRow
	var start *time.Time
	var exponent int16
	return snapshot(ctx, tx, r, "plan_lines", planLinesSQL, []any{&l.TenantID, &l.LineID, &l.Company, &l.PlanCategory, &l.CenterKind, &start,
		&l.Account, &l.CostCenter, &l.ProfitCenter, &l.AmountMinor, &l.Currency, &exponent}, func() (planLineRow, string, error) {
		row := l
		l.CostCenter, l.ProfitCenter = nil, nil // the scan may reuse a non-nil pointer, which row holds
		if start == nil {
			return row, "", fmt.Errorf("plan line %s: its company has no such period", row.LineID)
		}
		row.PeriodStart, row.Exponent = days(*start), int32(exponent)
		return row, start.Format(monthLayout), nil
	})
}
