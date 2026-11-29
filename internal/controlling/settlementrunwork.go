package controlling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// A settlement run's work (ADR-0064 As built T60l), each step in one
// transaction in the tenant's scope as the run's requester, which the
// workflow SettlementRun calls as its activities through the
// workflows.Settlement port (or the in-process runner, without a workflow
// engine). Every step holds the run FOR UPDATE first, so its steps never
// overlap, and is idempotent: a step run again after a commit whose
// completion was lost finds its work done and does nothing more.

// runBatch is how many orders a batch settles in one transaction.
const runBatch = 50

// lockSettlementRun reads a run FOR UPDATE, whoever may act in its
// company: the run's own work, as its requester.
func lockSettlementRun(ctx context.Context, tx pgx.Tx, id uuid.UUID) (settlementRun, error) {
	r, err := scanSettlementRun(tx.QueryRow(ctx, `SELECT `+settlementRunColumns+` FROM controlling.settlement_run WHERE id = $1 FOR UPDATE`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return settlementRun{}, problem.NotFoundOf("settlement run")
	}
	return r, errs.Wrapf(err, "controlling: lock settlement run %s", id)
}

// notCancelled refuses a run whose Operation was cancelled (409
// controlling.settlement_run_cancelled), which fails it; what its batches
// settled before stays settled.
func (e *Endpoints) notCancelled(ctx context.Context, r settlementRun) error {
	cancelled, err := e.Runs.Cancelled(ctx, r.OperationID, true)
	if err != nil {
		return fmt.Errorf("controlling: the operation of settlement run %s: %w", r.ID, err)
	}
	if cancelled {
		return problem.Conflict("controlling.settlement_run_cancelled", fmt.Sprintf("The operation of settlement run %s was cancelled; the orders "+
			"it settled before stay settled. Start a new run of the period to settle the others.", r.ID))
	}
	return nil
}

// batchesOf are the numbers of the batches over n orders: a run's over
// its selected orders, its reversal's over the orders it settled.
func batchesOf(n int) []int32 {
	out := make([]int32, 0, (n+runBatch-1)/runBatch)
	for b := 0; b*runBatch < n; b++ {
		out = append(out, int32(b))
	}
	return out
}

// PlanSettlementRun selects a queued run's orders as the preview does
// (selectOrders), keeps them by id and sets the run running; it returns
// the run's batches, those of a run already running too. A run that ended
// has none.
func (e *Endpoints) PlanSettlementRun(ctx context.Context, id uuid.UUID) ([]int32, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || r.Status == RunCompleted || r.Status == RunFailed {
		return nil, err
	}
	if err := e.notCancelled(ctx, r); err != nil {
		return nil, err
	}
	if r.Status == RunRunning {
		return batchesOf(len(r.Selected)), nil
	}
	t, err := e.runTarget(ctx, tx, r)
	if err != nil {
		return nil, err
	}
	cs, err := e.selectOrders(ctx, tx, t)
	if err != nil {
		return nil, err
	}
	r.Selected = byID(cs)
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET status = 'running', selected_order_ids = $2, version = version + 1, updated_by = $3
		WHERE id = $1`, r.ID, r.Selected, p.ID); err != nil {
		return nil, fmt.Errorf("controlling: select the orders of settlement run %s: %w", r.ID, err)
	}
	if err := e.Runs.Report(ctx, r.OperationID, 0, int64(len(r.Selected))); err != nil {
		return nil, fmt.Errorf("controlling: progress of settlement run %s: %w", r.ID, err)
	}
	return batchesOf(len(r.Selected)), audit.Record(ctx, "controlling.settlement_run.plan", "controlling.settlement_run", r.ID,
		map[string]any{"legal_entity_id": r.LegalEntityID, "orders_selected": len(r.Selected)})
}

// runTarget is a run's company and period as the request checked them,
// read again as its requester: a company they may no longer act in, or a
// period no longer set up, fails the run.
func (e *Endpoints) runTarget(ctx context.Context, tx pgx.Tx, r settlementRun) (runTarget, error) {
	le, exp, err := e.actable(ctx, tx, r)
	if err != nil {
		return runTarget{}, err
	}
	period, err := e.regularPeriod(ctx, le.ID, int32(r.FiscalYear), int32(r.FiscalPeriod))
	return runTarget{le: le, exp: exp, period: period, named: r.Named}, err
}

// SettleSettlementBatch settles the batch's orders of a running run that
// have no outcome yet, in id order, each through settleOrder under its own
// savepoint: a business problem rolls back that order's work alone and is
// recorded as its refusal, so the others go on; an error of the machinery
// fails the batch, which is tried again. A run not running is left alone.
// The batch's orders are all held FOR UPDATE, in id order, before the
// first is posted: a posting holds the company's number range until the
// batch commits, so an order locked after it would reverse the lock order
// (03-data-model, entry locks) against a person settling or posting to
// that order.
func (e *Endpoints) SettleSettlementBatch(ctx context.Context, id uuid.UUID, batch int32) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, running, err := e.workingRun(ctx, tx, id)
	if err != nil || !running {
		return err
	}
	from := min(int(batch)*runBatch, len(r.Selected))
	ids := r.Selected[from:min(from+runBatch, len(r.Selected))]
	rows, _ := tx.Query(ctx, `SELECT o.id FROM controlling.internal_order o WHERE o.id = ANY($2)
			AND NOT EXISTS (SELECT FROM controlling.settlement_run_order x WHERE x.tenant_id = o.tenant_id AND x.run_id = $1 AND x.internal_order_id = o.id)
		ORDER BY o.id FOR UPDATE OF o`, r.ID, ids)
	pending, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return fmt.Errorf("controlling: lock the orders of batch %d of settlement run %s: %w", batch, r.ID, err)
	}
	for _, order := range pending {
		if err := e.settleInRun(ctx, tx, p, r, order); err != nil {
			return err
		}
	}
	return e.Runs.Report(ctx, r.OperationID, int64(from+len(ids)), int64(len(r.Selected)))
}

// workingRun is a run whose work goes on, held FOR UPDATE: running, its
// Operation not cancelled (notCancelled) and its company one its requester
// may still act in (actable); running is false for a run not running.
func (e *Endpoints) workingRun(ctx context.Context, tx pgx.Tx, id uuid.UUID) (settlementRun, bool, error) {
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || r.Status != RunRunning {
		return r, false, err
	}
	if err := e.notCancelled(ctx, r); err != nil {
		return r, false, err
	}
	if _, _, err := e.actable(ctx, tx, r); err != nil {
		return r, false, err
	}
	return r, true, nil
}

// actable is the run's company with its currency's exponent, refused
// (403 controlling.settlement_run_company) once the run's requester may
// no longer act in it: the run, or its reversal, is stopped rather than
// its orders recorded
// as not found.
func (e *Endpoints) actable(ctx context.Context, tx pgx.Tx, r settlementRun) (tenancy.Entity, int, error) {
	le, exp, ok, err := e.company(ctx, tx, r.LegalEntityID)
	if err == nil && !ok {
		err = problem.Forbidden("controlling.settlement_run_company", "The requester of the run, or of its reversal, may no longer act in its company; that job is stopped.")
	}
	return le, exp, err
}

// settleInRun settles one order of a run under a savepoint and records its
// outcome.
func (e *Endpoints) settleInRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r settlementRun, order uuid.UUID) error {
	var s *settlement
	why, err := inSavepoint(ctx, tx, fmt.Sprintf("order %s of settlement run %s", order, r.ID), func() error {
		var err error
		s, err = e.settleRunOrder(ctx, tx, p, r, order)
		return err
	})
	if err != nil {
		return err
	}
	outcome, settled := outcomeNothing, (*uuid.UUID)(nil)
	var code, detail *string
	switch {
	case why != nil:
		outcome, code, detail = outcomeRefused, &why.Code, &why.Detail
	case s != nil:
		outcome, settled = outcomeSettled, &s.ID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO controlling.settlement_run_order (tenant_id, run_id, internal_order_id, outcome, settlement_id, refusal_code,
			refusal_detail) VALUES ($1, $2, $3, $4, $5, $6, $7)`, p.TenantID, r.ID, order, outcome, settled, code, detail); err != nil {
		return fmt.Errorf("controlling: outcome of order %s in settlement run %s: %w", order, r.ID, err)
	}
	return nil
}

