package workflows

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/workflow"

	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/uow"
	"github.com/mustie7iy/agentic-erp/internal/platform/worker"
)

// Settlement runs (ADR-0064 As built T60l): the request queues a run of a
// company's internal orders with its Operation; the dispatcher starts
// SettlementRun for it, whose activities select the run's orders, settle
// them in batches, one transaction each, and finish the run, or fail it
// on a business problem, as a depreciation run's do (batchSteps). A run's
// reversal (As built T60n) is queued with an Operation of its own, and
// SettlementRunReversal reverses the run's settlements the same way. The
// workflows context reaches controlling through the Settlement port,
// which the composition root wires to it.

// SettleKind is the kind of a settlement run's Operation
// (controlling.KindSettle, which the composition root's test holds equal).
const SettleKind = "controlling.settle"

// ReverseSettlementKind is the kind of a settlement run's reversal's
// Operation (controlling.KindReverseSettlement, which the composition
// root's test holds equal; ADR-0064 As built T60n).
const ReverseSettlementKind = "controlling.reverse_settlement"

// Settlement is a settlement run's work as the controlling context does
// it, each step in the transaction and as the principal the caller set up
// (uow): select the run's orders and list its batches, settle a batch,
// finish the run, and fail it with a problem. Each is idempotent.
type Settlement interface {
	PlanSettlementRun(ctx context.Context, run uuid.UUID) ([]int32, error)
	SettleSettlementBatch(ctx context.Context, run uuid.UUID, batch int32) error
	FinishSettlementRun(ctx context.Context, run uuid.UUID) error
	FailSettlementRun(ctx context.Context, run uuid.UUID, why *problem.Problem) error
	// UnfinishedSettlementRuns lists the runs queued or running in the
	// transaction's tenant, by run with its Operation: the in-process
	// runner's work.
	UnfinishedSettlementRuns(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error)
	// The steps of a run's reversal (T60n), as the run's own: start it and
	// list its batches, reverse a batch, finish it, fail it; and the runs
	// whose reversal is queued or running, by run with its Operation.
	PlanSettlementRunReversal(ctx context.Context, run uuid.UUID) ([]int32, error)
	ReverseSettlementBatch(ctx context.Context, run uuid.UUID, batch int32) error
	FinishSettlementRunReversal(ctx context.Context, run uuid.UUID) error
	FailSettlementRunReversal(ctx context.Context, run uuid.UUID, why *problem.Problem) error
	UnfinishedSettlementRunReversals(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error)
}

// SettlementInput names the run a SettlementRun workflow carries out.
type SettlementInput struct {
	TenantID    uuid.UUID `json:"tenant_id"`
	RunID       uuid.UUID `json:"run_id"`
	OperationID uuid.UUID `json:"operation_id"`
}

// SettlementWorkflow is the registered name of SettlementRun.
const SettlementWorkflow = "SettlementRun"

// SettlementWorkflowID is the id of a run's workflow:
// {tenant}-settlement_run-{run} (ADR-0012, the run as business key).
func SettlementWorkflowID(tenant, run uuid.UUID) string {
	return fmt.Sprintf("%s-settlement_run-%s", tenant, run)
}

// SettlementReversalWorkflow is the registered name of
// SettlementRunReversal.
const SettlementReversalWorkflow = "SettlementRunReversal"

// SettlementReversalWorkflowID is the id of a run's reversal's workflow:
// {tenant}-settlement_run-{run}-reversal, the run being reversed once.
func SettlementReversalWorkflowID(tenant, run uuid.UUID) string {
	return SettlementWorkflowID(tenant, run) + "-reversal"
}

// reversalInterrupted is the problem a run's reversal fails with when a
// step's error outlasts its retries.
func reversalInterrupted() problem.Problem {
	return *problem.New(http.StatusInternalServerError, "platform.internal", "Internal error", "The settlement run's reversal stopped on an error that "+
		"outlasted its retries; the settlements already reversed stay reversed, and the others are reversed one at a time.")
}

// settlementInterrupted is the problem a run fails with when a step's
// error outlasts its retries, which frees its company for a new run.
func settlementInterrupted() problem.Problem {
	return *problem.New(http.StatusInternalServerError, "platform.internal", "Internal error", "The settlement run stopped on an error that outlasted "+
		"its retries; the orders already settled stay settled, and a new run of the period settles the others.")
}

