package ledger

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// AssignmentBalances is what the ledger publishes to the controlling
// context for plan values and plan against actual (ADR-0050 §7, §8, T56g,
// T56g3) and for internal orders (ADR-0064 §1, §2: the cost center an order
// names and the order's actuals): what a plan may name, the cost or profit centers of a hierarchy
// node, and the actuals by cost or profit center and account, read as the
// center reports read them (costCenterBalances, profitCenterBalances). It
// runs in the request's transaction under row-level security (ADR-0003);
// controlling reads no ledger table itself.
type AssignmentBalances struct{}

// PlanObjects are the objects among those asked for that a plan of a legal
// entity's fiscal year may name: its active cost centers, the active
// profit centers assigned to it, the profit and loss accounts set up in it
// (a plan compares with the center reports, which have only those), and
// the periods of the year in its calendar. PlanLocked are, per cost
// center asked for, the periods of the year in which it is locked for
// planning (T56g2): a period sharing a day with one of the center's
// periods whose lock_plan is set, in the calendar of any of the company's
// ledgers.
type PlanObjects struct {
	CostCenters, ProfitCenters, Accounts map[uuid.UUID]bool
	Periods                              map[int16]bool
	PlanLocked                           map[uuid.UUID]map[int16]bool
}

// PlanObjects reads which of the cost centers, profit centers and accounts
// a plan of the legal entity's fiscal year may name, the year's periods
// (none when the year is not set up) and the cost centers' plan locks. It
// holds the cost centers FOR KEY SHARE until the transaction ends, as a
// posting does (assign), and reads their periods after that, in a later
// statement: every change of a cost center's periods first holds the
// center FOR UPDATE (decided, applyCostCenterChange), so a plan meeting a
// lock under way waits for it and then reads the periods it wrote, and a
// lock meeting a plan under way waits for the plan (ADR-0008, ADR-0050 §8).
func (AssignmentBalances) PlanObjects(ctx context.Context, le uuid.UUID, year int16, costCenters, profitCenters, accounts []uuid.UUID) (PlanObjects, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return PlanObjects{}, err
	}
	var out PlanObjects
	for _, q := range []struct {
		what string
		into *map[uuid.UUID]bool
		sql  string
		ids  []uuid.UUID
	}{
		{"cost centers", &out.CostCenters, `SELECT id FROM ledger.cost_center WHERE legal_entity_id = $1 AND status = 'active' AND id = ANY($2)
			ORDER BY id FOR KEY SHARE`, costCenters},
		{"profit centers", &out.ProfitCenters, `SELECT p.id FROM ledger.profit_center p JOIN ledger.profit_center_company c
			ON c.tenant_id = p.tenant_id AND c.profit_center_id = p.id AND c.legal_entity_id = $1 WHERE p.status = 'active' AND p.id = ANY($2)`, profitCenters},
		{"accounts", &out.Accounts, `SELECT a.id FROM ledger.gl_account a JOIN ledger.company_account ca
			ON ca.tenant_id = a.tenant_id AND ca.account_id = a.id AND ca.legal_entity_id = $1 WHERE NOT a.is_balance_sheet AND a.id = ANY($2)`, accounts},
	} {
		rows, _ := tx.Query(ctx, q.sql, le, q.ids)
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return PlanObjects{}, fmt.Errorf("ledger: plan %s of %s: %w", q.what, le, err)
		}
		*q.into = make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			(*q.into)[id] = true
		}
	}
	rows, _ := tx.Query(ctx, `SELECT DISTINCT period FROM ledger.period_status WHERE legal_entity_id = $1 AND fiscal_year = $2`, le, year)
	periods, err := pgx.CollectRows(rows, pgx.RowTo[int16])
	if err != nil {
		return PlanObjects{}, fmt.Errorf("ledger: periods of %s in %d: %w", le, year, err)
	}
	out.Periods = make(map[int16]bool, len(periods))
	for _, p := range periods {
		out.Periods[p] = true
	}
	out.PlanLocked, err = planLocks(ctx, tx, le, year, costCenters)
	return out, err
}

