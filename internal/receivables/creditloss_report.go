package receivables

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A run's report (V020 slice 2; ADR-0063 As built V020): the provision
// matrix as the run applied it, a row per bucket and rate group with its
// customers, items, base, rate and allowance, and the movement of the
// allowance, from the run it was posted against, or for a computed run
// from the company's run in force now, to its own. It is computed on read
// from what the run keeps.

// LossReportRow is a bucket's lines of one group ("" for customers in
// none), at the group's rate, with their customers and sums.
type LossReportRow struct {
	Bucket    int
	Group     string
	Rate      string
	Customers int32
	LossSum
}

// LossMovement is the allowance's movement: from the run before (none for
// the company's first) to the run's, and whether it is posted or, for a
// computed run, what posting it now would post.
type LossMovement struct {
	Previous *inForce
	Change   money.Minor
	Posted   bool
}

// LossReport is a run's report.
type LossReport struct {
	Rows     []LossReportRow
	Movement LossMovement
}

// LossRunReport reads a run of a company the caller may act in (404
// otherwise) and its report.
func LossRunReport(ctx context.Context, id uuid.UUID) (LossRun, LossReport, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return LossRun{}, LossReport{}, err
	}
	r, err := GetLossRun(ctx, id)
	if err != nil {
		return LossRun{}, LossReport{}, err
	}
	rows, _ := tx.Query(ctx, `SELECT bucket, coalesce(group_code, ''), rate_percent::text, count(DISTINCT customer_id)::int, sum(item_count)::int,
			sum(open_amount)::bigint, sum(credit_applied)::bigint, sum(base_amount)::bigint, sum(allowance)::bigint
		FROM receivables.credit_loss_run_line WHERE run_id = $1 GROUP BY bucket, group_code, rate_percent ORDER BY bucket, group_code NULLS FIRST`, r.ID)
	out := LossReport{}
	if out.Rows, err = pgx.CollectRows(rows, pgx.RowToStructByPos[LossReportRow]); err != nil {
		return LossRun{}, LossReport{}, fmt.Errorf("receivables: report of credit loss run %s: %w", r.ID, err)
	}
	out.Movement, err = lossMovement(ctx, tx, r)
	return r, out, err
}

// lossMovement is the run's movement: its posting's for a run posted, the
// one posting it now would post for a computed run.
func lossMovement(ctx context.Context, tx pgx.Tx, r LossRun) (LossMovement, error) {
	if p := r.Posting; p != nil {
		m := LossMovement{Change: p.Change, Posted: true}
		if p.PreviousRunID != nil {
			m.Previous = &inForce{ID: *p.PreviousRunID, KeyDate: *p.PreviousKeyDate, Allowance: p.Previous} // a run before has a key date
		}
		return m, nil
	}
	var prev inForce
	err := tx.QueryRow(ctx, `SELECT id, key_date, allowance FROM receivables.credit_loss_run WHERE legal_entity_id = $1 AND status = 'posted'`,
		r.LegalEntityID).Scan(&prev.ID, &prev.KeyDate, &prev.Allowance)
	if errors.Is(err, pgx.ErrNoRows) {
		return LossMovement{Change: r.Allowance}, nil
	}
	if err != nil {
		return LossMovement{}, fmt.Errorf("receivables: credit loss run in force of company %s: %w", r.LegalEntityID, err)
	}
	return LossMovement{Previous: &prev, Change: r.Allowance - prev.Allowance}, nil // both at least zero: no overflow
}