// SettlementRun carries out a settlement run as DepreciationRun carries
// out a depreciation run: on a disconnected context, so the step under way
// commits or not as a whole; a failure of the machinery tried five times
// with backoff (ADR-0012), one that outlasts them failing the run as an
// internal error and the workflow with it; a business problem, a
// cancelled Operation's controlling.settlement_run_cancelled and a
// requester no longer active included, failing the run without a retry;
// and the run's failure tried until it is recorded (recording). The steps
// return Future.Get's error unwrapped, as DepreciationRun's do.
func SettlementRun(ctx workflow.Context, in SettlementInput) error {
	var a *Settlements
	return batchWorkflow(ctx, in.TenantID, in, batchActivities{plan: a.PlanSettlementRun, post: a.SettleSettlementBatch,
		finish: a.FinishSettlementRun, fail: a.FailSettlementRun}, settlementInterrupted)
}

// SettlementRunReversal carries out a run's reversal (T60n) as
// SettlementRun carries out the run, through the reversal's steps: a
// business problem, a cancelled Operation's
// controlling.settlement_run_reversal_cancelled and a requester no longer
// active included, fails the reversal without a retry; the batches
// reversed before stay reversed.
func SettlementRunReversal(ctx workflow.Context, in SettlementInput) error {
	var a *Settlements
	return batchWorkflow(ctx, in.TenantID, in, batchActivities{plan: a.PlanSettlementRunReversal, post: a.ReverseSettlementBatch,
		finish: a.FinishSettlementRunReversal, fail: a.FailSettlementRunReversal}, reversalInterrupted)
}

// Settlements holds the settlement run's activities: each runs one step
// of the controlling context in a transaction of the run's tenant, as the
// person who started the run (the Operation's requester).
type Settlements struct {
	Pool       *database.Pool
	AppRole    string // erp_app: in the tenant's scope
	WorkerRole string // erp_worker: finds the tenants with runs to carry out (Settler)
	Runs       Settlement
	Actors     Actors
	Now        func() time.Time
	// Begin starts transactions; nil means Pool.Begin. Tests inject failures.
	Begin database.BeginFunc
}

func (s *Settlements) begin(ctx context.Context, sc database.Scope) (pgx.Tx, error) {
	return database.BeginActive(ctx, s.Pool, s.Begin, sc)
}

// step runs fn in one transaction of the run's tenant as its requester; a
// business problem comes back as the non-retryable error the workflow
// records. The steps that do the run's work need their requester still
// active (working): one blocked or deprovisioned since the start is
// refused with identity.principal_blocked (PO 2026-11-03), which fails
// the run; the orders settled before stay settled. The failure's step
// records how the run ended whatever their status.
func (s *Settlements) step(ctx context.Context, in SettlementInput, acting bool, fn func(ctx context.Context) error) error {
	what := "settlement run " + in.RunID.String()
	actor := requester
	if acting {
		actor = working
	}
	return asProblem(uow.Job{Begin: s.begin, Scope: database.Scope{Role: s.AppRole, TenantID: in.TenantID}, Now: s.Now,
		Name: "workflows: " + what}.As(ctx, actor(s.Actors, in.OperationID, what), fn))
}

// PlanSettlementRun selects the run's orders and returns its batches.
func (s *Settlements) PlanSettlementRun(ctx context.Context, in SettlementInput) ([]int32, error) {
	var batches []int32
	err := s.step(ctx, in, true, func(ctx context.Context) error {
		var err error
		batches, err = s.Runs.PlanSettlementRun(ctx, in.RunID)
		return err
	})
	return batches, err
}

// SettleSettlementBatch settles one batch of the run's orders.
func (s *Settlements) SettleSettlementBatch(ctx context.Context, in SettlementInput, batch int32) error {
	return s.step(ctx, in, true, func(ctx context.Context) error { return s.Runs.SettleSettlementBatch(ctx, in.RunID, batch) })
}

// FinishSettlementRun completes the run.
func (s *Settlements) FinishSettlementRun(ctx context.Context, in SettlementInput) error {
	return s.step(ctx, in, true, func(ctx context.Context) error { return s.Runs.FinishSettlementRun(ctx, in.RunID) })
}

// FailSettlementRun sets the run failed with the problem that stopped it.
func (s *Settlements) FailSettlementRun(ctx context.Context, in SettlementInput, why problem.Problem) error {
	return s.step(ctx, in, false, func(ctx context.Context) error { return s.Runs.FailSettlementRun(ctx, in.RunID, &why) })
}

