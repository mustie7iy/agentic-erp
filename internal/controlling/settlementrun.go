package controlling

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Settlement runs (ADR-0064 As built T60l): a person settles a company's
// internal orders up to a period in one run. The request writes the run
// queued with its Operation; the workflows context (or its in-process
// runner) carries it out through PlanSettlementRun, SettleSettlementBatch,
// FinishSettlementRun and FailSettlementRun (settlementrunwork.go), each
// order through the single order's settlement (settleOrder).

// KindSettle is the kind of a settlement run's Operation
// (workflows.SettleKind, which the composition root's test holds equal).
const KindSettle = "controlling.settle"

// Run statuses: queued by the request, running once its orders are
// selected, then completed or failed.
const (
	RunQueued    = "queued"
	RunRunning   = "running"
	RunCompleted = "completed"
	RunFailed    = "failed"
)

// What became of an order a run selected.
const (
	outcomePending = "pending"
	outcomeSettled = "settled"
	outcomeNothing = "nothing_to_settle"
	outcomeRefused = "refused"
)

func init() {
	// One run queued or running per company: the application refuses a
	// second, naming the first; the index backs that up for a race.
	problem.RegisterConstraint("settlement_run_one_at_a_time", func() *problem.Problem {
		return problem.Conflict("controlling.settlement_run_in_progress", "A settlement run of the company is queued or running; one runs at a time.")
	})
}

// Runs keeps a run's Operation (operations context): Start writes it
// queued for the run's resource path in the request's transaction;
// Cancelled says whether it was cancelled (under its lock with lock);
// Report records the run's progress; Succeed and Fail finish it from the
// run's work.
type Runs interface {
	Start(ctx context.Context, resource string, request any) (gen.Operation, error)
	Cancelled(ctx context.Context, id uuid.UUID, lock bool) (bool, error)
	Report(ctx context.Context, id uuid.UUID, done, total int64) error
	Succeed(ctx context.Context, id uuid.UUID, resource string, result any) error
	Fail(ctx context.Context, id uuid.UUID, p *problem.Problem) error
}

// settlementRun is a row of controlling.settlement_run.
type settlementRun struct {
	ID, LegalEntityID, OperationID uuid.UUID
	FiscalYear, FiscalPeriod       int16
	PostingDate                    time.Time
	Named, Selected                []uuid.UUID
	Status                         string
	Error                          *gen.InternalOrderSettlementRunRefusal
	Version                        int32
	CreatedAt, UpdatedAt           time.Time
	CreatedBy, UpdatedBy           uuid.UUID
	Reversal                       *runReversalState // once asked for (T60n)
}

// runReversalState is a run's reversal (T60n), as its row carries it.
type runReversalState struct {
	Status      string
	OperationID uuid.UUID
	RequestedBy uuid.UUID
	RequestedAt time.Time
	Error       *gen.InternalOrderSettlementRunRefusal
}

// runCounts are what became of a run's orders, and what it settled; and
// what its reversal did with the orders it settled (T60n).
type runCounts struct {
	settled, nothing, refused int32
	amount                    money.Minor
	reversed, reversalRefused int32
	amountReversed            money.Minor
}

const settlementRunColumns = `id, legal_entity_id, operation_id, fiscal_year, fiscal_period, posting_date, named_order_ids, selected_order_ids, status, error,
	version, created_at, updated_at, created_by, updated_by, reversal_status, reversal_operation_id, reversal_requested_by, reversal_requested_at,
	reversal_error`

func scanSettlementRun(r pgx.Row) (settlementRun, error) {
	var x settlementRun
	var failure, reversalFailure []byte
	var status *string
	var rev runReversalState
	var op, by *uuid.UUID
	var at *time.Time
	err := r.Scan(&x.ID, &x.LegalEntityID, &x.OperationID, &x.FiscalYear, &x.FiscalPeriod, &x.PostingDate, &x.Named, &x.Selected, &x.Status, &failure, &x.Version,
		&x.CreatedAt, &x.UpdatedAt, &x.CreatedBy, &x.UpdatedBy, &status, &op, &by, &at, &reversalFailure)
	if err != nil {
		return x, fmt.Errorf("controlling: scan settlement run: %w", err)
	}
	x.Error = refusalOf(failure)
	if status != nil { // settlement_run_reversal_shape: the others are set with it
		rev.Status, rev.OperationID, rev.RequestedBy, rev.RequestedAt, rev.Error = *status, *op, *by, *at, refusalOf(reversalFailure)
		x.Reversal = &rev
	}
	return x, nil
}