// inSavepoint runs one order's work of a run, or of its reversal, under a
// savepoint: a business problem (refusal) rolls back that work and the
// audit records it buffered and is returned as the order's refusal, so
// the others go on; an error of the machinery is returned, failing the
// batch, which is tried again.
func inSavepoint(ctx context.Context, tx pgx.Tx, what string, work func() error) (*gen.InternalOrderSettlementRunRefusal, error) {
	if _, err := tx.Exec(ctx, `SAVEPOINT settlement_run_order`); err != nil {
		return nil, fmt.Errorf("controlling: savepoint before %s: %w", what, err)
	}
	mark := audit.Mark(ctx)
	err := work()
	why, refused := refusal(err)
	if err != nil && !refused {
		return nil, err
	}
	if refused {
		if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT settlement_run_order`); err != nil {
			return nil, fmt.Errorf("controlling: roll back %s: %w", what, err)
		}
		audit.DiscardFrom(ctx, mark)
		return &why, nil
	}
	if _, err := tx.Exec(ctx, `RELEASE SAVEPOINT settlement_run_order`); err != nil {
		return nil, fmt.Errorf("controlling: release %s: %w", what, err)
	}
	return nil, nil
}

// settleRunOrder is the single order's settlement of an order of the run,
// held FOR UPDATE, up to the run's period.
func (e *Endpoints) settleRunOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r settlementRun, order uuid.UUID) (*settlement, error) {
	o, le, exp, err := e.orderInCompany(ctx, tx, order, true, orderNotFound)
	if err != nil {
		return nil, err
	}
	_, s, err := e.settleOrder(ctx, tx, p, o, le, exp, int32(r.FiscalYear), int32(r.FiscalPeriod))
	return s, err
}

// FinishSettlementRun completes a running run whose orders all have an
// outcome, succeeds its Operation and audits it with its counts. A run not
// running is left alone.
func (e *Endpoints) FinishSettlementRun(ctx context.Context, id uuid.UUID) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, running, err := e.workingRun(ctx, tx, id)
	if err != nil || !running {
		return err
	}
	counts, err := runCountsOf(ctx, tx, []uuid.UUID{r.ID})
	if err != nil {
		return err
	}
	c := counts[r.ID]
	if open := len(r.Selected) - int(c.settled+c.nothing+c.refused); open != 0 {
		return fmt.Errorf("controlling: settlement run %s has %d orders without an outcome", r.ID, open)
	}
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET status = 'completed', version = version + 1, updated_by = $2 WHERE id = $1`,
		r.ID, p.ID); err != nil {
		return fmt.Errorf("controlling: complete settlement run %s: %w", r.ID, err)
	}
	if err := e.Runs.Succeed(ctx, r.OperationID, settlementRunPath(r.ID), map[string]any{"run_id": r.ID, "status": RunCompleted}); err != nil {
		return fmt.Errorf("controlling: succeed the operation of settlement run %s: %w", r.ID, err)
	}
	return audit.Record(ctx, "controlling.settlement_run.complete", "controlling.settlement_run", r.ID, map[string]any{
		"legal_entity_id": r.LegalEntityID, "orders_selected": len(r.Selected), "orders_settled": c.settled, "orders_nothing_to_settle": c.nothing,
		"orders_refused": c.refused})
}

