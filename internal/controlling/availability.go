package controlling

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Availability control of an order's budget (ADR-0064 §3, T60h). The
// ledger asks Consume, in the posting's transaction, for every order a
// posting adds to; the order's consumption with the posting is its actual
// costs over every year, the ledger's balance of its lines (commitments
// are not counted yet), plus what the posting adds. Above the refusal
// limit the posting is refused; above the warning limit it goes through
// and InternalOrderBudgetWarned is published with it. An order whose
// budget has annual values (T60l) is checked in the posting's fiscal year
// too, the one the ledger derived from the posting date and the company's
// fiscal year variant: its actual costs in that year plus the posting,
// against the year's budget (zero for a year without one), with the same
// limits.
//
// Locks: the posting already holds the order FOR SHARE (Orders with
// hold), so a budget change, which takes the order FOR UPDATE, is not
// under way; Consume then takes the budget rows FOR UPDATE, in order id
// order, before the actual and the annual values are read, so two
// postings to one order are checked one after the other and the second
// reads the first's lines. It is asked before the posting locks its
// centers and the number range, which a posting takes after it in the
// same order.

// budgetControl is an order's budget with its availability control, as a
// posting checks it: the overall amount and, when the budget has annual
// values, the posting's fiscal year's.
type budgetControl struct {
	OrderID      uuid.UUID
	Code, Name   string
	Version      int32
	Amount       money.Minor
	Warn, Refuse *int32
	Year         *budgetYear
}

// budgetYear is the posting's fiscal year's budget of an order whose
// budget has annual values: zero when that year has none.
type budgetYear struct {
	FiscalYear int16
	Amount     money.Minor
}

// Consume implements ledger.CostObjects.Consume: it returns the first
// order, in id order, whose consumption with the posting would be above
// its refusal limit, overall or in the posting's fiscal year, or
// uuid.Nil, and publishes a warning for each budget, overall or the
// year's, above its warning limit. An order without limits is not
// checked.
func (CostObjects) Consume(ctx context.Context, le uuid.UUID, cur string, entry uuid.UUID, year int16, posted map[uuid.UUID]money.Minor) (uuid.UUID, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	controls, err := heldControls(ctx, tx, slices.Collect(maps.Keys(posted)), year)
	if err != nil {
		return uuid.Nil, err
	}
	for _, c := range controls {
		checks, err := c.consumption(ctx, le, posted[c.OrderID])
		if err != nil {
			return uuid.Nil, err
		}
		for _, k := range checks {
			switch availabilityOf(k.consumption, k.budget, c.Warn, c.Refuse) {
			case availabilityAboveRefusal:
				return c.OrderID, nil
			case availabilityAboveWarning:
				if err := warn(ctx, tx, warning{le: le, currency: cur, entry: entry, control: c, check: k, posted: posted[c.OrderID]}); err != nil {
					return uuid.Nil, err
				}
			}
		}
	}
	return uuid.Nil, nil
}

// heldControls holds the budgets of the orders that have an availability
// control FOR UPDATE, in order id order, and reads, under that lock, the
// fiscal year's annual value of each whose budget has annual values.
func heldControls(ctx context.Context, tx pgx.Tx, orders []uuid.UUID, year int16) ([]budgetControl, error) {
	rows, _ := tx.Query(ctx, `SELECT b.internal_order_id, o.code, o.name, b.version, b.amount, b.warn_percent, b.refuse_percent
		FROM controlling.order_budget b JOIN controlling.internal_order o ON o.tenant_id = b.tenant_id AND o.id = b.internal_order_id
		WHERE b.internal_order_id = ANY($1) AND (b.warn_percent IS NOT NULL OR b.refuse_percent IS NOT NULL)
		ORDER BY b.internal_order_id FOR UPDATE OF b`, orders)
	controls, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (budgetControl, error) {
		var c budgetControl
		err := r.Scan(&c.OrderID, &c.Code, &c.Name, &c.Version, &c.Amount, &c.Warn, &c.Refuse)
		return c, errs.Wrapf(err, "controlling: scan order budget control")
	})
	if err != nil || len(controls) == 0 {
		return controls, errs.Wrapf(err, "controlling: hold the budgets of the orders posted to")
	}
	ids, versions := make([]uuid.UUID, len(controls)), make([]int32, len(controls))
	for i, c := range controls {
		ids[i], versions[i] = c.OrderID, c.Version
	}
	// One row per order whose budget's version has annual values; a
	// version holds a fiscal year at most once, so max is that year's.
	rows, _ = tx.Query(ctx, `SELECT y.internal_order_id, coalesce(max(y.amount) FILTER (WHERE y.fiscal_year = $3), 0)::bigint
		FROM controlling.order_budget_year y JOIN unnest($1::uuid[], $2::integer[]) AS v(id, version) ON y.internal_order_id = v.id AND y.budget_version = v.version
		GROUP BY y.internal_order_id`, ids, versions, year)
	annual := map[uuid.UUID]money.Minor{}
	var id uuid.UUID
	var amount money.Minor
	if _, err := pgx.ForEachRow(rows, []any{&id, &amount}, func() error { annual[id] = amount; return nil }); err != nil {
		return nil, fmt.Errorf("controlling: annual budgets of the orders posted to in %d: %w", year, err)
	}
	for i := range controls {
		if a, ok := annual[controls[i].OrderID]; ok {
			controls[i].Year = &budgetYear{FiscalYear: year, Amount: a}
		}
	}
	return controls, nil
}

