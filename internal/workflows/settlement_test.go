package workflows_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.temporal.io/sdk/testsuite"
	sdkworkflow "go.temporal.io/sdk/workflow"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/database"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// Settlement runs (ADR-0064 As built T60l): the workflow selects the
// run's orders, settles them in batches and finishes the run, through the
// controlling context's port, or fails it.

type settleScenario struct {
	e fixture.Env
	s *workflows.Settlements
}

// settleSetup is a tenant whose company 2000 has order A, ruled to the
// sales cost center, and order C without a rule, each charged EUR 10.00
// in May 2026. The test's runs are carried out by the test, never by the
// dispatcher: at the end their Operations still without a workflow are
// marked as taken, as mrpSetup's.
func settleSetup(t *testing.T) *settleScenario {
	t.Helper()
	e := fixture.NewWith(t, nil, nil, "controlling.order.read", "controlling.order.write", "controlling.order.release", "controlling.order.settle",
		"ledger.entry.read", "ledger.entry.post", "platform.operation.read", "platform.operation.cancel")
	t.Cleanup(func() {
		pgtest.Exec(t, `UPDATE platform.operation SET workflow_id = 'carried out by the test', version = version + 1
			WHERE tenant_id = $1 AND kind = $2 AND workflow_id IS NULL`, e.Tenant.ID, workflows.SettleKind)
	})
	c := e.CostCenters(t, nil)
	office, bank := e.Account(t, "2000", "520000"), e.Account(t, "2000", "100000")
	for _, code := range []string{"A", "C"} {
		o, _ := e.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": %q, "name": "Order %s", "responsible_cost_center_id": %q}`,
			e.DE, code, code, c.Admin), "")
		path := "/v1/internal-orders/" + o["id"].(string)
		e.Must(200, "POST", path+":release", "", `"1"`)
		if code == "A" {
			e.Must(200, "PATCH", path+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id": %q}`, c.Sales), `"2"`)
		}
		e.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-05-10", "posting_date": "2026-05-10",
			"currency": "EUR", "lines": [{"account_id": %q, "amount": {"amount": "10.00", "currency": "EUR"}, "internal_order_id": %q},
			{"account_id": %q, "amount": {"amount": "-10.00", "currency": "EUR"}}]}`, e.DE, office, o["id"], bank), "")
	}
	return &settleScenario{e: e, s: &workflows.Settlements{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker",
		Runs: app.Controlling(app.Config{}), Actors: identity.Actors{}}}
}

// start starts a run of company 2000 up to May 2026.
func (s *settleScenario) start(t *testing.T) workflows.SettlementInput {
	t.Helper()
	op, _ := s.e.Must(202, "POST", "/v1/internal-order-settlement-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 5}`,
		s.e.DE), "")
	run := uuid.MustParse(strings.TrimPrefix(op["resource"].(string), "/v1/internal-order-settlement-runs/"))
	return workflows.SettlementInput{TenantID: s.e.Tenant.ID, RunID: run, OperationID: uuid.MustParse(op["id"].(string))}
}

// settleStateOf is the run's status, problem and outcomes, and its
// Operation's status.
func settleStateOf(t *testing.T, in workflows.SettlementInput) string {
	t.Helper()
	var run, code, outcomes, op string
	pgtest.Scan(t, `SELECT r.status, coalesce(r.error->>'code', ''), coalesce((SELECT string_agg(x.outcome, ' ' ORDER BY x.outcome)
			FROM controlling.settlement_run_order x WHERE x.tenant_id = r.tenant_id AND x.run_id = r.id), ''), o.status
		FROM controlling.settlement_run r JOIN platform.operation o ON o.id = r.operation_id WHERE r.id = $1`, []any{in.RunID}, &run, &code, &outcomes, &op)
	return fmt.Sprintf("%s %s [%s] %s", run, code, outcomes, op)
}

// runSettlement runs the workflow in the SDK's test environment with the
// real activities against the package database.
func (s *settleScenario) runSettlement(t *testing.T, in workflows.SettlementInput, setup ...func(*testsuite.TestWorkflowEnvironment)) error {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	env := workflowEnv(&suite)
	for _, f := range setup {
		f(env)
	}
	env.RegisterWorkflowWithOptions(workflows.SettlementRun, sdkworkflow.RegisterOptions{Name: workflows.SettlementWorkflow})
	env.RegisterActivity(s.s)
	env.ExecuteWorkflow(workflows.SettlementWorkflow, in)
	if !env.IsWorkflowCompleted() {
		t.Fatal("workflow did not complete")
	}
	return env.GetWorkflowError()
}

// TestSettlementRunWorkflow: the workflow carries a run out: A settled, C
// refused, the run completed and its Operation succeeded; one whose
// Operation was cancelled fails with controlling.settlement_run_cancelled,
// its Operation staying cancelled.
func TestSettlementRunWorkflow(t *testing.T) {
	s := settleSetup(t)
	in := s.start(t)
	if err := s.runSettlement(t, in); err != nil {
		t.Fatalf("the run: %v", err)
	}
	if got := settleStateOf(t, in); got != "completed  [refused settled] succeeded" {
		t.Errorf("the run: got %s, want it completed, A settled and C refused, its Operation succeeded", got)
	}
	again := s.start(t)
	path := "/v1/operations/" + again.OperationID.String()
	_, tag := s.e.Must(200, "GET", path, "", "")
	s.e.Must(200, "POST", path+":cancel", "", tag)
	if err := s.runSettlement(t, again); err != nil {
		t.Fatalf("the cancelled run: %v", err)
	}
	if got := settleStateOf(t, again); got != "failed controlling.settlement_run_cancelled [] cancelled" {
		t.Errorf("the cancelled run: got %s, want it failed with controlling.settlement_run_cancelled, its Operation cancelled", got)
	}
}

