package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// OrderYearBalance is an internal order's balance in one fiscal year.
type OrderYearBalance struct {
	FiscalYear int16
	Balance    money.Minor
}

// OrderYearBalances is the leading ledger's balance of an internal order
// in each fiscal year it has lines in, in fiscal year order (ADR-0064 As
// built T60l): the debits less the credits of the journal lines that name
// the order, by the fiscal year each line was posted in, which the ledger
// derived from its posting date and the company's fiscal year variant.
// Read from the lines through the order's index (000270), so it is exact
// at the read; the years' balances total OrderBalance. A tenant without a
// leading ledger has none.
func (AssignmentBalances) OrderYearBalances(ctx context.Context, le, order uuid.UUID) ([]OrderYearBalance, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT l.fiscal_year, coalesce(sum(l.amount_lc), 0)::bigint FROM ledger.journal_line l
		WHERE l.legal_entity_id = $1 AND l.ledger_id = $2 AND l.internal_order_id = $3 GROUP BY l.fiscal_year ORDER BY l.fiscal_year`, le, leading, order)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (OrderYearBalance, error) {
		var b OrderYearBalance
		return b, r.Scan(&b.FiscalYear, &b.Balance)
	})
	return out, errs.Wrapf(err, "ledger: balances of internal order %s by fiscal year", order)
}
