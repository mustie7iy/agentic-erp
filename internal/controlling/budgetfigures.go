package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
)

// The figures of an order's budget (ADR-0064 As built T60o): its original,
// the supplements added to it and the returns taken off it, and since
// T60r the transfers from other orders added and those to other orders
// taken off, overall and per fiscal year, read from the budget's history
// rather than kept beside
// it, so a change written by the previous version during a rolling
// release counts as well (06 §6.4). A PATCH enters the original: one that
// changes the overall amount makes it the original and the supplements
// and returns count from it; one that changes a year's value does so for
// that year, and a year it leaves as it was keeps its own. A PATCH's change
// kept before T60o (kind `set`) counts as an original one. Budgets set
// before T60h have no rows for their first versions: what they held when
// the history starts is their original.

// budgetFigure is one budget's figures: the current value, and what the
// supplements, returns and transfers since its original moved it by.
type budgetFigure struct {
	value, supplements, returns, transfersIn, transfersOut money.Minor
}

// original is the value before the supplements, returns and transfers:
// the one last entered, or the first the history shows, zero or more.
// Bound: the value is zero or more and what raised it (supplements and
// transfers in) at most the largest amount (moved), so the value less
// that cannot overflow; adding back what lowered it (returns and
// transfers out, an amount too) gives that original, an amount a change
// once held.
func (f budgetFigure) original() money.Minor {
	return f.value - (f.supplements + f.transfersIn) + (f.returns + f.transfersOut)
}

// moved adds a supplement's, return's or transfer's amount to the figure,
// keeping what raised the budget and what lowered it each an amount.
func (f budgetFigure) moved(kind string, amount money.Minor) (budgetFigure, error) {
	var err error
	switch kind {
	case changeSupplement:
		f.supplements, err = money.Sum(f.supplements, amount)
	case changeReturn:
		f.returns, err = money.Sum(f.returns, amount)
	case changeTransferIn:
		f.transfersIn, err = money.Sum(f.transfersIn, amount)
	default: // a transfer out, the last kind that moves a budget
		f.transfersOut, err = money.Sum(f.transfersOut, amount)
	}
	if err != nil {
		return f, err
	}
	if _, err = money.Sum(f.supplements, f.transfersIn); err != nil {
		return f, err
	}
	_, err = money.Sum(f.returns, f.transfersOut)
	return f, err
}

// moving is whether a change of the kind moves the budget by an amount
// (a supplement, a return or either side of a transfer) rather than
// entering it (a PATCH's); raising is whether it raises the budget.
func moving(kind string) bool {
	return kind == changeSupplement || kind == changeReturn || kind == changeTransferIn || kind == changeTransferOut
}

func raising(kind string) bool { return kind == changeSupplement || kind == changeTransferIn }

// budgetFigures is the overall budget's figures and each fiscal year's of
// the version read.
type budgetFigures struct {
	overall budgetFigure
	years   map[int16]budgetFigure
}

// figureChange is a change as the figures read it.
type figureChange struct {
	Version       int32
	Kind          string
	Before        *money.Minor
	After         money.Minor
	Year          *int16
	supplementary bool // a supplement, a return or a transfer's side, not a PATCH's
}

// figuresOf reads the figures of the order's budget at version from its
// changes up to it and their annual values, in version order. The read is
// bounded by the budget's versions, one for each change a person makes.
func figuresOf(ctx context.Context, tx pgx.Tx, order uuid.UUID, version int32) (budgetFigures, error) {
	rows, _ := tx.Query(ctx, `SELECT budget_version, kind, budget_before, budget_after, fiscal_year FROM controlling.order_budget_change
		WHERE internal_order_id = $1 AND budget_version <= $2 ORDER BY budget_version`, order, version)
	changes, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (figureChange, error) {
		var c figureChange
		err := r.Scan(&c.Version, &c.Kind, &c.Before, &c.After, &c.Year)
		c.supplementary = moving(c.Kind)
		return c, errs.Wrapf(err, "controlling: scan order budget change")
	})
	if err != nil {
		return budgetFigures{}, fmt.Errorf("controlling: the changes of the budget of internal order %s: %w", order, err)
	}
	versions := make([]int32, len(changes))
	for i, c := range changes {
		versions[i] = c.Version
	}
	annual, err := annualOfVersions(ctx, tx, order, versions)
	if err != nil {
		return budgetFigures{}, err
	}
	f := budgetFigures{years: map[int16]budgetFigure{}}
	for _, c := range changes {
		if f, err = f.applied(c, annual[c.Version]); err != nil {
			return budgetFigures{}, errs.Wrapf(err, "controlling: the figures of the budget of internal order %s at version %d", order, c.Version)
		}
	}
	return f, nil
}

// applied is the figures after the change, with the annual values it left.
func (f budgetFigures) applied(c figureChange, annual []annualBudget) (budgetFigures, error) {
	// A supplement or a transfer in raises the budget and a return or a
	// transfer out lowers it (order_budget_change_direction), each from a
	// budget of zero or more, so the amount moved is positive and cannot
	// overflow.
	var amount money.Minor
	switch {
	case c.supplementary && raising(c.Kind):
		amount = c.After - *c.Before
	case c.supplementary:
		amount = *c.Before - c.After
	case c.Before == nil || *c.Before != c.After:
		f.overall = budgetFigure{}
	}
	var err error
	if c.supplementary {
		if f.overall, err = f.overall.moved(c.Kind, amount); err != nil {
			return budgetFigures{}, err
		}
	}
	f.overall.value = c.After
	years := make(map[int16]budgetFigure, len(annual))
	for _, a := range annual {
		y, had := f.years[a.Year]
		if !c.supplementary && (!had || y.value != a.Amount) {
			y = budgetFigure{}
		}
		if c.Year != nil && *c.Year == a.Year {
			if y, err = y.moved(c.Kind, amount); err != nil {
				return budgetFigures{}, err
			}
		}
		y.value = a.Amount
		years[a.Year] = y
	}
	f.years = years
	return f, nil
}
