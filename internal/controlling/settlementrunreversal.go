package controlling

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// A settlement run reversed as a whole (ADR-0064 As built T60n): a person
// asks for the reversal of a completed run, which is written queued on
// the run with its own Operation; the workflows context (or its
// in-process runner) carries it out through PlanSettlementRunReversal,
// ReverseSettlementBatch, FinishSettlementRunReversal and
// FailSettlementRunReversal, each step in one transaction as the
// requester, shaped as the run's own steps (settlementrunwork.go). Each
// order the run settled has its settlement reversed through the single
// settlement's reversal (reverseSettlement), with its rules and posting
// alone; one it refuses is recorded with the problem and the others go
// on.
//
// Locks: every step holds the run FOR UPDATE first, so its steps never
// overlap. A batch then takes its settlements' entry locks
// (ledger.Postings.LockEntries) and then its orders FOR UPDATE in id
// order, before the first reversal posts: the order a single reversal
// takes them in (the entry lock, then the order), all of them before the
// batch holds the company's number range from its first posting to its
// commit, as a run's batch holds its orders before it posts. A
// settlement, the run's included, takes no entry lock, so a reversal's
// batch and a run's batch over the same orders meet only at the orders,
// both in id order, and then at the number range: neither waits for the
// other in a cycle (TestSettlementRunReversalLockOrder,
// TestSettlementRunReversalBesideANewRun).

// KindReverseSettlement is the kind of a settlement run's reversal's
// Operation (workflows.ReverseSettlementKind, which the composition root's
// test holds equal).
const KindReverseSettlement = "controlling.reverse_settlement"

// What became of an order's settlement in a run's reversal.
const (
	reversalPending  = "pending"
	reversalReversed = "reversed"
	reversalRefused  = "refused"
)