// FailSettlementRun sets a queued or running run failed with the problem
// that stopped it, audits it and fails its Operation with the problem,
// unless it was cancelled, its final status. The orders its batches
// settled stay settled. A run that ended is left alone.
func (e *Endpoints) FailSettlementRun(ctx context.Context, id uuid.UUID, why *problem.Problem) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || r.Status == RunCompleted || r.Status == RunFailed {
		return err
	}
	failure, _ := json.Marshal(map[string]string{"code": why.Code, "detail": why.Detail}) // two strings always encode
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET status = 'failed', error = $2, version = version + 1, updated_by = $3 WHERE id = $1`,
		id, failure, p.ID); err != nil {
		return fmt.Errorf("controlling: fail settlement run %s: %w", id, err)
	}
	cancelled, err := e.Runs.Cancelled(ctx, r.OperationID, true)
	if err != nil {
		return fmt.Errorf("controlling: the operation of settlement run %s: %w", id, err)
	}
	if !cancelled {
		if err := e.Runs.Fail(ctx, r.OperationID, why); err != nil {
			return fmt.Errorf("controlling: fail the operation of settlement run %s: %w", id, err)
		}
	}
	return audit.Record(ctx, "controlling.settlement_run.fail", "controlling.settlement_run", id, map[string]any{"legal_entity_id": r.LegalEntityID,
		"code": why.Code, "detail": why.Detail})
}

// UnfinishedSettlementRuns lists the runs queued or running in the
// transaction's tenant, by run with its Operation: the work of the
// in-process runner of a cell without a workflow engine, which takes up a
// run whose Operation was cancelled too, so that its next step fails it.
func (e *Endpoints) UnfinishedSettlementRuns(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error) {
	rows, _ := tx.Query(ctx, `SELECT id, operation_id FROM controlling.settlement_run WHERE status IN ('queued', 'running')`)
	out := map[uuid.UUID]uuid.UUID{}
	var run, op uuid.UUID
	_, err := pgx.ForEachRow(rows, []any{&run, &op}, func() error { out[run] = op; return nil })
	return out, errs.Wrapf(err, "controlling: unfinished settlement runs")
}