// refusalOf is the problem a run's or its reversal's failure wrote, or
// nil for none.
func refusalOf(doc []byte) *gen.InternalOrderSettlementRunRefusal {
	if doc == nil {
		return nil
	}
	out := &gen.InternalOrderSettlementRunRefusal{}
	// A failure step wrote it from a refusal; a document that does not
	// decode shows as empty rather than failing the read.
	_ = json.Unmarshal(doc, out)
	return out
}

// settlementRunPath is a run's resource path.
func settlementRunPath(id uuid.UUID) string {
	return "/v1/internal-order-settlement-runs/" + id.String()
}

// runTarget is what a run or its preview names, checked: the company the
// caller may act in, the regular period and the orders named.
type runTarget struct {
	le     tenancy.Entity
	exp    int
	period ledger.FiscalPeriod
	named  []uuid.UUID
}

// target checks a run's request: a legal entity the caller may act in
// (422 request.reference_not_found), a regular period of its fiscal year
// and orders, when named, of the company (422
// controlling.settlement_run_orders_invalid).
func (e *Endpoints) target(ctx context.Context, tx pgx.Tx, req *gen.InternalOrderSettlementRunRequest) (runTarget, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return runTarget{}, err
	}
	le, err := tenancy.Accessible(ctx, e.LegalEntities, access, req.LegalEntityID, "legal_entity_id")
	if err != nil {
		return runTarget{}, err
	}
	le, exp, _, err := e.company(ctx, tx, le.ID)
	if err != nil {
		return runTarget{}, err
	}
	period, err := e.regularPeriod(ctx, le.ID, req.FiscalYear, req.FiscalPeriod)
	if err != nil {
		return runTarget{}, err
	}
	if req.InternalOrderIds != nil {
		if err := namedOrders(ctx, tx, le.ID, req.InternalOrderIds); err != nil {
			return runTarget{}, err
		}
	}
	return runTarget{le: le, exp: exp, period: period, named: req.InternalOrderIds}, nil
}

// namedOrders refuses an order named that is no order of the company,
// naming the first by its place in the list.
func namedOrders(ctx context.Context, tx pgx.Tx, le uuid.UUID, ids []uuid.UUID) error {
	var first *int32
	err := tx.QueryRow(ctx, `SELECT min(n.i)::int - 1 FROM unnest($2::uuid[]) WITH ORDINALITY AS n(id, i)
		WHERE NOT EXISTS (SELECT FROM controlling.internal_order o WHERE o.id = n.id AND o.legal_entity_id = $1)`, le, ids).Scan(&first)
	if err != nil {
		return fmt.Errorf("controlling: orders named for a settlement run: %w", err)
	}
	if first != nil {
		return problem.Unprocessable("controlling.settlement_run_orders_invalid", "An order named is none of the company's internal orders.",
			problem.FieldError{Field: fmt.Sprintf("internal_order_ids[%d]", *first), Code: "unknown", Message: "an internal order of the legal entity"})
	}
	return nil
}

// candidate is an order a run selects, with what it holds up to the
// period.
type candidate struct {
	order     Order
	unsettled ledger.OrderUnsettled
}

// selectOrders are the orders a run of the target selects, by code: the
// orders named, or else the company's released orders that hold a balance
// up to the period; each with what it holds.
func (e *Endpoints) selectOrders(ctx context.Context, tx pgx.Tx, t runTarget) ([]candidate, error) {
	cs, err := runSelection(ctx, tx, e.Ledger, t.le.ID, ledger.PeriodKey{FiscalYear: t.period.FiscalYear, Period: t.period.Number}, t.named, false)
	return cs, errs.Wrapf(err, "controlling: orders of a settlement run of %s", t.le.Code)
}

