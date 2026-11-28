package controlling

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/audit"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// An order settled and closed (ADR-0064 §3, T60e). A settlement moves the
// order's unsettled balance up to a period, account by account, to the
// receiver of its rule: one entry through the ledger's posting port,
// which per account credits the order and debits the receiving cost
// center, so each account's balance is unchanged. The order is held FOR
// UPDATE from before its balance is read until the entry is posted: a
// second settlement waits and finds nothing left, and a posting to the
// order, which holds it FOR SHARE, is either read by the settlement or
// waits for it.

// settlement is a row of controlling.order_settlement; ReceiverCode is
// named by the ledger's port when the settlement is shown.
type settlement struct {
	ID, OrderID              uuid.UUID
	FiscalYear, FiscalPeriod int16
	PostingDate              time.Time
	ReceiverID               uuid.UUID
	ReceiverCode             string
	EntryID                  uuid.UUID
	DocumentNumber           string
	Amount                   money.Minor
	Accounts                 int32
	CreatedAt                time.Time
	CreatedBy                uuid.UUID
	Reversal                 *settlementReversal
}

// settlementReversal is a row of controlling.order_settlement_reversal
// (T60i).
type settlementReversal struct {
	EntryID        uuid.UUID
	DocumentNumber string
	CreatedAt      time.Time
	CreatedBy      uuid.UUID
}

const settlementColumns = `s.id, s.internal_order_id, s.fiscal_year, s.fiscal_period, s.posting_date, s.receiver_cost_center_id, s.journal_entry_id,
	s.document_number, s.amount, s.account_count, s.created_at, s.created_by`

// targets are where settlementColumns scan to.
func (s *settlement) targets() []any {
	return []any{&s.ID, &s.OrderID, &s.FiscalYear, &s.FiscalPeriod, &s.PostingDate, &s.ReceiverID, &s.EntryID, &s.DocumentNumber, &s.Amount, &s.Accounts,
		&s.CreatedAt, &s.CreatedBy}
}

func scanSettlement(r pgx.Row) (settlement, error) {
	var s settlement
	err := r.Scan(s.targets()...)
	return s, errs.Wrapf(err, "controlling: scan order settlement")
}

// reversedSettlementSQL reads settlements (s) with their reversals (r),
// when they have one.
const reversedSettlementSQL = `SELECT ` + settlementColumns + `, r.journal_entry_id, r.document_number, r.created_at, r.created_by
	FROM controlling.order_settlement s LEFT JOIN controlling.order_settlement_reversal r ON r.tenant_id = s.tenant_id AND r.settlement_id = s.id`

// scanReversedSettlement scans a row of reversedSettlementSQL.
func scanReversedSettlement(r pgx.Row) (settlement, error) {
	var s settlement
	var entry *uuid.UUID
	var number *string
	var at *time.Time
	var by *uuid.UUID
	err := r.Scan(append(s.targets(), &entry, &number, &at, &by)...)
	if err == nil && entry != nil {
		s.Reversal = &settlementReversal{EntryID: *entry, DocumentNumber: *number, CreatedAt: *at, CreatedBy: *by}
	}
	return s, errs.Wrapf(err, "controlling: scan order settlement")
}

func settlementToAPI(currency string, exp int) func(settlement) gen.InternalOrderSettlement {
	return func(s settlement) gen.InternalOrderSettlement {
		out := gen.InternalOrderSettlement{ID: s.ID, InternalOrderID: s.OrderID, FiscalYear: int32(s.FiscalYear), FiscalPeriod: int32(s.FiscalPeriod),
			PostingDate: s.PostingDate, ReceiverCostCenterID: s.ReceiverID, ReceiverCostCenterCode: s.ReceiverCode,
			Amount: apitypes.Money(s.Amount, currency, exp), AccountCount: s.Accounts, JournalEntryID: s.EntryID, JournalEntryNumber: s.DocumentNumber,
			CreatedAt: s.CreatedAt, CreatedBy: s.CreatedBy}
		if r := s.Reversal; r != nil {
			out.ReversalJournalEntryID.SetTo(r.EntryID)
			out.ReversalJournalEntryNumber.SetTo(r.DocumentNumber)
			out.ReversedAt.SetTo(r.CreatedAt)
			out.ReversedBy.SetTo(r.CreatedBy)
		}
		return out
	}
}

// released refuses an order that takes no settlement or close: one never
// released, or one already closed.
func released(o Order) error {
	switch o.Status {
	case OrderReleased:
		return nil
	case OrderClosed:
		return problem.Conflict("controlling.internal_order_closed", "The internal order is closed.")
	}
	return problem.Conflict("controlling.internal_order_not_released", "The internal order is "+o.Status+"; only a released order is settled or closed.")
}