// planLocks are the periods of the legal entity's fiscal year in which
// each of the cost centers is locked for planning: those sharing a day
// with an active period of the center whose lock_plan is set (valid_to
// exclusive, a fiscal period's end_date inclusive), in the calendar of any
// of the company's ledgers, so a plan is never let in on a locked day.
func planLocks(ctx context.Context, tx pgx.Tx, le uuid.UUID, year int16, costCenters []uuid.UUID) (map[uuid.UUID]map[int16]bool, error) {
	rows, _ := tx.Query(ctx, `SELECT DISTINCT p.cost_center_id, s.period FROM ledger.cost_center_period p
		JOIN ledger.period_status s ON s.tenant_id = p.tenant_id AND s.legal_entity_id = p.legal_entity_id AND s.fiscal_year = $2
		JOIN ledger.fiscal_period f ON f.tenant_id = s.tenant_id AND f.calendar_id = s.calendar_id AND f.fiscal_year = s.fiscal_year AND f.period = s.period
		WHERE p.legal_entity_id = $1 AND p.cost_center_id = ANY($3) AND p.retired_by_change_id IS NULL AND p.lock_plan
			AND daterange(p.valid_from, p.valid_to) && daterange(f.start_date, f.end_date, '[]')`, le, year, costCenters)
	out := map[uuid.UUID]map[int16]bool{}
	var center uuid.UUID
	var period int16
	_, err := pgx.ForEachRow(rows, []any{&center, &period}, func() error {
		if out[center] == nil {
			out[center] = map[int16]bool{}
		}
		out[center][period] = true
		return nil
	})
	return out, errs.Wrapf(err, "ledger: plan locks of the cost centers of %s in %d", le, year)
}

// CenterNames are the codes and names of the cost and profit centers
// among ids, as AssetReads gives them: the controlling context names a
// plan line's and a plan against actual's center by them (review:T105e).
func (AssignmentBalances) CenterNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]CenterName, error) {
	return AssetReads{}.CenterNames(ctx, ids)
}

// AccountNames are the numbers and names of the accounts among ids, as
// AssetReads gives them, for the same rows' accounts.
func (AssignmentBalances) AccountNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]AccountRef, error) {
	return AssetReads{}.AccountNames(ctx, ids)
}

// CostCenterRef is a cost center as the controlling context names it on an
// internal order (ADR-0064 §1): its company, its code and whether it is
// active (approved, not pending or rejected).
type CostCenterRef struct {
	LegalEntityID uuid.UUID
	Code          string
	Active        bool
}

