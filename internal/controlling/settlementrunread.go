package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The reads of settlement runs (ADR-0064 As built T60l): a run with what
// became of its orders counted, the runs of the companies the caller may
// act in, and a run's orders with their outcomes.

// runCountsOf counts what became of the runs' orders, and sums what they
// settled: each settlement's amount as it was posted; and what their
// reversals did with the orders they settled, summing the settlements
// they reversed the same way (T60n).
func runCountsOf(ctx context.Context, tx pgx.Tx, runs []uuid.UUID) (map[uuid.UUID]runCounts, error) {
	rows, _ := tx.Query(ctx, `SELECT x.run_id, count(*) FILTER (WHERE x.outcome = 'settled')::int, count(*) FILTER (WHERE x.outcome = 'nothing_to_settle')::int,
			count(*) FILTER (WHERE x.outcome = 'refused')::int, coalesce(sum(s.amount), 0)::bigint,
			count(*) FILTER (WHERE y.outcome = 'reversed')::int, count(*) FILTER (WHERE y.outcome = 'refused')::int,
			coalesce(sum(s.amount) FILTER (WHERE y.outcome = 'reversed'), 0)::bigint
		FROM controlling.settlement_run_order x LEFT JOIN controlling.order_settlement s ON s.tenant_id = x.tenant_id AND s.id = x.settlement_id
		LEFT JOIN controlling.settlement_run_reversal_order y ON y.tenant_id = x.tenant_id AND y.run_id = x.run_id AND y.internal_order_id = x.internal_order_id
		WHERE x.run_id = ANY($1) GROUP BY x.run_id`, runs)
	out := map[uuid.UUID]runCounts{}
	var run uuid.UUID
	var c runCounts
	_, err := pgx.ForEachRow(rows, []any{&run, &c.settled, &c.nothing, &c.refused, &c.amount, &c.reversed, &c.reversalRefused, &c.amountReversed},
		func() error { out[run] = c; return nil })
	return out, errs.Wrapf(err, "controlling: outcomes of %d settlement runs", len(runs))
}

// runCompany is what a run's answer names of its company.
type runCompany struct {
	le  tenancy.Entity
	exp int
}

// settlementRunToAPI is a run as the API gives it; its counts once it
// selected its orders.
func settlementRunToAPI(r settlementRun, co runCompany, c runCounts) gen.InternalOrderSettlementRun {
	out := gen.InternalOrderSettlementRun{ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, UpdatedAt: r.UpdatedAt,
		UpdatedBy: gen.NewOptUUID(r.UpdatedBy), LegalEntityID: r.LegalEntityID, CompanyCode: co.le.Code, FiscalYear: int32(r.FiscalYear),
		FiscalPeriod: int32(r.FiscalPeriod), PostingDate: r.PostingDate, InternalOrderIds: r.Named, Status: r.Status, OperationID: r.OperationID}
	if r.Error != nil {
		out.Error = gen.NewOptInternalOrderSettlementRunRefusal(*r.Error)
	}
	if r.Selected != nil {
		out.OrdersSelected, out.OrdersSettled = gen.NewOptInt32(int32(len(r.Selected))), gen.NewOptInt32(c.settled)
		out.OrdersNothingToSettle, out.OrdersRefused = gen.NewOptInt32(c.nothing), gen.NewOptInt32(c.refused)
		out.OrdersPending = gen.NewOptInt32(int32(len(r.Selected)) - c.settled - c.nothing - c.refused)
		out.AmountSettled = gen.NewOptMoney(apitypes.Money(c.amount, co.le.LocalCurrency, co.exp))
	}
	if v := r.Reversal; v != nil {
		rev := gen.InternalOrderSettlementRunReversal{Status: v.Status, OperationID: v.OperationID, RequestedAt: v.RequestedAt, RequestedBy: v.RequestedBy,
			OrdersToReverse: c.settled, OrdersReversed: c.reversed, OrdersRefused: c.reversalRefused, OrdersPending: c.settled - c.reversed - c.reversalRefused,
			AmountReversed: apitypes.Money(c.amountReversed, co.le.LocalCurrency, co.exp)}
		if v.Status == RunCompleted {
			rev.Outcome = gen.NewOptString(reversalOutcome(c))
		}
		if v.Error != nil {
			rev.Error = gen.NewOptInternalOrderSettlementRunRefusal(*v.Error)
		}
		out.Reversal = gen.NewOptInternalOrderSettlementRunReversal(rev)
	}
	return out
}

