package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Annual budgets of an internal order (T60m, migration 000512; ADR-0064
// As built T60m): per version of the budget, each fiscal year once, zero
// or more, together at most the version's overall budget, insert-only.

const budgetYearSQL = `INSERT INTO controlling.order_budget_year (tenant_id, internal_order_id, budget_version, fiscal_year, amount) VALUES ($1, $2, $3, $4, $5)`

// budgetYears is an order with a budget of 1,000.00 at version 1, its
// change kept, and a second version of 500.00.
func budgetYears(t *testing.T) orderFixture {
	t.Helper()
	f := newOrders(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor),
			step(budgetChangeSQL, f.tenant, id(), f.released, 1, "set", nil, 100_000, nil, nil, nil, f.actor),
			step(budgetChangeSQL, f.tenant, id(), f.released, 2, "return", 100_000, 50_000, nil, nil, nil, f.actor))
	})
	return f
}

func TestOrderBudgetYearRules(t *testing.T) {
	need(t)
	f := budgetYears(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, budgetYearSQL, f.tenant, f.released, 1, 2026, 60_000) })
	year := func(version, fiscalYear int, amount int64) []any {
		return []any{f.tenant, f.released, version, fiscalYear, amount}
	}
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a year before 1900":          {budgetYearSQL, year(1, 1899, 1), "order_budget_year_fiscal_year"},
		"a year after 2999":           {budgetYearSQL, year(1, 3000, 1), "order_budget_year_fiscal_year"},
		"a negative budget":           {budgetYearSQL, year(1, 2027, -1), "order_budget_year_not_negative"},
		"a version that was not kept": {budgetYearSQL, year(3, 2027, 1), "order_budget_year_change"},
		"a year of another order":     {budgetYearSQL, []any{f.tenant, f.created, 1, 2027, 1}, "order_budget_year_change"},
		"a year twice in a version":   {budgetYearSQL, year(1, 2026, 1), "order_budget_year_pkey"},
		"a year above the overall":    {budgetYearSQL, year(2, 2027, 50_001), "exceed its overall budget"},
		"years together above the overall, in one statement": {`INSERT INTO controlling.order_budget_year (tenant_id, internal_order_id, budget_version, fiscal_year, amount)
			VALUES ($1, $2, 2, 2026, 30000), ($1, $2, 2, 2027, 20001)`, []any{f.tenant, f.released}, "exceed its overall budget"},
		"a year that takes them above the overall": {budgetYearSQL, year(1, 2027, 40_001), "exceed its overall budget"},
		"a year changed": {`UPDATE controlling.order_budget_year SET amount = 1 WHERE internal_order_id = $1`, []any{f.released}, "permission denied"},
		"a year deleted": {`DELETE FROM controlling.order_budget_year WHERE internal_order_id = $1`, []any{f.released}, "permission denied"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, c.sql, c.args...), c.want)
		})
	}
	t.Run("years together at the overall, a year of zero, and the same year in another version", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, step(budgetYearSQL, year(1, 2027, 40_000)...), step(budgetYearSQL, year(1, 2028, 0)...), step(budgetYearSQL, year(2, 2026, 50_000)...))
		})
	})
	t.Run("another tenant sees none", func(t *testing.T) {
		var n int
		mustApp(t, id(), func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), `SELECT count(*) FROM controlling.order_budget_year`).Scan(&n)
		})
		if n != 0 {
			t.Errorf("annual budgets another tenant sees: got %d, want 0", n)
		}
	})
}

// TestOrderBudgetYearsAsOwner: past the grants, as the owner, a year's
// budget is neither changed nor deleted, and the overall budget still
// holds.
func TestOrderBudgetYearsAsOwner(t *testing.T) {
	need(t)
	f := budgetYears(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error { return exec(tx, budgetYearSQL, f.tenant, f.released, 1, 2026, 60_000) })
	for name, c := range map[string]struct {
		sql  string
		args []any
		want string
	}{
		"a year changed":           {`UPDATE controlling.order_budget_year SET amount = 1 WHERE internal_order_id = $1`, []any{f.released}, "insert-only"},
		"a year deleted":           {`DELETE FROM controlling.order_budget_year WHERE internal_order_id = $1`, []any{f.released}, "insert-only"},
		"a year above the overall": {budgetYearSQL, []any{f.tenant, f.released, 1, 2027, 40_001}, "exceed its overall budget"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, asApp(t, f.tenant, asOwner(func(tx pgx.Tx) error { return exec(tx, c.sql, c.args...) })), c.want)
		})
	}
}

// TestOrderBudgetYearsDownRefused (migration 000512): the down refuses,
// rather than drops, annual budgets the previous version cannot hold (06
// §6.4).
func TestOrderBudgetYearsDownRefused(t *testing.T) {
	need(t)
	f := newOrders(t)
	downRefused(t, migrationNamed(t, "000512_order_budget_years").Down, f.tenant, []stmt{
		step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor),
		step(budgetChangeSQL, f.tenant, id(), f.released, 1, "set", nil, 100_000, nil, nil, nil, f.actor),
		step(budgetYearSQL, f.tenant, f.released, 1, 2026, 100_000),
	}, "annual budgets of internal orders exist")
}
