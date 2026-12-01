package controlling

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// Annual budgets of an internal order (ADR-0064 As built T60m): beside
// its overall amount, an order's budget may be given per fiscal year, the
// years together at most the overall budget. The values belong to a
// version of the budget (controlling.order_budget_year, insert-only):
// every change of a budget that has them writes the values in force after
// it under the version it made, so the current ones are those of the
// budget's version and the change history shows each version's. A
// posting to an order with annual values is held to its fiscal year's
// budget as well as to the overall one (Consume).

func init() {
	// The database's part of the rule (000512): the application refuses
	// annual budgets above the overall budget first (annualWithinOverall).
	problem.RegisterConstraint("order_budget_years_within_overall", func() *problem.Problem {
		return budgetInvalid("annual_budgets", "annual budgets that together are at most the overall budget")
	})
}

// annualBudget is an order's budget in one fiscal year.
type annualBudget struct {
	Year   int16
	Amount money.Minor
}

// annualOf reads the annual values of the order's budget at version, in
// fiscal year order: none for a budget without them. A version's values
// never change, so they need no lock.
func annualOf(ctx context.Context, tx pgx.Tx, order uuid.UUID, version int32) ([]annualBudget, error) {
	rows, _ := tx.Query(ctx, `SELECT fiscal_year, amount FROM controlling.order_budget_year WHERE internal_order_id = $1 AND budget_version = $2
		ORDER BY fiscal_year`, order, version)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (annualBudget, error) {
		var a annualBudget
		return a, r.Scan(&a.Year, &a.Amount)
	})
	return out, errs.Wrapf(err, "controlling: annual budgets of internal order %s at version %d", order, version)
}

// annualOfVersions reads the annual values of the order's budget at each
// of the versions, keyed by version, each in fiscal year order.
func annualOfVersions(ctx context.Context, tx pgx.Tx, order uuid.UUID, versions []int32) (map[int32][]annualBudget, error) {
	rows, _ := tx.Query(ctx, `SELECT budget_version, fiscal_year, amount FROM controlling.order_budget_year
		WHERE internal_order_id = $1 AND budget_version = ANY($2) ORDER BY budget_version, fiscal_year`, order, versions)
	out := map[int32][]annualBudget{}
	var version int32
	var a annualBudget
	_, err := pgx.ForEachRow(rows, []any{&version, &a.Year, &a.Amount}, func() error { out[version] = append(out[version], a); return nil })
	return out, errs.Wrapf(err, "controlling: annual budgets of the versions of internal order %s", order)
}

// writeAnnual keeps the annual values as those of the budget's version,
// in one statement, so the database's check of their total against the
// version's overall budget (order_budget_years_within_overall) sees them
// all. A budget without annual values writes none.
func writeAnnual(ctx context.Context, tx pgx.Tx, tenant, order uuid.UUID, version int32, annual []annualBudget) error {
	if len(annual) == 0 {
		return nil
	}
	years, amounts := make([]int16, len(annual)), make([]int64, len(annual))
	for i, a := range annual {
		years[i], amounts[i] = a.Year, int64(a.Amount)
	}
	_, err := tx.Exec(ctx, `INSERT INTO controlling.order_budget_year (tenant_id, internal_order_id, budget_version, fiscal_year, amount)
		SELECT $1, $2, $3, y, a FROM unnest($4::smallint[], $5::bigint[]) AS x(y, a)`, tenant, order, version, years, amounts)
	return errs.Wrapf(err, "controlling: keep the annual budgets of internal order %s at version %d", order, version)
}

// annualTotal is what the years' budgets add up to: at most
// maxAnnualBudgets amounts, each zero or more, so an overflow is the
// refusal of an amount no budget can hold.
func annualTotal(annual []annualBudget) (money.Minor, error) {
	amounts := make([]money.Minor, len(annual))
	for i, a := range annual {
		amounts[i] = a.Amount
	}
	return money.Sum(amounts...)
}

// maxAnnualBudgets is the most fiscal years a budget's version holds, the
// contract's maxItems of its annual values.
const maxAnnualBudgets = 20

// movedYear is the annual values with year's budget moved by delta, in
// fiscal year order: a year's supplement or return (T60o), which gives a
// year without a budget of its own its first, unless the budget holds as
// many years as it may. A year's budget is at most the overall budget,
// which the supplement raised by delta, and a return is at most the
// year's budget (returnedFromYear), so the sum is an amount of zero or
// more that cannot overflow.
func movedYear(annual []annualBudget, year int16, delta money.Minor) ([]annualBudget, error) {
	out := slices.Clone(annual)
	i, found := slices.BinarySearchFunc(out, year, func(a annualBudget, y int16) int { return cmp.Compare(a.Year, y) })
	if !found {
		if len(out) == maxAnnualBudgets {
			return nil, budgetInvalid("fiscal_year", fmt.Sprintf("a fiscal year the budget has annual budgets in: it has %d, the most it may", maxAnnualBudgets))
		}
		out = slices.Insert(out, i, annualBudget{Year: year})
	}
	out[i].Amount += delta // bounded as said above
	return out, nil
}