// runsToAPI gives the runs with their companies, period ends and counts.
func (e *Endpoints) runsToAPI(ctx context.Context, tx pgx.Tx, runs []settlementRun) (map[uuid.UUID]gen.InternalOrderSettlementRun, error) {
	ids := make([]uuid.UUID, len(runs))
	for i, r := range runs {
		ids[i] = r.ID
	}
	counts, err := runCountsOf(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]gen.InternalOrderSettlementRun, len(runs))
	for _, r := range runs {
		le, exp, _, err := e.company(ctx, tx, r.LegalEntityID)
		if err != nil {
			return nil, err
		}
		out[r.ID] = settlementRunToAPI(r, runCompany{le: le, exp: exp}, counts[r.ID])
	}
	return out, nil
}

// readSettlementRun reads a run of a company the caller may act in, FOR
// UPDATE when forUpdate; any other is not found.
func readSettlementRun(ctx context.Context, tx pgx.Tx, id uuid.UUID, forUpdate bool) (settlementRun, error) {
	access, err := authz.Companies(ctx)
	if err != nil {
		return settlementRun{}, err
	}
	lock := ``
	if forUpdate {
		lock = ` FOR UPDATE`
	}
	r, err := scanSettlementRun(tx.QueryRow(ctx, `SELECT `+settlementRunColumns+` FROM controlling.settlement_run WHERE id = $1`+lock, id))
	err = authz.Visible(err, access, r.LegalEntityID, problem.NotFoundOf("settlement run"), "controlling: settlement run %s", id)
	return r, err
}