// SettleInternalOrder implements POST /v1/internal-orders/{id}:settle, at
// the order's version the caller read: it moves with the rule, so the
// receiver is the one the caller saw; a settlement does not move it.
func (e *Endpoints) SettleInternalOrder(ctx context.Context, req *gen.InternalOrderSettle, params gen.SettleInternalOrderParams) (gen.SettleInternalOrderRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	o, le, exp, err := e.orderInCompany(ctx, tx, params.ID, true, orderNotFound)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(o.Version); err != nil {
		return nil, err
	}
	res, _, err := e.settleOrder(ctx, tx, p, o, le, exp, req.FiscalYear, req.FiscalPeriod)
	if err != nil {
		return nil, err
	}
	return &gen.InternalOrderSettlementResultHeaders{Response: res}, nil
}

// settleOrder settles an order the caller holds FOR UPDATE up to the
// period: the single order's settlement, which a settlement run (T60l)
// takes each of its orders through. It returns the answer and the
// settlement kept, nil when nothing was unsettled.
func (e *Endpoints) settleOrder(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, le tenancy.Entity, exp int, year, number int32) (
	gen.InternalOrderSettlementResult, *settlement, error) {
	res := gen.InternalOrderSettlementResult{InternalOrderID: o.ID, InternalOrderCode: o.Code, InternalOrderName: o.Name, LegalEntityID: le.ID,
		FiscalYear: year, FiscalPeriod: number}
	rule, err := e.ruled(ctx, tx, o)
	if err != nil {
		return res, nil, err
	}
	period, err := e.regularPeriod(ctx, le.ID, year, number)
	if err != nil {
		return res, nil, err
	}
	if err := notBeforeLastSettlement(ctx, tx, o.ID, period); err != nil {
		return res, nil, err
	}
	unsettled, err := e.Ledger.OrderAccountBalances(ctx, le.ID, o.ID, &ledger.PeriodKey{FiscalYear: period.FiscalYear, Period: period.Number})
	if err != nil {
		return res, nil, fmt.Errorf("controlling: unsettled balance of internal order %s: %w", o.ID, err)
	}
	if len(unsettled) == 0 {
		return res, nil, nil
	}
	s, err := e.settle(ctx, tx, p, o, le, rule, period, unsettled)
	if err != nil {
		return res, nil, err
	}
	res.Settled = true
	res.Settlement.SetTo(settlementToAPI(le.LocalCurrency, exp)(s))
	return res, &s, recordSettlement(ctx, o, le.LocalCurrency, exp, s)
}

// ruled refuses an order that is not released (released) or has no
// settlement rule, and returns its rule.
func (e *Endpoints) ruled(ctx context.Context, tx pgx.Tx, o Order) (settlementRule, error) {
	if err := released(o); err != nil {
		return settlementRule{}, err
	}
	rule, err := e.ruleOf(ctx, tx, o.ID)
	if err != nil {
		return settlementRule{}, err
	}
	if !rule.Set {
		return settlementRule{}, problem.Conflict("controlling.settlement_rule_missing", "The internal order has no settlement rule; give it its receiver first.")
	}
	return rule, nil
}

// notBeforeLastSettlement refuses a settlement up to a period before the
// one the order was last settled up to. An earlier settlement's credit is
// dated its own period's last day, so the order's balance up to an
// earlier period still holds what that settlement moved, and settling it
// would move the same cost a second time. A reversed settlement (T60i)
// no longer holds anything: its entry and the reversal net to nothing in
// its period. Read under the order's lock,
// which every settlement holds. The same period or a later one is taken:
// what was posted since is unsettled there.
func notBeforeLastSettlement(ctx context.Context, tx pgx.Tx, order uuid.UUID, period ledger.FiscalPeriod) error {
	var year, number int16
	err := tx.QueryRow(ctx, `SELECT s.fiscal_year, s.fiscal_period FROM controlling.order_settlement s WHERE s.internal_order_id = $1
			AND NOT EXISTS (SELECT FROM controlling.order_settlement_reversal r WHERE r.tenant_id = s.tenant_id AND r.settlement_id = s.id)
		ORDER BY s.fiscal_year DESC, s.fiscal_period DESC LIMIT 1`, order).Scan(&year, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("controlling: last settlement of internal order %s: %w", order, err)
	}
	if period.FiscalYear < year || (period.FiscalYear == year && period.Number < number) {
		return problem.Conflict("controlling.settlement_period_before_last", fmt.Sprintf("The internal order is already settled up to %d/%d;"+
			" settle it up to that period or a later one.", year, number))
	}
	return nil
}