// stuckSettlements is the controlling context with every batch failing
// on the machinery.
type stuckSettlements struct {
	workflows.Settlement
	tries *atomic.Int32
}

func (s stuckSettlements) SettleSettlementBatch(context.Context, uuid.UUID, int32) error {
	s.tries.Add(1)
	return errors.New("ledger unreachable")
}

// TestSettlementRunInterrupted: a batch failing on the machinery is tried
// five times; then the run fails as an internal error, freeing its
// company, its Operation fails with it, and so does the workflow.
func TestSettlementRunInterrupted(t *testing.T) {
	s := settleSetup(t)
	tries := &atomic.Int32{}
	s.s.Runs = stuckSettlements{Settlement: app.Controlling(app.Config{}), tries: tries}
	in := s.start(t)
	if err := s.runSettlement(t, in); err == nil || !strings.Contains(err.Error(), "ledger unreachable") {
		t.Errorf("the workflow: got %v, want the batch's error", err)
	}
	if n := tries.Load(); n != 5 {
		t.Errorf("the batch's tries: got %d, want 5", n)
	}
	if got := settleStateOf(t, in); got != "failed platform.internal [] failed" {
		t.Errorf("the run: got %s, want it and its Operation failed with platform.internal", got)
	}
	s.start(t) // the company is free again
}

// TestSettlementRunRequesterBlocked: a requester blocked after the start
// (PO 2026-11-03) fails the run at its next step with
// identity.principal_blocked, on the run and its Operation; nothing is
// settled.
func TestSettlementRunRequesterBlocked(t *testing.T) {
	s := settleSetup(t)
	in := s.start(t)
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE id = $1`, s.e.Tenant.Human.ID)
	if err := s.runSettlement(t, in); err != nil {
		t.Fatalf("the workflow: got %v, want it ended without an error", err)
	}
	if got := settleStateOf(t, in); got != "failed identity.principal_blocked [] failed" {
		t.Errorf("the run: got %s, want it and its Operation failed with identity.principal_blocked", got)
	}
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'active', version = version + 1 WHERE id = $1`, s.e.Tenant.Human.ID)
}

// TestDispatchSettlement: a queued run's Operation becomes a SettlementRun
// named by the run, once.
func TestDispatchSettlement(t *testing.T) {
	s := settleSetup(t)
	in := s.start(t)
	engine := &fakeEngine{}
	d := &workflows.Dispatcher{Pool: pgtest.Pool(t), WorkerRole: "erp_worker", Client: engine, Queue: "erp-test"}
	ctx := context.Background()
	id := workflows.SettlementWorkflowID(in.TenantID, in.RunID)
	if want := fmt.Sprintf("%s-settlement_run-%s", in.TenantID, in.RunID); id != want {
		t.Errorf("workflow id: got %s, want %s", id, want)
	}
	for range 2 {
		if _, err := d.RunOnce(ctx); err != nil {
			t.Fatalf("round: %v", err)
		}
	}
	var ours []string
	for _, st := range engine.started {
		if st.ID == id {
			ours = append(ours, fmt.Sprint(st.Name, " ", st.Queue, " ", st.Args[0] == in))
		}
	}
	if len(ours) != 1 || ours[0] != "SettlementRun erp-test true" {
		t.Errorf("started: got %v, want the run's workflow once with its input", ours)
	}
}

// TestSettler: without a workflow engine the runner carries a queued run
// out with the workflow's steps; a step failing on the machinery is
// reported naming the run and tried again the next round, and the loop
// logs the runs it ended.
func TestSettler(t *testing.T) {
	s := settleSetup(t)
	logs := &pgtest.SyncBuffer{}
	w := &workflows.Settler{Settlements: s.s, Log: slog.New(slog.NewTextHandler(logs, nil))}
	ctx := context.Background()
	in := s.start(t)
	s.s.Begin = func(ctx context.Context, scope database.Scope) (pgx.Tx, error) {
		if scope.TenantID == s.e.Tenant.ID && !scope.ReadOnly {
			return nil, errors.New("database down")
		}
		return pgtest.Pool(t).Begin(ctx, scope)
	}
	if _, err := w.RunOnce(ctx); err == nil || !strings.Contains(err.Error(), in.RunID.String()) {
		t.Errorf("a step failing: got %v, want the run named", err)
	}
	s.s.Begin = nil
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { w.Run(runCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	pgtest.Eventually(t, 10*time.Second, func() bool { return strings.Contains(logs.String(), "settlement runs ended") },
		"the runner did not log the runs it ended: %s", logs)
	if got := settleStateOf(t, in); got != "completed  [refused settled] succeeded" {
		t.Errorf("the run: got %s, want it completed", got)
	}
}

// TestSettlerFailsACancelledRun: without a workflow engine, a run whose
// Operation was cancelled fails at its plan with
// controlling.settlement_run_cancelled, its Operation staying cancelled,
// and the runner reports no error.
func TestSettlerFailsACancelledRun(t *testing.T) {
	s := settleSetup(t)
	in := s.start(t)
	path := "/v1/operations/" + in.OperationID.String()
	_, tag := s.e.Must(200, "GET", path, "", "")
	s.e.Must(200, "POST", path+":cancel", "", tag)
	w := &workflows.Settler{Settlements: s.s, Log: slog.New(slog.DiscardHandler)}
	if err := w.Settle(context.Background(), in); err != nil {
		t.Fatalf("the run: got %v, want it failed without an error", err)
	}
	if got := settleStateOf(t, in); got != "failed controlling.settlement_run_cancelled [] cancelled" {
		t.Errorf("the run: got %s, want it failed with controlling.settlement_run_cancelled, its Operation cancelled", got)
	}
}