// budgetCheck is one budget a posting is checked against: the overall
// budget (year nil) or a fiscal year's, with the order's actual costs
// against it and its consumption, the actual with the posting.
type budgetCheck struct {
	year                        *int16
	budget, actual, consumption money.Minor
}

// consumption is what the posting is checked against: the overall budget
// and, for a budget with annual values, the fiscal year's, each with the
// order's actual costs read under the budget's lock plus what the posting
// adds.
func (c budgetControl) consumption(ctx context.Context, le uuid.UUID, posted money.Minor) ([]budgetCheck, error) {
	overall, err := ledger.AssignmentBalances{}.OrderBalance(ctx, le, c.OrderID)
	if err != nil {
		return nil, fmt.Errorf("controlling: actual costs of internal order %s: %w", c.OrderID, err)
	}
	checks := []budgetCheck{{budget: c.Amount, actual: overall}}
	if c.Year != nil {
		years, err := ledger.AssignmentBalances{}.OrderYearBalances(ctx, le, c.OrderID)
		if err != nil {
			return nil, fmt.Errorf("controlling: actual costs of internal order %s by fiscal year: %w", c.OrderID, err)
		}
		inYear := budgetCheck{year: &c.Year.FiscalYear, budget: c.Year.Amount}
		if i := slices.IndexFunc(years, func(b ledger.OrderYearBalance) bool { return b.FiscalYear == c.Year.FiscalYear }); i >= 0 {
			inYear.actual = years[i].Balance
		}
		checks = append(checks, inYear)
	}
	for i := range checks {
		if checks[i].consumption, err = money.Sum(checks[i].actual, posted); err != nil {
			return nil, fmt.Errorf("controlling: consumption of internal order %s: %w", c.OrderID, err)
		}
	}
	return checks, nil
}

// warning is a posting above an order's warning limit: the company and
// its currency, the leading ledger's entry being posted, the order's
// budget, the budget it is above, overall or a fiscal year's, with the
// consumption against it, and what the posting adds.
type warning struct {
	le       uuid.UUID
	currency string
	entry    uuid.UUID
	control  budgetControl
	check    budgetCheck
	posted   money.Minor
}

// warn publishes InternalOrderBudgetWarned for a posting that takes the
// order above its warning limit, naming the entry and, for a fiscal
// year's budget, the year. The posting is audited by the ledger; the
// warning changes nothing of the order's, so it is published, not
// audited.
func warn(ctx context.Context, tx pgx.Tx, w warning) error {
	exp, err := currency.Exponent(ctx, tx, w.currency, nil)
	if err != nil {
		return fmt.Errorf("controlling: digits of %s: %w", w.currency, err)
	}
	c, k := w.control, w.check
	payload := map[string]any{"internal_order_id": c.OrderID, "legal_entity_id": w.le, "code": c.Code, "name": c.Name, "journal_entry_id": w.entry,
		"budget": money.EventAmount(k.budget, w.currency, exp), "consumption": money.EventAmount(k.consumption, w.currency, exp),
		"posted": money.EventAmount(w.posted, w.currency, exp), "warn_percent": *c.Warn}
	if k.budget != 0 {
		payload["consumed_percent"] = money.PercentOf(k.consumption, k.budget)
	}
	if k.year != nil {
		payload["fiscal_year"] = *k.year
	}
	_, err = outbox.Add(ctx, outbox.Event{Context: "controlling", Name: "internal_order_budget_warned", AggregateType: "controlling.internal_order",
		AggregateID: c.OrderID, Payload: payload})
	return err
}