// settle posts the order's unsettled balances to the rule's receiver on
// the period's last day and keeps the settlement. The receiver is checked
// on that day first, so a rule whose receiver has ended since is refused
// as the rule's, not as a line of an entry the caller never wrote; the
// ledger checks it again under its locks.
func (e *Endpoints) settle(ctx context.Context, tx pgx.Tx, p reqctx.Principal, o Order, le tenancy.Entity, rule settlementRule,
	period ledger.FiscalPeriod, unsettled []ledger.OrderAccountBalance) (settlement, error) {
	if err := e.receiverValid(ctx, o, rule, period); err != nil {
		return settlement{}, err
	}
	lines, total, err := settlementLines(o, rule, unsettled)
	if err != nil {
		return settlement{}, err
	}
	id := uuid.Must(uuid.NewV7())
	text := "Settlement of internal order " + o.Code
	entry, err := e.Postings.Post(ctx, ledger.Posting{LegalEntityID: le.ID, DocumentType: "SA", DocumentDate: period.End, PostingDate: period.End,
		Currency: le.LocalCurrency, Reference: &o.Code, HeaderText: &text, SourceContext: "controlling", SourceDocumentID: id, Lines: lines})
	if err != nil {
		return settlement{}, fmt.Errorf("controlling: post the settlement of internal order %s: %w", o.ID, err)
	}
	s, err := scanSettlement(tx.QueryRow(ctx, `INSERT INTO controlling.order_settlement AS s (tenant_id, id, internal_order_id, legal_entity_id, fiscal_year,
			fiscal_period, posting_date, receiver_cost_center_id, journal_entry_id, document_number, amount, account_count, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING `+settlementColumns, p.TenantID, id, o.ID, le.ID, period.FiscalYear,
		period.Number, period.End, rule.ReceiverID, entry.ID, entry.DocumentNumber, total, len(unsettled), p.ID))
	if err != nil {
		return settlement{}, fmt.Errorf("controlling: keep the settlement of internal order %s: %w", o.ID, err)
	}
	s.ReceiverCode = rule.ReceiverCode
	return s, nil
}

// receiverValid refuses a rule whose receiver is not valid on the
// period's last day, the settlement's posting date.
func (e *Endpoints) receiverValid(ctx context.Context, o Order, rule settlementRule, period ledger.FiscalPeriod) error {
	valid, err := e.Ledger.CostCenterValidOn(ctx, rule.ReceiverID, period.End)
	if err != nil {
		return fmt.Errorf("controlling: receiver of internal order %s: %w", o.ID, err)
	}
	if !valid {
		return problem.Conflict("controlling.settlement_receiver_not_valid", "The receiving cost center "+rule.ReceiverCode+
			" is not valid on "+period.End.Format(time.DateOnly)+", the period's last day; replace the order's settlement rule.")
	}
	return nil
}

// settlementLines are the entry's lines, two per account in the order the
// balances came in: the order credited with its balance and the receiver
// debited with it, so the account's balance is unchanged; and the total
// moved.
func settlementLines(o Order, rule settlementRule, unsettled []ledger.OrderAccountBalance) ([]ledger.PostingLine, money.Minor, error) {
	lines := make([]ledger.PostingLine, 0, 2*len(unsettled))
	amounts := make([]money.Minor, len(unsettled))
	for i, b := range unsettled {
		amounts[i] = b.Balance
		lines = append(lines, ledger.PostingLine{AccountID: b.AccountID, Amount: -b.Balance, InternalOrderID: &o.ID},
			ledger.PostingLine{AccountID: b.AccountID, Amount: b.Balance, CostCenterID: &rule.ReceiverID})
	}
	total, err := money.Sum(amounts...)
	if err != nil {
		return nil, 0, fmt.Errorf("controlling: total settled of internal order %s: %w", o.ID, err)
	}
	return lines, total, nil
}