// unsettledReader reads what internal orders hold up to a period
// (ledger.AssignmentBalances.UnsettledOrders).
type unsettledReader interface {
	UnsettledOrders(ctx context.Context, le uuid.UUID, orders []uuid.UUID, upTo ledger.PeriodKey) (map[uuid.UUID]ledger.OrderUnsettled, error)
}

// runSelection is a settlement run's selection, which a close's settlement
// check shares (CloseChecks, T60p), so the two never disagree: the orders
// named, or else the company's released orders that hold a balance up to
// the period, by code, each with what it holds. laterLeftOut leaves out an
// order settled up to a later period by a settlement in force, as the
// close's check does (a run refuses it, notBeforeLastSettlement).
func runSelection(ctx context.Context, tx pgx.Tx, l unsettledReader, le uuid.UUID, upTo ledger.PeriodKey, named []uuid.UUID,
	laterLeftOut bool) ([]candidate, error) {
	rows, _ := tx.Query(ctx, `SELECT `+orderColumns+` FROM controlling.internal_order o
		WHERE legal_entity_id = $1 AND (CASE WHEN $2::uuid[] IS NULL THEN status = 'released' ELSE id = ANY($2) END)
			AND (NOT $3 OR NOT EXISTS (SELECT FROM controlling.order_settlement s WHERE s.tenant_id = o.tenant_id AND s.internal_order_id = o.id
				AND (s.fiscal_year, s.fiscal_period) > ($4, $5::smallint)
				AND NOT EXISTS (SELECT FROM controlling.order_settlement_reversal r WHERE r.tenant_id = s.tenant_id AND r.settlement_id = s.id)))
		ORDER BY code`, le, named, laterLeftOut, upTo.FiscalYear, upTo.Period)
	orders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Order, error) { return scanOrder(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: internal orders of %s: %w", le, err)
	}
	ids := make([]uuid.UUID, len(orders))
	for i, o := range orders {
		ids[i] = o.ID
	}
	held, err := l.UnsettledOrders(ctx, le, ids, upTo)
	if err != nil {
		return nil, fmt.Errorf("controlling: unsettled balances of the orders of %s: %w", le, err)
	}
	out := make([]candidate, 0, len(orders))
	for _, o := range orders {
		u, ok := held[o.ID]
		if ok || named != nil {
			out = append(out, candidate{order: o, unsettled: u})
		}
	}
	return out, nil
}

