package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Original budgets, and supplements and returns of a fiscal year's budget
// (T60o, migrations 000521 and 000522; ADR-0064 As built T60o): a change
// may be of kind original besides set, supplement and return, and only a
// supplement or a return names a fiscal year, from 1900 to 2999.

const budgetYearChangeSQL = `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after,
	fiscal_year, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

func TestOrderBudgetChangeKindRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor),
			step(budgetYearChangeSQL, f.tenant, id(), f.released, 1, "original", nil, 100_000, nil, f.actor))
	})
	change := func(kind string, before any, after int64, year any) []any {
		return []any{f.tenant, id(), f.released, 2, kind, before, after, year, f.actor}
	}
	for name, c := range map[string]struct {
		args []any
		want string
	}{
		"a year before 1900":            {change("supplement", 100_000, 100_001, 1899), "order_budget_change_fiscal_year"},
		"a year after 2999":             {change("return", 100_000, 99_999, 3000), "order_budget_change_fiscal_year"},
		"an original change of a year":  {change("original", 100_000, 100_001, 2026), "order_budget_change_year_kind"},
		"a set change of a year":        {change("set", 100_000, 100_001, 2026), "order_budget_change_year_kind"},
		"a kind that is none, original": {change("originals", 100_000, 100_001, nil), "order_budget_change_kind"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, budgetYearChangeSQL, c.args...), c.want)
		})
	}
	t.Run("an original change, a year's supplement and a year's return, at the bounds", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, step(budgetYearChangeSQL, change("original", 100_000, 100_000, nil)...),
				step(budgetYearChangeSQL, f.tenant, id(), f.released, 3, "supplement", 100_000, 100_001, 1900, f.actor),
				step(budgetYearChangeSQL, f.tenant, id(), f.released, 4, "return", 100_001, 100_000, 2999, f.actor))
		})
	})
}

// TestOrderBudgetChangeKindsDownRefused (migration 000521): the down
// refuses, rather than drops, original changes and fiscal years'
// supplements and returns the previous version cannot hold (06 §6.4).
func TestOrderBudgetChangeKindsDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000521_order_budget_change_kinds").Down
	for name, rows := range map[string]func(f orderFixture) []stmt{
		"an original change": func(f orderFixture) []stmt {
			return []stmt{step(budgetYearChangeSQL, f.tenant, id(), f.released, 1, "original", nil, 100_000, nil, f.actor)}
		},
		"a year's supplement": func(f orderFixture) []stmt {
			return []stmt{step(budgetYearChangeSQL, f.tenant, id(), f.released, 1, "set", nil, 100_000, nil, f.actor),
				step(budgetYearChangeSQL, f.tenant, id(), f.released, 2, "supplement", 100_000, 100_001, 2026, f.actor)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOrders(t)
			downRefused(t, down, f.tenant, append([]stmt{step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor)}, rows(f)...),
				"original budget changes or fiscal years' supplements or returns of internal orders exist")
		})
	}
}