// recordSettlement audits a settlement and publishes it.
func recordSettlement(ctx context.Context, o Order, currency string, exp int, s settlement) error {
	day := s.PostingDate.Format(time.DateOnly)
	detail := map[string]any{"legal_entity_id": o.LegalEntityID, "code": o.Code, "settlement_id": s.ID, "fiscal_year": s.FiscalYear,
		"fiscal_period": s.FiscalPeriod, "posting_date": day, "receiver_cost_center_id": s.ReceiverID, "receiver_cost_center_code": s.ReceiverCode,
		"amount": s.Amount.Plain(exp), "currency": currency, "account_count": s.Accounts, "journal_entry_id": s.EntryID,
		"journal_entry_number": s.DocumentNumber}
	return audit.Record(ctx, "controlling.internal_order.settle", "controlling.internal_order", o.ID, detail,
		outbox.Event{Context: "controlling", Name: "internal_order_settled", AggregateType: "controlling.internal_order", AggregateID: o.ID,
			Payload: map[string]any{"internal_order_id": o.ID, "legal_entity_id": o.LegalEntityID, "code": o.Code, "name": o.Name, "settlement_id": s.ID,
				"fiscal_year": s.FiscalYear, "fiscal_period": s.FiscalPeriod, "posting_date": day, "receiver_cost_center_id": s.ReceiverID,
				"receiver_cost_center_code": s.ReceiverCode, "amount": money.EventAmount(s.Amount, currency, exp), "account_count": s.Accounts,
				"journal_entry_id": s.EntryID, "journal_entry_number": s.DocumentNumber}})
}

var settlementSort = pagination.Sort{Default: "posting_date", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "posting_date", Column: "s.posting_date", Type: "date"}}}

// ListInternalOrderSettlements implements GET /v1/internal-orders/{id}/settlements.
func (e *Endpoints) ListInternalOrderSettlements(ctx context.Context, params gen.ListInternalOrderSettlementsParams) (gen.ListInternalOrderSettlementsRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(settlementSort, fmt.Sprintf("listInternalOrderSettlements|%s", params.ID),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	o, le, exp, err := e.orderInCompany(ctx, tx, params.ID, false, orderNotFound)
	if err != nil {
		return nil, err
	}
	q, args := ks.SQL(reversedSettlementSQL+` WHERE s.internal_order_id = $1`, []any{o.ID})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (settlement, error) { return scanReversedSettlement(r) })
	if err != nil {
		return nil, fmt.Errorf("controlling: list the settlements of internal order %s: %w", o.ID, err)
	}
	ids := make([]uuid.UUID, len(list))
	for i, s := range list {
		ids[i] = s.ReceiverID
	}
	refs, err := e.Ledger.CostCenterRefs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("controlling: receivers of the settlements of internal order %s: %w", o.ID, err)
	}
	for i := range list {
		list[i].ReceiverCode = refs[list[i].ReceiverID].Code
	}
	items, next := apitypes.PageOf(ks, list, func(s settlement) (string, uuid.UUID) { return s.PostingDate.Format(time.DateOnly), s.ID },
		settlementToAPI(le.LocalCurrency, exp))
	return &gen.InternalOrderSettlementPage{Items: items, NextPageToken: next}, nil
}

// CloseInternalOrder implements POST /v1/internal-orders/{id}:close: the
// order is read FOR UPDATE at the version the caller read and moves from
// released to closed once. Its balance is read under that lock: a posting
// to the order holds it FOR SHARE, so every posting is either in the
// balance read here or finds the order closed.
func (e *Endpoints) CloseInternalOrder(ctx context.Context, params gen.CloseInternalOrderParams) (gen.CloseInternalOrderRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	o, le, exp, err := e.orderInCompany(ctx, tx, params.ID, true, orderNotFound)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(o.Version); err != nil {
		return nil, err
	}
	if err := released(o); err != nil {
		return nil, err
	}
	open, err := e.Ledger.OrderAccountBalances(ctx, le.ID, o.ID, nil)
	if err != nil {
		return nil, fmt.Errorf("controlling: balance of internal order %s: %w", o.ID, err)
	}
	if len(open) > 0 {
		return nil, problem.Conflict("controlling.internal_order_not_settled", fmt.Sprintf("The internal order still holds %s %s on account %s"+
			" and a balance on %d account(s) in all; settle it first.", open[0].Balance.Plain(exp), le.LocalCurrency, open[0].AccountNumber, len(open)))
	}
	o, err = scanOrder(tx.QueryRow(ctx, `UPDATE controlling.internal_order SET status = $2, version = version + 1, updated_by = $3
		WHERE id = $1 AND version = $4 RETURNING `+orderColumns, o.ID, OrderClosed, p.ID, o.Version))
	if err != nil {
		return nil, fmt.Errorf("controlling: close internal order %s: %w", params.ID, err)
	}
	os, err := e.named(ctx, o)
	if err != nil {
		return nil, err
	}
	if err := recordOrder(ctx, os[0], "close", "closed"); err != nil {
		return nil, err
	}
	return &gen.CloseInternalOrderOKHeaders{ETag: gen.NewOptString(etag.Format(o.Version)), Response: orderToAPI(os[0])}, nil
}