// CostCenterRefs reads the tenant's cost centers with the ids, keyed by
// id; an id that is no cost center has no entry. An active cost center
// stays one (a center change never takes a status back), so the read
// takes no lock.
func (AssignmentBalances) CostCenterRefs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]CostCenterRef, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT id, legal_entity_id, code, status = $2 FROM ledger.cost_center WHERE id = ANY($1)`, ids, CenterActive)
	out := map[uuid.UUID]CostCenterRef{}
	var id uuid.UUID
	var c CostCenterRef
	_, err = pgx.ForEachRow(rows, []any{&id, &c.LegalEntityID, &c.Code, &c.Active}, func() error { out[id] = c; return nil })
	return out, errs.Wrapf(err, "ledger: cost centers named by the controlling context")
}

// CostCenters are the cost centers a plan against actual is limited to,
// as the cost center report limits its rows (reportCenters): nil for all,
// the one asked for, or those at the node of a cost center hierarchy and
// below it under today's tree; with both, the one if it is among them. ok
// is false when none remain.
func (AssignmentBalances) CostCenters(ctx context.Context, center, node *uuid.UUID) ([]uuid.UUID, bool, error) {
	return assignmentCenters(ctx, costCenterBalances, center, node)
}

// ProfitCenters are the profit centers a plan against actual is limited
// to, as the profit center report limits its rows: as CostCenters, with a
// node of a profit center hierarchy (T56g3).
func (AssignmentBalances) ProfitCenters(ctx context.Context, center, node *uuid.UUID) ([]uuid.UUID, bool, error) {
	return assignmentCenters(ctx, profitCenterBalances, center, node)
}

func assignmentCenters(ctx context.Context, k reportKind, center, node *uuid.UUID) ([]uuid.UUID, bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, false, err
	}
	return reportCenters(ctx, tx, k, center, node)
}

// CenterAccount is the key of a row of actuals: a center (cost or profit,
// as asked for) and an account. Rows come in its order, by center, then
// account.
type CenterAccount struct{ CenterID, AccountID uuid.UUID }

// AssignmentActual is the actual of a center on an account over the
// periods asked for, in local currency, debit positive.
type AssignmentActual struct {
	CenterAccount
	Amount money.Minor
}

// ActualsQuery asks for the actuals of a legal entity's centers in a
// range of periods of a fiscal year: of the centers given (nil: every
// one), with keys after After (nil: from the first), at most Limit rows.
type ActualsQuery struct {
	LegalEntityID        uuid.UUID
	FiscalYear           int16
	PeriodFrom, PeriodTo int16
	Centers              []uuid.UUID
	After                *CenterAccount
	Limit                int
}

// CostCenterActuals reads the leading ledger's actuals by cost center and
// account (plan compares with the leading ledger, ADR-0050 §8) as the cost
// center report reads them: the projected balances plus the lines of
// entries still queued, so they are exact at the read. A tenant without a
// leading ledger has none.
func (AssignmentBalances) CostCenterActuals(ctx context.Context, q ActualsQuery) ([]AssignmentActual, error) {
	return actuals(ctx, costCenterBalances, q)
}

// ProfitCenterActuals reads the leading ledger's actuals by profit center
// and account as the profit center report reads them (T56g3): the profit
// center each line carries, entered or derived at posting (§5), summed
// over the segments, on profit and loss accounts only, exact at the read.
func (AssignmentBalances) ProfitCenterActuals(ctx context.Context, q ActualsQuery) ([]AssignmentActual, error) {
	return actuals(ctx, profitCenterBalances, q)
}

// actuals is planned per call (pagination.PlanPerCall), as a listing is:
// its centers, its period range and its page's start are optional, and
// from a cached statement's sixth run PostgreSQL took a generic plan
// that keeps them as filters (360,000 balances: ten profit centers'
// actuals 0.8 ms to 2.6-8.8 ms, every center's 162 ms to 178-201 ms).
func actuals(ctx context.Context, k reportKind, q ActualsQuery) ([]AssignmentActual, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return nil, err
	}
	var afterCenter, afterAccount *uuid.UUID
	if q.After != nil {
		afterCenter, afterAccount = &q.After.CenterID, &q.After.AccountID
	}
	pnl := ``
	if k.pnlOnly {
		pnl = ` AND ` + pnlAccount
	}
	// $1-$8 are the report's (rows); $9 and $10 the key the page starts after.
	rows, _ := tx.Query(ctx, `SELECT center_id, account_id, sum(debit_lc - credit_lc)::bigint FROM (`+k.rows()+`) b
		WHERE ($9::uuid IS NULL OR (center_id, account_id) > ($9, $10::uuid))`+pnl+`
		GROUP BY 1, 2 ORDER BY 1, 2 LIMIT $11`, pagination.PlanPerCall,
		q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, q.Centers, nil, nil, afterCenter, afterAccount, q.Limit)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssignmentActual, error) {
		var a AssignmentActual
		return a, errs.Wrapf(r.Scan(&a.CenterID, &a.AccountID, &a.Amount), "scan "+k.table+" actual")
	})
	if err != nil {
		return nil, fmt.Errorf("ledger: %s actuals of %s in %d: %w", k.table, q.LegalEntityID, q.FiscalYear, err)
	}
	return out, nil
}

// OrderActualKey is the key of a row of an internal order's actuals: an
// account, by its number, and a fiscal period. Rows come in its order.
type OrderActualKey struct {
	AccountNumber string
	AccountID     uuid.UUID
	Period        int16
}

// OrderActual is what was posted to an internal order on an account in a
// period, in local currency: the debits, the credits (positive) and the
// debits less the credits.
type OrderActual struct {
	OrderActualKey
	AccountName            string
	Debit, Credit, Balance money.Minor
}

// OrderActualsQuery asks for the actuals of an internal order of a legal
// entity in a range of periods of a fiscal year: the rows with keys after
// After (nil: from the first), at most Limit.
type OrderActualsQuery struct {
	LegalEntityID, OrderID uuid.UUID
	FiscalYear             int16
	PeriodFrom, PeriodTo   int16
	After                  *OrderActualKey
	Limit                  int
}

// OrderActuals are a page of an order's actuals and the totals of the
// whole selection, whatever the page.
type OrderActuals struct {
	Rows                   []OrderActual
	Debit, Credit, Balance money.Minor
}

// orderLines are the leading ledger's lines of an internal order in the
// periods asked for ($1-$6), found by the order's partial index (000270).
const orderLines = ` FROM ledger.journal_line l WHERE l.legal_entity_id = $1 AND l.ledger_id = $2 AND l.internal_order_id = $3
	AND l.fiscal_year = $4 AND l.fiscal_period BETWEEN $5 AND $6`

// orderSums are a selection of lines' debits, credits and balance.
const orderSums = `coalesce(sum(l.amount_lc) FILTER (WHERE l.amount_lc > 0), 0)::bigint, coalesce(-sum(l.amount_lc) FILTER (WHERE l.amount_lc < 0), 0)::bigint,
	coalesce(sum(l.amount_lc), 0)::bigint`

// OrderActuals reads the leading ledger's actuals of an internal order by
// account and period (ADR-0064 §2, T60b): the journal lines that name the
// order, a reversal's included, read from the lines themselves, so they
// are exact at the read. A tenant without a leading ledger has none.
func (AssignmentBalances) OrderActuals(ctx context.Context, q OrderActualsQuery) (OrderActuals, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return OrderActuals{}, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return OrderActuals{}, err
	}
	var out OrderActuals
	if err := tx.QueryRow(ctx, `SELECT `+orderSums+orderLines, q.LegalEntityID, leading, q.OrderID, q.FiscalYear, q.PeriodFrom, q.PeriodTo).
		Scan(&out.Debit, &out.Credit, &out.Balance); err != nil {
		return OrderActuals{}, fmt.Errorf("ledger: total actuals of internal order %s in %d: %w", q.OrderID, q.FiscalYear, err)
	}
	var number *string
	var account *uuid.UUID
	var period *int16
	if q.After != nil {
		number, account, period = &q.After.AccountNumber, &q.After.AccountID, &q.After.Period
	}
	rows, _ := tx.Query(ctx, `SELECT a.number, s.account_id, s.fiscal_period, a.name, s.debit, s.credit, s.balance
		FROM (SELECT l.tenant_id, l.account_id, l.fiscal_period, `+orderSums+orderLines+` GROUP BY 1, 2, 3) AS s(tenant_id, account_id, fiscal_period, debit, credit, balance)
		JOIN ledger.gl_account a ON a.tenant_id = s.tenant_id AND a.id = s.account_id
		WHERE $7::text IS NULL OR (a.number, s.account_id, s.fiscal_period) > ($7, $8::uuid, $9::smallint)
		ORDER BY a.number, s.account_id, s.fiscal_period LIMIT $10`,
		q.LegalEntityID, leading, q.OrderID, q.FiscalYear, q.PeriodFrom, q.PeriodTo, number, account, period, q.Limit)
	out.Rows, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (OrderActual, error) {
		var a OrderActual
		return a, errs.Wrapf(r.Scan(&a.AccountNumber, &a.AccountID, &a.Period, &a.AccountName, &a.Debit, &a.Credit, &a.Balance), "scan internal order actual")
	})
	if err != nil {
		return OrderActuals{}, fmt.Errorf("ledger: actuals of internal order %s in %d: %w", q.OrderID, q.FiscalYear, err)
	}
	return out, nil
}

// OrderBalance is the leading ledger's balance of an internal order over
// every fiscal year (ADR-0064 §3, T60c): the debits less the credits of
// the journal lines that name the order, in local currency, read from
// the lines themselves through the order's index (000270), so it is
// exact at the read and is the total of OrderActuals over the years. A
// tenant without a leading ledger has none.
func (AssignmentBalances) OrderBalance(ctx context.Context, le, order uuid.UUID) (money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return 0, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return 0, err
	}
	var balance money.Minor
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(l.amount_lc), 0)::bigint FROM ledger.journal_line l
		WHERE l.legal_entity_id = $1 AND l.ledger_id = $2 AND l.internal_order_id = $3`, le, leading, order).Scan(&balance)
	return balance, errs.Wrapf(err, "ledger: balance of internal order %s", order)
}

