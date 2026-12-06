package controlling

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Plans is controlling's published port for a financial close's plan
// basis (ADR-0058 §2, §9, T64h): a plan category by its code, and its plan
// of a company's period per account, each run in the request's
// transaction under row-level security.
type Plans struct{}

// PlanCategory is a plan category as a close names it.
type PlanCategory struct {
	ID         uuid.UUID
	Code, Name string
}

// Category returns the tenant's plan category with the code, ok false
// when there is none.
func (Plans) Category(ctx context.Context, code string) (PlanCategory, bool, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return PlanCategory{}, false, err
	}
	c := PlanCategory{Code: code}
	err = tx.QueryRow(ctx, `SELECT id, name FROM controlling.plan_category WHERE code = $1`, code).Scan(&c.ID, &c.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlanCategory{}, false, nil
	}
	if err != nil {
		return PlanCategory{}, false, fmt.Errorf("controlling: plan category %s: %w", code, err)
	}
	return c, true, nil
}

// Amounts returns the category's current plan of the legal entity's
// fiscal year and period per account, in local currency, debit positive:
// the sum of one kind of its lines, as centers (the configuration's
// plan_centers) names it: those on cost centers, on profit centers, or
// without a center (config.PlanCentersAccount, V169). One kind only, since
// a category may plan an amount in more than one and it would count twice
// (ADR-0058 §9). A legal entity the caller may not act in has none.
func (Plans) Amounts(ctx context.Context, legalEntity, category uuid.UUID, fiscalYear, period int16, centers string) (map[uuid.UUID]money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]money.Minor{}
	if !access.Allows(legalEntity) {
		return out, nil
	}
	rows, _ := tx.Query(ctx, `SELECT account_id, sum(amount)::bigint FROM controlling.plan_line
		WHERE category_id = $1 AND legal_entity_id = $2 AND fiscal_year = $3 AND fiscal_period = $4 AND `+linesOfKind(centers)+`
			AND replaced_by_batch_id IS NULL
		GROUP BY account_id`, category, legalEntity, fiscalYear, period)
	var account uuid.UUID
	var amount money.Minor
	if _, err := pgx.ForEachRow(rows, []any{&account, &amount}, func() error { out[account] = amount; return nil }); err != nil {
		return nil, errs.Wrapf(err, "controlling: plan %s of %s in %d/%d", category, legalEntity, fiscalYear, period)
	}
	return out, nil
}

// linesOfKind is the condition selecting a kind of plan line, as the
// configuration's plan_centers names it: on a cost center (cost, also any
// value the configuration does not admit, which its validation refuses),
// on a profit center, or on no center. A line names one center at most
// (plan_line_at_most_one_center), so the kinds never share a line.
func linesOfKind(centers string) string {
	switch centers {
	case config.PlanCentersProfit:
		return "profit_center_id IS NOT NULL"
	case config.PlanCentersAccount:
		return "cost_center_id IS NULL AND profit_center_id IS NULL"
	}
	return "cost_center_id IS NOT NULL"
}