// ReverseInternalOrderSettlementRun implements POST
// /v1/internal-order-settlement-runs/{id}:reverse, at the run's version
// the caller read: the reversal is written queued on the run with its
// Operation. Audited.
func (e *Endpoints) ReverseInternalOrderSettlementRun(ctx context.Context, params gen.ReverseInternalOrderSettlementRunParams) (
	gen.ReverseInternalOrderSettlementRunRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := readSettlementRun(ctx, tx, params.ID, true)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(r.Version); err != nil {
		return nil, err
	}
	if err := runReversible(ctx, tx, r); err != nil {
		return nil, err
	}
	op, err := e.Reversals.Start(ctx, settlementRunPath(r.ID), map[string]any{"run_id": r.ID})
	if err != nil {
		return nil, fmt.Errorf("controlling: operation of the reversal of settlement run %s: %w", r.ID, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET reversal_status = 'queued', reversal_operation_id = $2, reversal_requested_by = $3,
			reversal_requested_at = now(), version = version + 1, updated_by = $3 WHERE id = $1`, r.ID, op.ID, p.ID); err != nil {
		return nil, fmt.Errorf("controlling: queue the reversal of settlement run %s: %w", r.ID, err)
	}
	err = audit.Record(ctx, "controlling.settlement_run.reverse", "controlling.settlement_run", r.ID, map[string]any{"legal_entity_id": r.LegalEntityID,
		"fiscal_year": r.FiscalYear, "fiscal_period": r.FiscalPeriod, "operation_id": op.ID})
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: op}, err
}

// runReversible refuses a run that is not completed (409
// controlling.settlement_run_not_completed), one whose reversal was asked
// for already (409 controlling.settlement_run_reversed, naming its
// Operation: a run is reversed once, and a settlement its reversal
// refused is reversed on its own), and one that settled no order (409
// controlling.settlement_run_nothing_to_reverse). Read under the run's
// lock, so two requests reverse it once.
func runReversible(ctx context.Context, tx pgx.Tx, r settlementRun) error {
	if r.Status != RunCompleted {
		return problem.Conflict("controlling.settlement_run_not_completed", "The settlement run is "+r.Status+"; only a completed run is reversed.")
	}
	if r.Reversal != nil {
		return problem.Conflict("controlling.settlement_run_reversed", fmt.Sprintf("The settlement run's reversal, Operation /v1/operations/%s, is %s; "+
			"a run is reversed once. Reverse a settlement it refused on its own.", r.Reversal.OperationID, r.Reversal.Status))
	}
	n, err := settledCount(ctx, tx, r.ID)
	if err == nil && n == 0 {
		err = problem.Conflict("controlling.settlement_run_nothing_to_reverse", "The settlement run settled no order, so it has nothing to reverse.")
	}
	return err
}

// settledCount is how many orders a run settled: the ones its reversal
// reverses.
func settledCount(ctx context.Context, tx pgx.Tx, run uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM controlling.settlement_run_order WHERE run_id = $1 AND outcome = 'settled'`, run).Scan(&n)
	return n, errs.Wrapf(err, "controlling: orders settlement run %s settled", run)
}

// reversalNotCancelled refuses a run whose reversal's Operation was
// cancelled (409 controlling.settlement_run_reversal_cancelled), which
// fails the reversal; what its batches reversed before stays reversed.
func (e *Endpoints) reversalNotCancelled(ctx context.Context, r settlementRun) error {
	cancelled, err := e.Reversals.Cancelled(ctx, r.Reversal.OperationID, true)
	if err != nil {
		return fmt.Errorf("controlling: the operation of the reversal of settlement run %s: %w", r.ID, err)
	}
	if cancelled {
		return problem.Conflict("controlling.settlement_run_reversal_cancelled", fmt.Sprintf("The operation of the reversal of settlement run %s was "+
			"cancelled; the settlements it reversed before stay reversed. Reverse the others one at a time.", r.ID))
	}
	return nil
}

// reversalEnded tells whether a run has no reversal under way: none asked
// for, or one that completed or failed.
func reversalEnded(r settlementRun) bool {
	return r.Reversal == nil || r.Reversal.Status == RunCompleted || r.Reversal.Status == RunFailed
}

// PlanSettlementRunReversal sets a run's queued reversal running and
// returns its batches over the orders the run settled, those of a
// reversal already running too. A reversal that ended, or a run without
// one, has none.
func (e *Endpoints) PlanSettlementRunReversal(ctx context.Context, id uuid.UUID) ([]int32, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || reversalEnded(r) {
		return nil, err
	}
	if err := e.reversalNotCancelled(ctx, r); err != nil {
		return nil, err
	}
	n, err := settledCount(ctx, tx, r.ID)
	if err != nil || r.Reversal.Status == RunRunning {
		return batchesOf(n), err
	}
	if _, _, err := e.actable(ctx, tx, r); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET reversal_status = 'running', version = version + 1, updated_by = $2 WHERE id = $1`,
		r.ID, p.ID); err != nil {
		return nil, fmt.Errorf("controlling: start the reversal of settlement run %s: %w", r.ID, err)
	}
	if err := e.Reversals.Report(ctx, r.Reversal.OperationID, 0, int64(n)); err != nil {
		return nil, fmt.Errorf("controlling: progress of the reversal of settlement run %s: %w", r.ID, err)
	}
	return batchesOf(n), audit.Record(ctx, "controlling.settlement_run.plan_reversal", "controlling.settlement_run", r.ID,
		map[string]any{"legal_entity_id": r.LegalEntityID, "orders_to_reverse": n})
}

// workingReversal is a run whose reversal goes on, held FOR UPDATE: its
// reversal running, its Operation not cancelled and the run's company one
// its requester may still act in; working is false for a run whose
// reversal is not running.
func (e *Endpoints) workingReversal(ctx context.Context, tx pgx.Tx, id uuid.UUID) (settlementRun, bool, error) {
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || r.Reversal == nil || r.Reversal.Status != RunRunning {
		return r, false, err
	}
	if err := e.reversalNotCancelled(ctx, r); err != nil {
		return r, false, err
	}
	if _, _, err := e.actable(ctx, tx, r); err != nil {
		return r, false, err
	}
	return r, true, nil
}

// settledOrder is an order a run settled, with its settlement and the
// settlement's entry.
type settledOrder struct {
	Order, Settlement, Entry uuid.UUID
}

// ReverseSettlementBatch reverses the settlements of the batch's orders
// of a run whose reversal is running and that have no outcome in it yet,
// in id order, each through reverseSettlement under its own savepoint: a
// business problem rolls back that order's work alone and is recorded as
// its refusal, so the others go on; an error of the machinery fails the
// batch, which is tried again. The batch's entries' locks and then its
// orders FOR UPDATE, in id order, are all taken before the first reversal
// posts. A run whose reversal is not running is left alone.
func (e *Endpoints) ReverseSettlementBatch(ctx context.Context, id uuid.UUID, batch int32) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, working, err := e.workingReversal(ctx, tx, id)
	if err != nil || !working {
		return err
	}
	n, err := settledCount(ctx, tx, r.ID)
	if err != nil {
		return err
	}
	from := min(int(batch)*runBatch, n)
	rows, _ := tx.Query(ctx, `SELECT b.internal_order_id, b.settlement_id, s.journal_entry_id
		FROM (SELECT x.tenant_id, x.internal_order_id, x.settlement_id FROM controlling.settlement_run_order x WHERE x.run_id = $1 AND x.outcome = 'settled'
			ORDER BY x.internal_order_id LIMIT $2 OFFSET $3) AS b
		JOIN controlling.order_settlement s ON s.tenant_id = b.tenant_id AND s.id = b.settlement_id
		WHERE NOT EXISTS (SELECT FROM controlling.settlement_run_reversal_order y WHERE y.tenant_id = b.tenant_id AND y.run_id = $1
			AND y.internal_order_id = b.internal_order_id)
		ORDER BY b.internal_order_id`, r.ID, runBatch, from)
	pending, err := pgx.CollectRows(rows, pgx.RowToStructByPos[settledOrder])
	if err != nil {
		return fmt.Errorf("controlling: orders of batch %d of the reversal of settlement run %s: %w", batch, r.ID, err)
	}
	if err := e.holdForReversal(ctx, tx, pending); err != nil {
		return err
	}
	for _, so := range pending {
		if err := e.reverseInRun(ctx, tx, p, r, so); err != nil {
			return err
		}
	}
	return e.Reversals.Report(ctx, r.Reversal.OperationID, int64(min(from+runBatch, n)), int64(n))
}

// holdForReversal takes the batch's settlements' entry locks and then
// its orders FOR UPDATE in id order (the orders come in id order).
func (e *Endpoints) holdForReversal(ctx context.Context, tx pgx.Tx, batch []settledOrder) error {
	entries, orders := make([]uuid.UUID, len(batch)), make([]uuid.UUID, len(batch))
	for i, so := range batch {
		entries[i], orders[i] = so.Entry, so.Order
	}
	if err := e.Postings.LockEntries(ctx, entries); err != nil {
		return fmt.Errorf("controlling: lock the entries of %d settlements: %w", len(entries), err)
	}
	rows, _ := tx.Query(ctx, `SELECT o.id FROM controlling.internal_order o WHERE o.id = ANY($1) ORDER BY o.id FOR UPDATE OF o`, orders)
	_, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return errs.Wrapf(err, "controlling: lock %d orders", len(orders))
}

// reverseInRun reverses one settlement of a run under a savepoint, as
// its order's own reversal does, and records its outcome.
func (e *Endpoints) reverseInRun(ctx context.Context, tx pgx.Tx, p reqctx.Principal, r settlementRun, so settledOrder) error {
	why, err := inSavepoint(ctx, tx, fmt.Sprintf("order %s of the reversal of settlement run %s", so.Order, r.ID), func() error {
		o, le, exp, err := e.orderInCompany(ctx, tx, so.Order, true, orderNotFound)
		if err != nil {
			return err
		}
		s, err := scanReversedSettlement(tx.QueryRow(ctx, reversedSettlementSQL+` WHERE s.id = $1`, so.Settlement))
		if err != nil {
			return fmt.Errorf("controlling: read settlement %s: %w", so.Settlement, err)
		}
		_, err = e.reverseSettlement(ctx, tx, p, o, le, exp, s)
		return err
	})
	if err != nil {
		return err
	}
	outcome := reversalReversed
	var code, detail *string
	if why != nil {
		outcome, code, detail = reversalRefused, &why.Code, &why.Detail
	}
	if _, err := tx.Exec(ctx, `INSERT INTO controlling.settlement_run_reversal_order (tenant_id, run_id, internal_order_id, outcome, refusal_code, refusal_detail)
		VALUES ($1, $2, $3, $4, $5, $6)`, p.TenantID, r.ID, so.Order, outcome, code, detail); err != nil {
		return fmt.Errorf("controlling: outcome of order %s in the reversal of settlement run %s: %w", so.Order, r.ID, err)
	}
	return nil
}

// reversalOutcome is a completed reversal's outcome: reversed when it
// refused none, not_reversed when it reversed none, partly_reversed else.
func reversalOutcome(c runCounts) string {
	switch {
	case c.reversalRefused == 0:
		return "reversed"
	case c.reversed == 0:
		return "not_reversed"
	}
	return "partly_reversed"
}

// FinishSettlementRunReversal completes a run's running reversal once each
// order the run settled has an outcome in it, succeeds its Operation and
// audits it with its counts. A run whose reversal is not running is left
// alone.
func (e *Endpoints) FinishSettlementRunReversal(ctx context.Context, id uuid.UUID) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, working, err := e.workingReversal(ctx, tx, id)
	if err != nil || !working {
		return err
	}
	counts, err := runCountsOf(ctx, tx, []uuid.UUID{r.ID})
	if err != nil {
		return err
	}
	c := counts[r.ID]
	if open := c.settled - c.reversed - c.reversalRefused; open != 0 {
		return fmt.Errorf("controlling: the reversal of settlement run %s has %d orders without an outcome", r.ID, open)
	}
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET reversal_status = 'completed', version = version + 1, updated_by = $2 WHERE id = $1`,
		r.ID, p.ID); err != nil {
		return fmt.Errorf("controlling: complete the reversal of settlement run %s: %w", r.ID, err)
	}
	outcome := reversalOutcome(c)
	if err := e.Reversals.Succeed(ctx, r.Reversal.OperationID, settlementRunPath(r.ID), map[string]any{"run_id": r.ID, "reversal": outcome}); err != nil {
		return fmt.Errorf("controlling: succeed the operation of the reversal of settlement run %s: %w", r.ID, err)
	}
	return audit.Record(ctx, "controlling.settlement_run.complete_reversal", "controlling.settlement_run", r.ID, map[string]any{
		"legal_entity_id": r.LegalEntityID, "outcome": outcome, "orders_to_reverse": c.settled, "orders_reversed": c.reversed,
		"orders_refused": c.reversalRefused})
}

