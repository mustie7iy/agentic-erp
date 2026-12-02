package controlling

import (
	"context"
	"fmt"
	"slices"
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

// The versions of an order's budget (ADR-0064 §3, T60h). Every change of
// a budget, a PATCH (original), a supplement or a return, is one version:
// the budget row is written at the version its reader saw, the order held
// FOR UPDATE, and the change is kept in controlling.order_budget_change
// with the budget before and after it and the annual values after it
// (T60m, annualbudget.go), audited and published. Since T60o a supplement
// or return may name a fiscal year, whose budget moves with the overall
// one, and the budget's read shows its original, supplements and returns
// (budgetfigures.go). Since T60r an order's budget may be transferred to
// another order's, one change of each (budgettransfer.go).

// The kinds of a budget's change. A PATCH's change kept before T60o is
// `set`, which the history keeps and the figures read as original. A
// transfer's sides are `transfer_out` and `transfer_in` (T60r).
const (
	changeOriginal    = "original"
	changeSupplement  = "supplement"
	changeReturn      = "return"
	changeTransferOut = "transfer_out"
	changeTransferIn  = "transfer_in"
)

// budgetChange is a row of controlling.order_budget_change.
type budgetChange struct {
	ID, OrderID  uuid.UUID
	Version      int32
	Kind         string
	Before       *money.Minor
	After        money.Minor
	Warn, Refuse *int32
	Text         *string
	Year         *int16 // the fiscal year a supplement, return or transfer changed (T60o)
	CreatedAt    time.Time
	CreatedBy    uuid.UUID
	Annual       []annualBudget // the annual values after the change (T60m)
	// A transfer's side (T60r): the transfer and the other order, nil on
	// every other change.
	Transfer, Counterpart *uuid.UUID
	CounterpartCode       *string
}

const changeColumns = `c.id, c.internal_order_id, c.budget_version, c.kind, c.budget_before, c.budget_after, c.warn_percent, c.refuse_percent, c.text,
	c.fiscal_year, c.created_at, c.created_by, c.transfer_id, c.counterpart_internal_order_id`

// scanChange scans changeColumns and then into extra the columns a read
// selects after them.
func scanChange(r pgx.Row, extra ...any) (budgetChange, error) {
	var c budgetChange
	err := r.Scan(append([]any{&c.ID, &c.OrderID, &c.Version, &c.Kind, &c.Before, &c.After, &c.Warn, &c.Refuse, &c.Text, &c.Year, &c.CreatedAt, &c.CreatedBy,
		&c.Transfer, &c.Counterpart}, extra...)...)
	return c, errs.Wrapf(err, "controlling: scan order budget change")
}

func changeToAPI(currency string, exp int) func(budgetChange) gen.InternalOrderBudgetChange {
	return func(c budgetChange) gen.InternalOrderBudgetChange {
		moved := c.After
		if c.Before != nil {
			// Both are budgets of zero or more in one bigint, so the
			// difference cannot overflow.
			moved = c.After - *c.Before
		}
		out := gen.InternalOrderBudgetChange{ID: c.ID, InternalOrderID: c.OrderID, Version: c.Version, Kind: c.Kind,
			Budget: apitypes.Money(c.After, currency, exp), Change: apitypes.Money(moved, currency, exp), AvailabilityControl: controlToAPI(c.Warn, c.Refuse),
			AnnualBudgets: annualValuesToAPI(c.Annual, currency, exp), Text: apitypes.OptString(c.Text), CreatedAt: c.CreatedAt, CreatedBy: c.CreatedBy}
		if c.Before != nil {
			out.BudgetBefore.SetTo(apitypes.Money(*c.Before, currency, exp))
		}
		if c.Year != nil {
			out.FiscalYear.SetTo(int32(*c.Year))
		}
		out.TransferID, out.CounterpartInternalOrderID = apitypes.OptUUID(c.Transfer), apitypes.OptUUID(c.Counterpart)
		out.CounterpartInternalOrderCode = apitypes.OptString(c.CounterpartCode)
		return out
	}
}

// budgetWrite is one change of an order's budget: the order, its
// company's currency, how it changes and, for a fiscal year's supplement,
// return or transfer, the year, the budget the caller's version named and
// the budget after; for a transfer's side (T60r) the transfer and the
// other order.
type budgetWrite struct {
	order        Order
	currency     string
	exp          int
	kind         string
	text         *string
	year         *int16
	before, next orderBudget
	transfer     *uuid.UUID
	counterpart  *Order
}

// writeBudget writes the budget at the version before was read at, keeps
// the change as the version it made with the annual values after it (the
// ones before carried over when the change leaves them), audits and
// publishes it. The caller holds the order FOR UPDATE.
func writeBudget(ctx context.Context, tx pgx.Tx, p reqctx.Principal, w budgetWrite) (orderBudget, budgetChange, error) {
	o := w.order
	after, err := scanBudget(tx.QueryRow(ctx, `INSERT INTO controlling.order_budget AS b (tenant_id, internal_order_id, amount, warn_percent, refuse_percent,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
		ON CONFLICT (tenant_id, internal_order_id) DO UPDATE SET amount = EXCLUDED.amount, warn_percent = EXCLUDED.warn_percent,
			refuse_percent = EXCLUDED.refuse_percent, version = b.version + 1, updated_by = EXCLUDED.updated_by
			WHERE b.version = $7
		RETURNING `+budgetColumns, p.TenantID, o.ID, w.next.Amount, w.next.Warn, w.next.Refuse, p.ID, w.before.Version))
	if err != nil {
		return orderBudget{}, budgetChange{}, fmt.Errorf("controlling: set budget of internal order %s: %w", o.ID, err)
	}
	var before *money.Minor
	if w.before.Version > 0 {
		before = &w.before.Amount
	}
	var counterpart *uuid.UUID
	if w.counterpart != nil {
		counterpart = &w.counterpart.ID
	}
	c, err := scanChange(tx.QueryRow(ctx, `INSERT INTO controlling.order_budget_change AS c (tenant_id, id, internal_order_id, budget_version, kind, budget_before,
			budget_after, warn_percent, refuse_percent, text, fiscal_year, created_by, transfer_id, counterpart_internal_order_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING `+changeColumns, p.TenantID, uuid.Must(uuid.NewV7()), o.ID, after.Version, w.kind,
		before, after.Amount, after.Warn, after.Refuse, w.text, w.year, p.ID, w.transfer, counterpart))
	if err != nil {
		return orderBudget{}, budgetChange{}, fmt.Errorf("controlling: keep the change of the budget of internal order %s: %w", o.ID, err)
	}
	if w.counterpart != nil {
		c.CounterpartCode = &w.counterpart.Code
	}
	if err := writeAnnual(ctx, tx, p.TenantID, o.ID, after.Version, w.next.Annual); err != nil {
		return orderBudget{}, budgetChange{}, err
	}
	after.Annual, c.Annual = w.next.Annual, w.next.Annual
	return after, c, recordBudget(ctx, w, after)
}

// recordBudget audits a budget's change with the amounts and limits
// before and after and publishes it.
func recordBudget(ctx context.Context, w budgetWrite, after orderBudget) error {
	o, exp := w.order, w.exp
	detail := map[string]any{"legal_entity_id": o.LegalEntityID, "code": o.Code, "currency": w.currency, "kind": w.kind, "budget_after": after.Amount.Plain(exp),
		"warn_percent_after": after.Warn, "refuse_percent_after": after.Refuse}
	payload := map[string]any{"internal_order_id": o.ID, "legal_entity_id": o.LegalEntityID, "code": o.Code, "name": o.Name,
		"budget": money.EventAmount(after.Amount, w.currency, exp), "version": after.Version, "kind": w.kind}
	if w.before.Version > 0 {
		detail["budget_before"] = w.before.Amount.Plain(exp)
		detail["warn_percent_before"], detail["refuse_percent_before"] = w.before.Warn, w.before.Refuse
		payload["previous_budget"] = money.EventAmount(w.before.Amount, w.currency, exp)
	}
	plain := func(m money.Minor) any { return m.Plain(exp) }
	if len(w.before.Annual) > 0 {
		detail["annual_budgets_before"] = annualDetail(w.before.Annual, plain)
	}
	if len(after.Annual) > 0 {
		detail["annual_budgets_after"] = annualDetail(after.Annual, plain)
		payload["annual_budgets"] = annualDetail(after.Annual, func(m money.Minor) any { return money.EventAmount(m, w.currency, exp) })
	}
	for k, v := range map[string]*int32{"warn_percent": after.Warn, "refuse_percent": after.Refuse} {
		if v != nil {
			payload[k] = *v
		}
	}
	if w.text != nil {
		detail["text"], payload["text"] = *w.text, *w.text
	}
	if w.year != nil {
		detail["fiscal_year"], payload["fiscal_year"] = *w.year, *w.year
	}
	if w.counterpart != nil {
		detail["transfer_id"], payload["transfer_id"] = *w.transfer, *w.transfer
		detail["counterpart_internal_order_id"], payload["counterpart_internal_order_id"] = w.counterpart.ID, w.counterpart.ID
		detail["counterpart_code"], payload["counterpart_code"] = w.counterpart.Code, w.counterpart.Code
	}
	action := map[string]string{changeOriginal: "set_budget", changeSupplement: "supplement_budget", changeReturn: "return_budget",
		changeTransferOut: "send_budget", changeTransferIn: "receive_budget"}[w.kind]
	return audit.Record(ctx, "controlling.internal_order."+action, "controlling.internal_order", o.ID, detail,
		outbox.Event{Context: "controlling", Name: "internal_order_budget_changed", AggregateType: "controlling.internal_order", AggregateID: o.ID, Payload: payload})
}

// CreateInternalOrderBudgetChange implements POST
// /v1/internal-orders/{id}/budget-changes: a supplement or a return of the
// order's budget, overall or of a fiscal year's (T60o), at the version
// the caller read, the order held FOR UPDATE (ADR-0008).
func (e *Endpoints) CreateInternalOrderBudgetChange(ctx context.Context, req *gen.InternalOrderBudgetChangeCreate,
	params gen.CreateInternalOrderBudgetChangeParams) (gen.CreateInternalOrderBudgetChangeRes, error) {
	tx, p, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	o, le, exp, err := e.orderInCompany(ctx, tx, params.ID, true, orderNotFound)
	if err != nil {
		return nil, err
	}
	before, err := budgetOf(ctx, tx, o.ID)
	if err != nil {
		return nil, err
	}
	if err := etag.IfMatch(params.IfMatch)(before.Version); err != nil {
		return nil, err
	}
	if req.Kind != changeSupplement && req.Kind != changeReturn {
		return nil, problem.Unprocessable("controlling.order_budget_invalid", "The budget is not changed that way.",
			problem.FieldError{Field: "kind", Code: "unsupported", Message: changeSupplement + " or " + changeReturn})
	}
	if before.Version == 0 {
		return nil, problem.Conflict("controlling.order_budget_missing", "The internal order has no budget to supplement or return; set its budget first.")
	}
	amount, err := budgetAmount("amount", req.Amount, le.LocalCurrency, exp, true)
	if err != nil {
		return nil, err
	}
	m := newBudgetMove(o, le, exp, req.Kind, amount, req.FiscalYear)
	next, err := e.moved(ctx, m, before)
	if err != nil {
		return nil, err
	}
	if err := figuresHold(ctx, tx, m, before, next); err != nil {
		return nil, err
	}
	_, c, err := writeBudget(ctx, tx, p, budgetWrite{order: o, currency: le.LocalCurrency, exp: exp, kind: req.Kind, text: apitypes.Ptr[string](req.Text),
		year: m.year, before: before, next: next})
	if err != nil {
		return nil, err
	}
	return &gen.InternalOrderBudgetChangeHeaders{ETag: gen.NewOptString(etag.Format(c.Version)), Response: changeToAPI(le.LocalCurrency, exp)(c)}, nil
}

// budgetMove is a supplement, a return or a transfer's side asked for:
// the order, its company and currency, the kind, the positive amount and,
// for a fiscal year's budget, the year (T60o).
type budgetMove struct {
	order    Order
	le       uuid.UUID
	currency string
	exp      int
	kind     string
	amount   money.Minor
	year     *int16
}

// newBudgetMove is the move of kind asked of order o of legal entity le,
// whose local currency has exp digits: amount and, when the request names
// one, the fiscal year whose budget moves with the overall one.
func newBudgetMove(o Order, le tenancy.Entity, exp int, kind string, amount money.Minor, fiscalYear gen.OptInt32) budgetMove {
	m := budgetMove{order: o, le: le.ID, currency: le.LocalCurrency, exp: exp, kind: kind, amount: amount}
	if y, ok := fiscalYear.Get(); ok {
		year := int16(y) // the contract holds the year to 1900-2999
		m.year = &year
	}
	return m
}

// moved is the budget a supplement or return leaves: the overall budget
// raised or lowered by the amount and, for a fiscal year's, the year's
// budget with it, so the years stay within the overall budget. A year's
// change needs annual values, since a first year would hold postings in
// every other year to a budget of zero (T60m), and a year's supplement
// gives a year without a budget of its own its first. A transfer's
// receiving side moves as a supplement does and its sending side as a
// return (T60r).
func (e *Endpoints) moved(ctx context.Context, m budgetMove, before orderBudget) (orderBudget, error) {
	if m.year != nil && len(before.Annual) == 0 {
		return orderBudget{}, problem.Conflict("controlling.order_budget_annual_missing",
			"The internal order's budget has no annual budgets; give it annual budgets first, or supplement or return its overall budget.")
	}
	next := before
	delta := m.amount
	if raising(m.kind) {
		amount, err := money.Sum(before.Amount, m.amount)
		if err != nil {
			return orderBudget{}, budgetInvalid("amount.amount", "an amount the budget can still hold")
		}
		next.Amount = amount
	} else {
		if m.year != nil {
			if err := e.returnedFromYear(ctx, m, before.Annual); err != nil {
				return orderBudget{}, err
			}
		}
		amount, err := e.returned(ctx, m, before)
		if err != nil {
			return orderBudget{}, err
		}
		next.Amount, delta = amount, -m.amount
	}
	if m.year == nil {
		return next, nil
	}
	annual, err := movedYear(before.Annual, *m.year, delta)
	next.Annual = annual
	return next, err
}

// figuresHold refuses a supplement or return after which the budget's
// supplements or returns, overall or the year's, would add up beyond an
// amount: the read replays the history (figuresOf), so a history it cannot
// replay is never written. Supplements and returns that alternate grow
// both totals while the budget stays within an amount.
func figuresHold(ctx context.Context, tx pgx.Tx, m budgetMove, before, next orderBudget) error {
	f, err := figuresOf(ctx, tx, m.order.ID, before.Version)
	if err != nil {
		return err
	}
	b := before.Amount
	_, err = f.applied(figureChange{Version: before.Version + 1, Kind: m.kind, Before: &b, After: next.Amount, Year: m.year, supplementary: true}, next.Annual)
	if err != nil { // applied fails only on a total beyond an amount
		return budgetInvalid("amount.amount", "an amount the budget's supplements and returns can still add up")
	}
	return nil
}

// returned is the overall budget left after amount is returned: never
// below the order's actual costs, which are used, nor below zero (SAP
// returns only budget that is not used; T60h), nor, for a return of the
// overall budget alone, below its annual values' total, which the years
// hold (T60m). A year's return lowers that total with the overall budget.
func (e *Endpoints) returned(ctx context.Context, m budgetMove, before orderBudget) (money.Minor, error) {
	actual, err := e.Ledger.OrderBalance(ctx, m.le, m.order.ID)
	if err != nil {
		return 0, fmt.Errorf("controlling: actual costs of internal order %s: %w", m.order.ID, err)
	}
	// The annual values were written within the overall budget, so their
	// total is an amount.
	years, _ := annualTotal(before.Annual)
	floor, why := max(actual, 0), "the budget less the order's actual costs."
	if m.year == nil && len(before.Annual) > 0 {
		floor, why = max(floor, years), "the budget less the order's actual costs or its annual budgets' total, whichever is larger."
	}
	budget := before.Amount
	if m.amount > budget-floor { // budget and floor are zero or more, so the difference cannot overflow
		return 0, returnTooLarge(max(budget-floor, 0), m, "of the budget", why)
	}
	return budget - m.amount, nil // amount is at most budget, so the result is zero or more
}

// returnedFromYear refuses a return of a fiscal year's budget that would
// take it below the order's actual costs in that year, the figure the
// availability control holds a posting in the year to (Consume), or below
// zero: a year without a budget of its own has none to return.
func (e *Endpoints) returnedFromYear(ctx context.Context, m budgetMove, annual []annualBudget) error {
	balances, err := e.Ledger.OrderYearBalances(ctx, m.le, m.order.ID)
	if err != nil {
		return fmt.Errorf("controlling: actual costs of internal order %s by fiscal year: %w", m.order.ID, err)
	}
	var actual, budget money.Minor
	if i := slices.IndexFunc(balances, func(b ledger.OrderYearBalance) bool { return b.FiscalYear == *m.year }); i >= 0 {
		actual = balances[i].Balance
	}
	if i := slices.IndexFunc(annual, func(a annualBudget) bool { return a.Year == *m.year }); i >= 0 {
		budget = annual[i].Amount
	}
	floor := max(actual, 0)
	if m.amount > budget-floor { // budget and floor are zero or more, so the difference cannot overflow
		return returnTooLarge(max(budget-floor, 0), m, fmt.Sprintf("of fiscal year %d's budget", *m.year),
			"the year's budget less the order's actual costs in that fiscal year.")
	}
	return nil
}

// returnTooLarge is the refusal of a return, or of a transfer from the
// order (T60r), above what the named budget can give back.
func returnTooLarge(most money.Minor, m budgetMove, of, why string) *problem.Problem {
	verb := "returned"
	if m.kind == changeTransferOut {
		verb = "transferred"
	}
	return problem.Conflict("controlling.order_budget_return_too_large", fmt.Sprintf("At most %s %s %s may be %s: %s",
		most.Plain(m.exp), m.currency, of, verb, why))
}

var changeSort = pagination.Sort{Default: "version", DefaultDesc: true,
	Fields: []pagination.Field{{Name: "version", Column: "c.budget_version", Type: "integer"}}}

// ListInternalOrderBudgetChanges implements GET
// /v1/internal-orders/{id}/budget-changes.
func (e *Endpoints) ListInternalOrderBudgetChanges(ctx context.Context, params gen.ListInternalOrderBudgetChangesParams) (gen.ListInternalOrderBudgetChangesRes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	ks, err := e.Pages.Keyset(changeSort, fmt.Sprintf("listInternalOrderBudgetChanges|%s", params.ID),
		apitypes.Page(params.OrderBy, params.PageSize, params.PageToken))
	if err != nil {
		return nil, err
	}
	o, le, exp, err := e.orderInCompany(ctx, tx, params.ID, false, orderNotFound)
	if err != nil {
		return nil, err
	}
	// A transfer's other order is of the same company (T60r), so the
	// caller may read its code.
	q, args := ks.SQL(`SELECT `+changeColumns+`, (SELECT k.code FROM controlling.internal_order k WHERE k.id = c.counterpart_internal_order_id)
		FROM controlling.order_budget_change c WHERE c.internal_order_id = $1`, []any{o.ID})
	rows, _ := tx.Query(ctx, q, args...)
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (budgetChange, error) {
		var code *string
		c, err := scanChange(r, &code)
		c.CounterpartCode = code
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("controlling: list the budget changes of internal order %s: %w", o.ID, err)
	}
	versions := make([]int32, len(list))
	for i, c := range list {
		versions[i] = c.Version
	}
	annual, err := annualOfVersions(ctx, tx, o.ID, versions)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Annual = annual[list[i].Version]
	}
	items, next := apitypes.PageOf(ks, list, func(c budgetChange) (string, uuid.UUID) { return fmt.Sprint(c.Version), c.ID }, changeToAPI(le.LocalCurrency, exp))
	return &gen.InternalOrderBudgetChangePage{Items: items, NextPageToken: next}, nil
}