// PlanSettlementRunReversal starts the run's reversal and returns its
// batches.
func (s *Settlements) PlanSettlementRunReversal(ctx context.Context, in SettlementInput) ([]int32, error) {
	var batches []int32
	err := s.step(ctx, in, true, func(ctx context.Context) error {
		var err error
		batches, err = s.Runs.PlanSettlementRunReversal(ctx, in.RunID)
		return err
	})
	return batches, err
}

// ReverseSettlementBatch reverses one batch of the settlements the run
// posted.
func (s *Settlements) ReverseSettlementBatch(ctx context.Context, in SettlementInput, batch int32) error {
	return s.step(ctx, in, true, func(ctx context.Context) error { return s.Runs.ReverseSettlementBatch(ctx, in.RunID, batch) })
}

// FinishSettlementRunReversal completes the run's reversal.
func (s *Settlements) FinishSettlementRunReversal(ctx context.Context, in SettlementInput) error {
	return s.step(ctx, in, true, func(ctx context.Context) error { return s.Runs.FinishSettlementRunReversal(ctx, in.RunID) })
}

// FailSettlementRunReversal sets the run's reversal failed with the
// problem that stopped it.
func (s *Settlements) FailSettlementRunReversal(ctx context.Context, in SettlementInput, why problem.Problem) error {
	return s.step(ctx, in, false, func(ctx context.Context) error { return s.Runs.FailSettlementRunReversal(ctx, in.RunID, &why) })
}

// Settler is the in-process settlement run worker of a cell without a
// workflow engine, as the Depreciator is for depreciation runs: each round
// it carries out, with the steps the workflow runs, every run of every
// tenant still queued or running.
type Settler struct {
	Settlements *Settlements
	Interval    time.Duration // between rounds; default 1 second
	Log         *slog.Logger
}

// Settle carries out one run: the steps of the workflow, in order, each
// called directly in its own transaction.
func (w *Settler) Settle(ctx context.Context, in SettlementInput) error {
	s := w.Settlements
	return batchSteps{
		plan:   func() ([]int32, error) { return s.PlanSettlementRun(ctx, in) },
		post:   func(batch int32) error { return s.SettleSettlementBatch(ctx, in, batch) },
		finish: func() error { return s.FinishSettlementRun(ctx, in) },
		fail:   func(why problem.Problem) error { return s.FailSettlementRun(ctx, in, why) },
	}.run()
}

// Reverse carries out one run's reversal: the steps of its workflow, in
// order, each called directly in its own transaction.
func (w *Settler) Reverse(ctx context.Context, in SettlementInput) error {
	s := w.Settlements
	return batchSteps{
		plan:   func() ([]int32, error) { return s.PlanSettlementRunReversal(ctx, in) },
		post:   func(batch int32) error { return s.ReverseSettlementBatch(ctx, in, batch) },
		finish: func() error { return s.FinishSettlementRunReversal(ctx, in) },
		fail:   func(why problem.Problem) error { return s.FailSettlementRunReversal(ctx, in, why) },
	}.run()
}

// RunOnce carries out every unfinished run, then every unfinished run's
// reversal, and returns how many it ended.
func (w *Settler) RunOnce(ctx context.Context) (int, error) {
	s := w.Settlements
	var failures []error
	n := 0
	for _, kind := range []struct {
		name, what string
		list       func(context.Context, pgx.Tx) (map[uuid.UUID]uuid.UUID, error)
		carry      func(context.Context, SettlementInput) error
	}{
		{SettleKind, "run", s.Runs.UnfinishedSettlementRuns, w.Settle},
		{ReverseSettlementKind, "reversal of run", s.Runs.UnfinishedSettlementRunReversals, w.Reverse},
	} {
		runs, err := unfinishedRuns(ctx, s.begin, s.AppRole, s.WorkerRole, kind.name, kind.list)
		failures = append(failures, err)
		for _, r := range runs {
			if err := kind.carry(ctx, SettlementInput{TenantID: r.tenant, RunID: r.run, OperationID: r.operation}); err != nil {
				failures = append(failures, fmt.Errorf("settlement runs: %s %s: %w", kind.what, r.run, err))
				continue
			}
			n++
		}
	}
	return n, errors.Join(failures...)
}

// Run carries out runs until ctx ends; errors are logged and retried after
// the interval.
func (w *Settler) Run(ctx context.Context) {
	worker.Loop(ctx, w.Interval, time.Second, func(ctx context.Context) (bool, error) {
		n, err := w.RunOnce(ctx)
		if n > 0 && !worker.Failed(ctx, err) {
			w.Log.InfoContext(ctx, "settlement runs ended", "count", n)
		}
		return false, err
	}, w.Log, "settlement runs failed")
}