// FailSettlementRunReversal sets a run's queued or running reversal failed
// with the problem that stopped it, audits it and fails its Operation with
// the problem, unless it was cancelled, its final status. The settlements
// its batches reversed stay reversed. A reversal that ended, or a run
// without one, is left alone.
func (e *Endpoints) FailSettlementRunReversal(ctx context.Context, id uuid.UUID, why *problem.Problem) error {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	r, err := lockSettlementRun(ctx, tx, id)
	if err != nil || reversalEnded(r) {
		return err
	}
	failure, _ := json.Marshal(map[string]string{"code": why.Code, "detail": why.Detail}) // two strings always encode
	if _, err := tx.Exec(ctx, `UPDATE controlling.settlement_run SET reversal_status = 'failed', reversal_error = $2, version = version + 1, updated_by = $3
		WHERE id = $1`, id, failure, p.ID); err != nil {
		return fmt.Errorf("controlling: fail the reversal of settlement run %s: %w", id, err)
	}
	cancelled, err := e.Reversals.Cancelled(ctx, r.Reversal.OperationID, true)
	if err != nil {
		return fmt.Errorf("controlling: the operation of the reversal of settlement run %s: %w", id, err)
	}
	if !cancelled {
		if err := e.Reversals.Fail(ctx, r.Reversal.OperationID, why); err != nil {
			return fmt.Errorf("controlling: fail the operation of the reversal of settlement run %s: %w", id, err)
		}
	}
	return audit.Record(ctx, "controlling.settlement_run.fail_reversal", "controlling.settlement_run", id, map[string]any{
		"legal_entity_id": r.LegalEntityID, "code": why.Code, "detail": why.Detail})
}

// UnfinishedSettlementRunReversals lists the runs whose reversal is queued
// or running in the transaction's tenant, by run with the reversal's
// Operation: the work of the in-process runner of a cell without a
// workflow engine, which takes up a reversal whose Operation was cancelled
// too, so that its next step fails it.
func (e *Endpoints) UnfinishedSettlementRunReversals(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error) {
	rows, _ := tx.Query(ctx, `SELECT id, reversal_operation_id FROM controlling.settlement_run WHERE reversal_status IN ('queued', 'running')`)
	out := map[uuid.UUID]uuid.UUID{}
	var run, op uuid.UUID
	_, err := pgx.ForEachRow(rows, []any{&run, &op}, func() error { out[run] = op; return nil })
	return out, errs.Wrapf(err, "controlling: unfinished settlement run reversals")
}
