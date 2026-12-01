package db

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

// Budget transferred between internal orders (T60r, migrations 000543 and
// 000544; ADR-0064 As built T60r): a transfer's change, of kind
// transfer_out or transfer_in, and only such a change, names its transfer
// and the other order, an order of the tenant other than its own; a
// transfer has one change of each kind; a transfer in raises a budget and
// a transfer out lowers one, each possibly a fiscal year's.

const budgetTransferChangeSQL = `INSERT INTO controlling.order_budget_change (tenant_id, id, internal_order_id, budget_version, kind, budget_before, budget_after,
	fiscal_year, transfer_id, counterpart_internal_order_id, created_by) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`

func TestOrderBudgetTransferRules(t *testing.T) {
	need(t)
	f := newOrders(t)
	mustApp(t, f.tenant, func(tx pgx.Tx) error {
		return all(tx, step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor),
			step(budgetYearChangeSQL, f.tenant, id(), f.released, 1, "original", nil, 100_000, nil, f.actor))
	})
	transfer := id()
	change := func(kind string, before, after int64, transfer, counterpart any) []any {
		return []any{f.tenant, id(), f.released, 2, kind, before, after, nil, transfer, counterpart, f.actor}
	}
	for name, c := range map[string]struct {
		args []any
		want string
	}{
		"a transfer out without its transfer":   {change("transfer_out", 100_000, 90_000, nil, f.created), "order_budget_change_transfer"},
		"a transfer in without the other order": {change("transfer_in", 100_000, 110_000, transfer, nil), "order_budget_change_transfer"},
		"a supplement naming a transfer":        {change("supplement", 100_000, 110_000, transfer, f.created), "order_budget_change_transfer"},
		"a transfer to the order itself":        {change("transfer_out", 100_000, 90_000, transfer, f.released), "order_budget_change_counterpart_other"},
		"a transfer with an order that is none": {change("transfer_out", 100_000, 90_000, transfer, id()), "order_budget_change_counterpart"},
		"a transfer out that raises the budget": {change("transfer_out", 100_000, 110_000, transfer, f.created), "order_budget_change_direction"},
		"a transfer in that lowers the budget":  {change("transfer_in", 100_000, 90_000, transfer, f.created), "order_budget_change_direction"},
		"an unknown kind (transfer)":            {change("transfer", 100_000, 90_000, transfer, f.created), "order_budget_change_kind"},
	} {
		t.Run(name, func(t *testing.T) {
			failsWith(t, f.try(t, budgetTransferChangeSQL, c.args...), c.want)
		})
	}
	t.Run("a transfer in to a budget never set", func(t *testing.T) {
		failsWith(t, f.try(t, budgetTransferChangeSQL, f.tenant, id(), f.released, 2, "transfer_in", nil, 10_000, nil, transfer, f.created, f.actor),
			"order_budget_change_direction")
	})
	t.Run("both sides of a transfer, of a year's budget, and a second side of one kind", func(t *testing.T) {
		mustApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, step(orderBudgetSQL, f.tenant, f.created, 50_000, f.actor),
				step(budgetYearChangeSQL, f.tenant, id(), f.created, 1, "original", nil, 50_000, nil, f.actor),
				step(budgetTransferChangeSQL, f.tenant, id(), f.released, 2, "transfer_out", 100_000, 90_000, 2026, transfer, f.created, f.actor),
				step(budgetTransferChangeSQL, f.tenant, id(), f.created, 2, "transfer_in", 50_000, 60_000, 2026, transfer, f.released, f.actor))
		})
		failsWith(t, f.try(t, budgetTransferChangeSQL, f.tenant, id(), f.released, 3, "transfer_out", 90_000, 80_000, nil, transfer, f.created, f.actor),
			"order_budget_change_transfer_once")
	})
}

// TestOrderBudgetTransfersDownRefused (migration 000543): the down
// refuses, rather than drops, transfers the previous version cannot hold
// (06 §6.4).
func TestOrderBudgetTransfersDownRefused(t *testing.T) {
	need(t)
	down := migrationNamed(t, "000543_order_budget_transfers").Down
	f := newOrders(t)
	transfer := id()
	downRefused(t, down, f.tenant, []stmt{step(orderBudgetSQL, f.tenant, f.released, 100_000, f.actor),
		step(budgetYearChangeSQL, f.tenant, id(), f.released, 1, "original", nil, 100_000, nil, f.actor),
		step(budgetTransferChangeSQL, f.tenant, id(), f.released, 2, "transfer_out", 100_000, 90_000, nil, transfer, f.created, f.actor)},
		"budget transfers between internal orders exist")
}