// annualRequested reads the annual values a patch names: each fiscal year
// once, each budget zero or more in the company's currency, in fiscal
// year order. An empty list removes them.
func annualRequested(in []gen.InternalOrderAnnualBudgetValue, currency string, exp int) ([]annualBudget, error) {
	out := make([]annualBudget, 0, len(in))
	seen := map[int32]bool{}
	for i, v := range in {
		field := fmt.Sprintf("annual_budgets[%d]", i)
		if seen[v.FiscalYear] {
			return nil, budgetInvalid(field+".fiscal_year", fmt.Sprintf("a fiscal year named once; %d is named before", v.FiscalYear))
		}
		seen[v.FiscalYear] = true
		amount, err := budgetAmount(field+".budget", v.Budget, currency, exp, false)
		if err != nil {
			return nil, err
		}
		out = append(out, annualBudget{Year: int16(v.FiscalYear), Amount: amount}) // the contract holds the year to 1900-2999
	}
	slices.SortFunc(out, func(a, b annualBudget) int { return cmp.Compare(a.Year, b.Year) })
	return out, nil
}

// annualWithinOverall refuses annual values that together exceed the
// overall budget they sit beside: on annual_budgets when the patch names
// them, on budget.amount when it lowers the overall budget below them.
func annualWithinOverall(next orderBudget, named bool, currency string, exp int) error {
	total, err := annualTotal(next.Annual)
	if err != nil {
		return budgetInvalid("annual_budgets", "annual budgets that an amount can add up")
	}
	if total <= next.Amount {
		return nil
	}
	if named {
		return budgetInvalid("annual_budgets", fmt.Sprintf("annual budgets that together are at most the overall budget, %s %s; they are %s %s",
			next.Amount.Plain(exp), currency, total.Plain(exp), currency))
	}
	return budgetInvalid("budget.amount", fmt.Sprintf("at least the annual budgets' total, %s %s", total.Plain(exp), currency))
}

// annualToAPI is the budget per fiscal year against the order's actual in
// each, with its original, supplements and returns (T60o) and transfers
// (T60r): the years with a budget and, beside them, the years with an
// actual, at a budget of zero, as a posting in such a year is checked
// (Consume). Both lists are in fiscal year order.
func annualToAPI(b orderBudget, actuals []ledger.OrderYearBalance, figures map[int16]budgetFigure, currency string, exp int) ([]gen.InternalOrderAnnualBudget, error) {
	budgets, balances := map[int16]money.Minor{}, map[int16]money.Minor{}
	years := make([]int16, 0, len(b.Annual)+len(actuals))
	for _, a := range b.Annual {
		budgets[a.Year] = a.Amount
		years = append(years, a.Year)
	}
	for _, a := range actuals {
		balances[a.FiscalYear] = a.Balance
		years = append(years, a.FiscalYear)
	}
	slices.Sort(years)
	years = slices.Compact(years)
	out := make([]gen.InternalOrderAnnualBudget, len(years))
	for i, y := range years {
		budget, actual := budgets[y], balances[y]
		remaining, err := money.Diff(budget, actual)
		if err != nil {
			return nil, fmt.Errorf("controlling: what remains of the budget of %d: %w", y, err)
		}
		// The figures were read at the budget's version, so a year with a
		// budget has its figure at that budget; a year without one has none,
		// its original zero.
		f := figures[y]
		f.value = budget
		out[i] = gen.InternalOrderAnnualBudget{FiscalYear: int32(y), Budget: apitypes.Money(budget, currency, exp), Original: apitypes.Money(f.original(), currency, exp),
			Supplements: apitypes.Money(f.supplements, currency, exp), Returns: apitypes.Money(f.returns, currency, exp),
			TransfersIn: apitypes.Money(f.transfersIn, currency, exp), TransfersOut: apitypes.Money(f.transfersOut, currency, exp),
			Actual: apitypes.Money(actual, currency, exp), Remaining: apitypes.Money(remaining, currency, exp), Exceeded: actual > budget}
		if budget != 0 {
			out[i].ConsumedPercent.SetTo(money.PercentOf(actual, budget))
		}
		if b.Warn != nil || b.Refuse != nil {
			out[i].Availability.SetTo(availabilityOf(actual, budget, b.Warn, b.Refuse))
		}
	}
	return out, nil
}

// annualValuesToAPI is a version's annual values as a change shows them.
func annualValuesToAPI(annual []annualBudget, currency string, exp int) []gen.InternalOrderAnnualBudgetValue {
	if len(annual) == 0 {
		return nil
	}
	out := make([]gen.InternalOrderAnnualBudgetValue, len(annual))
	for i, a := range annual {
		out[i] = gen.InternalOrderAnnualBudgetValue{FiscalYear: int32(a.Year), Budget: apitypes.Money(a.Amount, currency, exp)}
	}
	return out
}

// annualDetail is a version's annual values as audit details and events
// carry them: each year with its budget, in fiscal year order.
func annualDetail(annual []annualBudget, amount func(money.Minor) any) []map[string]any {
	out := make([]map[string]any, len(annual))
	for i, a := range annual {
		out[i] = map[string]any{"fiscal_year": a.Year, "budget": amount(a.Amount)}
	}
	return out
}