// GetInternalOrderSettlementRun implements GET
// /v1/internal-order-settlement-runs/{id}.
func (e *Endpoints) GetInternalOrderSettlementRun(ctx context.Context, params gen.GetInternalOrderSettlementRunParams) (gen.GetInternalOrderSettlementRunRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	r, err := readSettlementRun(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	out, err := e.runsToAPI(ctx, tx, []settlementRun{r})
	if err != nil {
		return nil, err
	}
	return &gen.InternalOrderSettlementRunHeaders{ETag: gen.NewOptString(etag.Format(r.Version)), Response: out[r.ID]}, nil
}

var settlementRunSort = pagination.Sort{Default: "created_at", Fields: []pagination.Field{{Name: "created_at", Column: "created_at", Type: "timestamptz"}}}

// ListInternalOrderSettlementRuns implements GET
// /v1/internal-order-settlement-runs: the runs of the companies the
// caller may act in, in the order they were started.
func (e *Endpoints) ListInternalOrderSettlementRuns(ctx context.Context, params gen.ListInternalOrderSettlementRunsParams) (gen.ListInternalOrderSettlementRunsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	le := apitypes.Ptr[uuid.UUID](params.LegalEntityID)
	ks, err := e.Pages.Keyset(settlementRunSort, fmt.Sprintf("listInternalOrderSettlementRuns|%s|%s", le, params.Status.Value),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(`SELECT `+settlementRunColumns+` FROM controlling.settlement_run WHERE ($1 OR legal_entity_id = ANY($2))
		AND ($3::uuid IS NULL OR legal_entity_id = $3) AND ($4 = '' OR status = $4)`, []any{access.All, access.IDs, le, params.Status.Value})
	rows, _ := tx.Query(ctx, q, args...)
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (settlementRun, error) { return scanSettlementRun(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: list settlement runs: %w", err)
	}
	items, next, err := apitypes.PageWith(ks, runs, func(r settlementRun) (string, uuid.UUID) { return pagination.Instant(r.CreatedAt), r.ID },
		func(page []settlementRun) (map[uuid.UUID]gen.InternalOrderSettlementRun, error) {
			return e.runsToAPI(ctx, tx, page)
		},
		func(r settlementRun, out map[uuid.UUID]gen.InternalOrderSettlementRun) gen.InternalOrderSettlementRun {
			return out[r.ID]
		})
	if err != nil {
		return nil, err
	}
	return &gen.InternalOrderSettlementRunPage{Items: items, NextPageToken: next}, nil
}

// runOrder is an order a run selected with what became of it, and of
// its settlement in the run's reversal (T60n).
type runOrder struct {
	ID                   uuid.UUID
	Code, Name, Outcome  string
	SettlementID         *uuid.UUID
	RefusalCode, Refusal *string
	ReversalOutcome      *string
	ReversalRefusalCode  *string
	ReversalRefusal      *string
}

var runOrderSort = pagination.Sort{Default: "internal_order_code",
	Fields: []pagination.Field{{Name: "internal_order_code", Column: "code", Type: "text"}}}

// ListInternalOrderSettlementRunOrders implements GET
// /v1/internal-order-settlement-runs/{id}/orders: the orders the run
// selected, by code, each with its outcome and, once settled, its
// settlement.
func (e *Endpoints) ListInternalOrderSettlementRunOrders(ctx context.Context, params gen.ListInternalOrderSettlementRunOrdersParams) (
	gen.ListInternalOrderSettlementRunOrdersRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(runOrderSort, fmt.Sprintf("listInternalOrderSettlementRunOrders|%s|%s|%s", params.ID, params.Outcome.Value,
		params.ReversalOutcome.Value), apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	r, err := readSettlementRun(ctx, tx, params.ID, false)
	if err != nil {
		return nil, err
	}
	// A settled order's reversal outcome once the run's reversal was asked
	// for: pending until its batch ran.
	q, args := ks.SQL(`SELECT id, code, name, outcome, settlement_id, refusal_code, refusal_detail, reversal_outcome, reversal_code, reversal_detail
		FROM (SELECT o.id, o.code, o.name, coalesce(x.outcome, 'pending') AS outcome, x.settlement_id, x.refusal_code, x.refusal_detail,
				CASE WHEN $4 AND x.outcome = 'settled' THEN coalesce(y.outcome, 'pending') END AS reversal_outcome, y.refusal_code AS reversal_code,
				y.refusal_detail AS reversal_detail
			FROM unnest($1::uuid[]) AS n(id) JOIN controlling.internal_order o ON o.id = n.id
			LEFT JOIN controlling.settlement_run_order x ON x.tenant_id = o.tenant_id AND x.run_id = $2 AND x.internal_order_id = o.id
			LEFT JOIN controlling.settlement_run_reversal_order y ON y.tenant_id = o.tenant_id AND y.run_id = $2 AND y.internal_order_id = o.id) AS r
		WHERE ($3::text IS NULL OR outcome = $3) AND ($5::text IS NULL OR reversal_outcome = $5)`,
		[]any{r.Selected, r.ID, apitypes.Ptr[string](params.Outcome), r.Reversal != nil, apitypes.Ptr[string](params.ReversalOutcome)})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[runOrder])
	if err != nil {
		return nil, fmt.Errorf("controlling: orders of settlement run %s: %w", r.ID, err)
	}
	items, next, err := apitypes.PageWith(ks, list, func(o runOrder) (string, uuid.UUID) { return o.Code, o.ID },
		func(page []runOrder) (map[uuid.UUID]gen.InternalOrderSettlementRunOrder, error) {
			return e.runOrdersToAPI(ctx, tx, r, page)
		},
		func(o runOrder, out map[uuid.UUID]gen.InternalOrderSettlementRunOrder) gen.InternalOrderSettlementRunOrder {
			return out[o.ID]
		})
	if err != nil {
		return nil, err
	}
	return &gen.InternalOrderSettlementRunOrderPage{Items: items, NextPageToken: next}, nil
}

// runOrdersToAPI gives a run's orders with their settlements, as the
// order's settlements' listing gives them.
func (e *Endpoints) runOrdersToAPI(ctx context.Context, tx pgx.Tx, r settlementRun, list []runOrder) (map[uuid.UUID]gen.InternalOrderSettlementRunOrder, error) {
	var ids []uuid.UUID
	for _, o := range list {
		if o.SettlementID != nil {
			ids = append(ids, *o.SettlementID)
		}
	}
	rows, _ := tx.Query(ctx, reversedSettlementSQL+` WHERE s.id = ANY($1)`, ids)
	settled, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (settlement, error) { return scanReversedSettlement(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: settlements of settlement run %s: %w", r.ID, err)
	}
	receivers := make([]uuid.UUID, len(settled))
	byID := make(map[uuid.UUID]settlement, len(settled))
	for i, s := range settled {
		receivers[i], byID[s.ID] = s.ReceiverID, s
	}
	refs, err := e.Ledger.CostCenterRefs(ctx, receivers)
	if err != nil {
		return nil, fmt.Errorf("controlling: receivers of settlement run %s: %w", r.ID, err)
	}
	le, exp, _, err := e.company(ctx, tx, r.LegalEntityID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]gen.InternalOrderSettlementRunOrder, len(list))
	for _, o := range list {
		item := gen.InternalOrderSettlementRunOrder{InternalOrderID: o.ID, InternalOrderCode: o.Code, InternalOrderName: o.Name, Outcome: o.Outcome}
		if o.SettlementID != nil {
			s := byID[*o.SettlementID]
			s.ReceiverCode = refs[s.ReceiverID].Code
			item.Settlement = gen.NewOptInternalOrderSettlement(settlementToAPI(le.LocalCurrency, exp)(s))
		}
		if o.RefusalCode != nil {
			item.Refusal = gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: *o.RefusalCode, Detail: *o.Refusal})
		}
		item.ReversalOutcome = apitypes.OptString(o.ReversalOutcome)
		if o.ReversalRefusalCode != nil {
			item.ReversalRefusal = gen.NewOptInternalOrderSettlementRunRefusal(gen.InternalOrderSettlementRunRefusal{Code: *o.ReversalRefusalCode,
				Detail: *o.ReversalRefusal})
		}
		out[o.ID] = item
	}
	return out, nil
}