// CostCenterValidOn says whether the cost center has a period in force on
// the day (ADR-0064 §3, T60d: the receiver of an order's settlement rule
// is valid on the day the rule is set). A center change can end the
// period later; the read takes no lock, and a posting to the center is
// checked on its own date.
func (AssignmentBalances) CostCenterValidOn(ctx context.Context, id uuid.UUID, day time.Time) (bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return false, err
	}
	var valid bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger.cost_center_period WHERE cost_center_id = $1 AND retired_by_change_id IS NULL
		AND daterange(valid_from, valid_to) @> $2::date)`, id, day).Scan(&valid)
	return valid, errs.Wrapf(err, "ledger: validity of cost center %s on %s", id, day.Format(time.DateOnly))
}

// CostCentersValidOn are the cost centers among ids that have a period
// in force on the day, as CostCenterValidOn says of one, in one read (an
// allocation run checks every sender and receiver of up to 20 segments:
// batch 112F, T60t). An id not in the result is not valid that day.
func (AssignmentBalances) CostCentersValidOn(ctx context.Context, ids []uuid.UUID, day time.Time) (map[uuid.UUID]bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT DISTINCT cost_center_id FROM ledger.cost_center_period WHERE cost_center_id = ANY($1) AND retired_by_change_id IS NULL
		AND daterange(valid_from, valid_to) @> $2::date`, ids, day)
	valid := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { valid[id] = true; return nil })
	return valid, errs.Wrapf(err, "ledger: validity of %d cost centers on %s", len(ids), day.Format(time.DateOnly))
}