// byID are the candidates' order ids in the order a run's batches lock
// them: by id, as postings hold the orders they name (CostObjects.Orders).
// A batch holds all of its orders before it posts (SettleSettlementBatch),
// so it never waits for an order while it holds the number range.
func byID(cs []candidate) []uuid.UUID {
	ids := make([]uuid.UUID, len(cs))
	for i, c := range cs {
		ids[i] = c.order.ID
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	return ids
}

// StartInternalOrderSettlementRun implements POST
// /v1/internal-order-settlement-runs: the run is written queued with its
// Operation, unless a run of the company is queued or running (409
// controlling.settlement_run_in_progress naming it). Audited.
func (e *Endpoints) StartInternalOrderSettlementRun(ctx context.Context, req *gen.InternalOrderSettlementRunRequest,
	_ gen.StartInternalOrderSettlementRunParams) (gen.StartInternalOrderSettlementRunRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	t, err := e.target(ctx, tx, req)
	if err != nil {
		return nil, err
	}
	var other uuid.UUID
	switch err := tx.QueryRow(ctx, `SELECT id FROM controlling.settlement_run WHERE legal_entity_id = $1 AND status IN ('queued', 'running')`,
		t.le.ID).Scan(&other); {
	case err == nil:
		return nil, problem.Conflict("controlling.settlement_run_in_progress", fmt.Sprintf("Settlement run %s of company %s is queued or running; "+
			"one runs at a time.", settlementRunPath(other), t.le.Code))
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, fmt.Errorf("controlling: settlement runs in progress of %s: %w", t.le.Code, err)
	}
	id := uuid.Must(uuid.NewV7())
	op, err := e.Runs.Start(ctx, settlementRunPath(id), map[string]any{"legal_entity_id": t.le.ID, "fiscal_year": req.FiscalYear,
		"fiscal_period": req.FiscalPeriod, "internal_order_ids": t.named})
	if err != nil {
		return nil, fmt.Errorf("controlling: operation of settlement run %s: %w", id, err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO controlling.settlement_run (tenant_id, id, legal_entity_id, fiscal_year, fiscal_period, posting_date,
			named_order_ids, operation_id, created_by, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`, p.TenantID, id, t.le.ID,
		t.period.FiscalYear, t.period.Number, t.period.End, t.named, op.ID, p.ID); err != nil {
		return nil, fmt.Errorf("controlling: queue settlement run of %s: %w", t.le.Code, err)
	}
	err = audit.Record(ctx, "controlling.settlement_run.start", "controlling.settlement_run", id, map[string]any{"legal_entity_id": t.le.ID,
		"company_code": t.le.Code, "fiscal_year": t.period.FiscalYear, "fiscal_period": t.period.Number, "internal_order_ids": t.named,
		"operation_id": op.ID})
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: op}, err
}

// previewKey is a preview page's cursor: the last order's code.
type previewKey struct {
	Code string `json:"c"`
}

// PreviewInternalOrderSettlementRun implements POST
// /v1/internal-order-settlement-runs/preview: the orders a run would
// select with what each would settle or why it would be refused, by code,
// a page of them, and the totals of all.
func (e *Endpoints) PreviewInternalOrderSettlementRun(ctx context.Context, req *gen.InternalOrderSettlementRunRequest,
	params gen.PreviewInternalOrderSettlementRunParams) (gen.PreviewInternalOrderSettlementRunRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	size, after, scope, err := e.previewPage(req, params)
	if err != nil {
		return nil, err
	}
	out, err := e.previewOf(ctx, tx, req, after, size)
	if err != nil {
		return nil, err
	}
	if len(out.Items) > size {
		out.Items = out.Items[:size]
		tok, _ := e.Pages.Encode(scope, previewKey{Code: out.Items[size-1].InternalOrderCode}) // a string always encodes
		out.NextPageToken = gen.NewOptString(tok)
	}
	return &gen.InternalOrderSettlementRunPreviewHeaders{Response: out}, nil
}

// previewOf is the preview of a run's request: the totals of every order
// the run selects, and the orders after the cursor, one more than the
// page holds when there are more.
func (e *Endpoints) previewOf(ctx context.Context, tx pgx.Tx, req *gen.InternalOrderSettlementRunRequest, after string, size int) (
	gen.InternalOrderSettlementRunPreview, error) {
	t, err := e.target(ctx, tx, req)
	if err != nil {
		return gen.InternalOrderSettlementRunPreview{}, err
	}
	cs, err := e.selectOrders(ctx, tx, t)
	if err != nil {
		return gen.InternalOrderSettlementRunPreview{}, err
	}
	out := gen.InternalOrderSettlementRunPreview{LegalEntityID: t.le.ID, CompanyCode: t.le.Code, FiscalYear: int32(t.period.FiscalYear),
		FiscalPeriod: int32(t.period.Number), PostingDate: t.period.End, OrdersSelected: int32(len(cs)), Items: []gen.InternalOrderSettlementRunPreviewOrder{}}
	var amounts []money.Minor
	for _, c := range cs {
		item, err := e.previewOrder(ctx, tx, t, c)
		if err != nil {
			return gen.InternalOrderSettlementRunPreview{}, err
		}
		switch item.Outcome {
		case "settle":
			out.OrdersToSettle++
			amounts = append(amounts, c.unsettled.Amount)
		case outcomeRefused:
			out.OrdersRefused++
		}
		if c.order.Code > after && len(out.Items) <= size {
			out.Items = append(out.Items, item)
		}
	}
	total, err := money.Sum(amounts...)
	out.Amount = moneyOf(total, t)
	return out, errs.Wrapf(err, "controlling: total of a settlement run's preview of %s", t.le.Code)
}

// previewPage reads a preview's page size and cursor, scoped to its
// request.
func (e *Endpoints) previewPage(req *gen.InternalOrderSettlementRunRequest, params gen.PreviewInternalOrderSettlementRunParams) (int, string, string, error) {
	size, err := pagination.Size(params.PageSize.Value, params.PageSize.Set)
	if err != nil {
		return 0, "", "", err
	}
	named := make([]string, len(req.InternalOrderIds))
	for i, id := range req.InternalOrderIds {
		named[i] = id.String()
	}
	scope := fmt.Sprintf("previewInternalOrderSettlementRun|%s|%d|%d|%s", req.LegalEntityID, req.FiscalYear, req.FiscalPeriod, strings.Join(named, ","))
	var after previewKey
	if params.PageToken.Set {
		if err := e.Pages.Decode(scope, params.PageToken.Value, &after); err != nil {
			return 0, "", "", err
		}
	}
	return size, after.Code, scope, nil
}

// moneyOf is an amount in the target company's currency.
func moneyOf(m money.Minor, t runTarget) gen.Money {
	return gen.Money{Amount: m.Plain(t.exp), Currency: t.le.LocalCurrency}
}

// previewOrder is what a run would do with an order: the checks its
// settlement makes before it posts (ruled, notBeforeLastSettlement and,
// with something to settle, receiverValid), without its lock.
func (e *Endpoints) previewOrder(ctx context.Context, tx pgx.Tx, t runTarget, c candidate) (gen.InternalOrderSettlementRunPreviewOrder, error) {
	o := c.order
	out := gen.InternalOrderSettlementRunPreviewOrder{InternalOrderID: o.ID, InternalOrderCode: o.Code, InternalOrderName: o.Name, Outcome: "settle",
		AccountCount: gen.NewOptInt32(c.unsettled.Accounts)}
	if c.unsettled.Accounts > 0 {
		out.Amount = gen.NewOptMoney(moneyOf(c.unsettled.Amount, t))
	}
	rule, err := e.ruled(ctx, tx, o)
	if rule.Set {
		out.ReceiverCostCenterID, out.ReceiverCostCenterCode = gen.NewOptUUID(rule.ReceiverID), gen.NewOptString(rule.ReceiverCode)
	}
	if err == nil {
		err = notBeforeLastSettlement(ctx, tx, o.ID, t.period)
	}
	if err == nil && c.unsettled.Accounts == 0 {
		out.Outcome = outcomeNothing
		return out, nil
	}
	if err == nil {
		err = e.receiverValid(ctx, o, rule, t.period)
	}
	return refusedIn(out, err)
}

// refusedIn records a business problem on the preview's order as its
// refusal; any other error is returned.
func refusedIn(out gen.InternalOrderSettlementRunPreviewOrder, err error) (gen.InternalOrderSettlementRunPreviewOrder, error) {
	why, ok := refusal(err)
	if err != nil && !ok {
		return out, err
	}
	if ok {
		out.Outcome = outcomeRefused
		out.Refusal = gen.NewOptInternalOrderSettlementRunRefusal(why)
	}
	return out, nil
}

// refusal is the business problem an order's settlement was refused
// with; ok is false for no error, one of the machinery, and a problem
// that asks to be tried again (Retry-After), which is no outcome of the
// order's, as the ledger's recurrer tells them apart.
func refusal(err error) (gen.InternalOrderSettlementRunRefusal, bool) {
	var why *problem.Problem
	if !errors.As(err, &why) || why.Status >= 500 || why.RetryAfter > 0 {
		return gen.InternalOrderSettlementRunRefusal{}, false
	}
	return gen.InternalOrderSettlementRunRefusal{Code: why.Code, Detail: why.Detail}, true
}
