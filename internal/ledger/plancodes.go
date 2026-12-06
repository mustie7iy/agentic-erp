package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// PlanCodes are the ids of the accounts, cost centers and profit centers a
// plan file names by number and code (ADR-0050 §8 As built V175), keyed by
// them; a number or code with no entry names none.
type PlanCodes struct {
	Accounts, CostCenters, ProfitCenters map[string]uuid.UUID
}

// PlanCodes reads the ids of the company's accounts by number (set up in
// it), its cost centers by code and the tenant's profit centers by code,
// neither rejected (a code is once among them: cost_center_code_once,
// profit_center_code_once). Whether each may be planned on is
// PlanObjects's to say.
func (AssignmentBalances) PlanCodes(ctx context.Context, le uuid.UUID, accounts, costCenters, profitCenters []string) (PlanCodes, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return PlanCodes{}, err
	}
	out := PlanCodes{Accounts: map[string]uuid.UUID{}, CostCenters: map[string]uuid.UUID{}, ProfitCenters: map[string]uuid.UUID{}}
	rows, _ := tx.Query(ctx, `SELECT 'a', number, id FROM (`+companyAccountsByNumber+`) a
		UNION ALL SELECT 'c', code, id FROM ledger.cost_center WHERE legal_entity_id = $1 AND code = ANY($3) AND status <> 'rejected'
		UNION ALL SELECT 'p', code, id FROM ledger.profit_center WHERE code = ANY($4) AND status <> 'rejected'`,
		le, accounts, costCenters, profitCenters)
	kinds := map[string]map[string]uuid.UUID{"a": out.Accounts, "c": out.CostCenters, "p": out.ProfitCenters}
	var kind, code string
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&kind, &code, &id}, func() error { kinds[kind][code] = id; return nil })
	return out, errs.Wrapf(err, "ledger: the plan's accounts and centers of %s by code", le)
}