// CostAccount is an account as an allocation reads it: its number,
// whether it is a primary cost account (cost_element primary_cost) or a
// secondary cost element (secondary), and whether it is active.
type CostAccount struct {
	Number      string
	PrimaryCost bool
	Secondary   bool
	Active      bool
	// Revenue is a revenue element's: a cycle's receivers may share by
	// their revenue on it (T60s).
	Revenue bool
}

// CostAccounts reads the accounts with the ids that are set up in the
// legal entity, keyed by id (ADR-0064 §5, T60f, T60g): a run charges the
// sender's costs on primary cost accounts alone, in account number
// order, an assessment cycle names a secondary cost element of its
// company, and a cycle by actual values primary cost or revenue accounts
// (T60s). An id that is no account of the legal entity has no entry.
func (AssignmentBalances) CostAccounts(ctx context.Context, legalEntity uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]CostAccount, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT a.id, a.number, a.cost_element = $3, a.cost_element = $4, a.status = 'active', a.cost_element = $5
		FROM ledger.gl_account a JOIN ledger.company_account ca ON ca.tenant_id = a.tenant_id AND ca.account_id = a.id AND ca.legal_entity_id = $2
		WHERE a.id = ANY($1)`, ids, legalEntity, config.CostElementPrimaryCost, config.CostElementSecondary, config.CostElementRevenue)
	out := map[uuid.UUID]CostAccount{}
	var id uuid.UUID
	var a CostAccount
	_, err = pgx.ForEachRow(rows, []any{&id, &a.Number, &a.PrimaryCost, &a.Secondary, &a.Active, &a.Revenue}, func() error { out[id] = a; return nil })
	return out, errs.Wrapf(err, "ledger: accounts of an allocation in %s", legalEntity)
}

// PeriodKey names a fiscal period by its year and number.
type PeriodKey struct{ FiscalYear, Period int16 }

// OrderAccountBalance is the balance of an internal order on an account,
// in local currency, debit positive.
type OrderAccountBalance struct {
	AccountID     uuid.UUID
	AccountNumber string
	Balance       money.Minor
}

// OrderAccountBalances are the leading ledger's balances of an internal
// order per account, the accounts whose balance is not zero, by account
// number (ADR-0064 §3, T60e): the journal lines that name the order in
// every fiscal period up to upTo, special periods of earlier years
// included, or in every period when upTo is nil. An order's settlement
// credits it on the accounts it was charged on, so what is left is what
// is not settled yet. Read from the lines themselves through the order's
// index (000270), so it is exact at the read; a caller that posts what
// it reads holds the order against other postings. A tenant without a
// leading ledger has none.
func (AssignmentBalances) OrderAccountBalances(ctx context.Context, le, order uuid.UUID, upTo *PeriodKey) ([]OrderAccountBalance, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return nil, err
	}
	var year, period *int16
	if upTo != nil {
		year, period = &upTo.FiscalYear, &upTo.Period
	}
	rows, _ := tx.Query(ctx, `SELECT s.account_id, a.number, s.balance
		FROM (SELECT l.tenant_id, l.account_id, sum(l.amount_lc)::bigint FROM ledger.journal_line l
			WHERE l.legal_entity_id = $1 AND l.ledger_id = $2 AND l.internal_order_id = $3
				AND ($4::smallint IS NULL OR (l.fiscal_year, l.fiscal_period) <= ($4, $5::smallint))
			GROUP BY 1, 2 HAVING sum(l.amount_lc) <> 0) AS s(tenant_id, account_id, balance)
		JOIN ledger.gl_account a ON a.tenant_id = s.tenant_id AND a.id = s.account_id
		ORDER BY a.number, s.account_id`, le, leading, order, year, period)
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[OrderAccountBalance])
	return out, errs.Wrapf(err, "ledger: balances by account of internal order %s", order)
}

// OrderUnsettled is what an internal order holds up to a period: the
// total of its accounts' balances, in local currency, debit positive, and
// how many accounts hold a balance.
type OrderUnsettled struct {
	Amount   money.Minor
	Accounts int32
}

// UnsettledOrders gives, of the internal orders with the ids, those that
// hold a balance on an account up to the period (OrderAccountBalances of
// each, in one read: a settlement run's selection, ADR-0064 As built,
// settlement run), keyed by order. An order without one has no entry. A
// tenant without a leading ledger has none.
func (AssignmentBalances) UnsettledOrders(ctx context.Context, le uuid.UUID, orders []uuid.UUID, upTo PeriodKey) (map[uuid.UUID]OrderUnsettled, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT s.internal_order_id, sum(s.balance)::bigint, count(*)::int
		FROM (SELECT l.internal_order_id, l.account_id, sum(l.amount_lc) FROM ledger.journal_line l
			WHERE l.legal_entity_id = $1 AND l.ledger_id = $2 AND l.internal_order_id = ANY($3) AND (l.fiscal_year, l.fiscal_period) <= ($4, $5::smallint)
			GROUP BY 1, 2 HAVING sum(l.amount_lc) <> 0) AS s(internal_order_id, account_id, balance)
		GROUP BY 1`, le, leading, orders, upTo.FiscalYear, upTo.Period)
	out := map[uuid.UUID]OrderUnsettled{}
	var id uuid.UUID
	var u OrderUnsettled
	_, err = pgx.ForEachRow(rows, []any{&id, &u.Amount, &u.Accounts}, func() error { out[id] = u; return nil })
	return out, errs.Wrapf(err, "ledger: unsettled balances of %d internal orders", len(orders))
}
