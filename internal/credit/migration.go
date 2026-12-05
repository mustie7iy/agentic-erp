package credit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Migration takes customers' credit limits over from a former system for
// the integration context's migration runs (A008; ADR-0063 As built
// A008, ADR-0066 As built A008). The run itself is the governed act (a
// reconciled load started by a person with integration.migration.run, as
// partner.Migration applies the partners it creates), so the limit's
// create change is applied at once instead of waiting for its approval:
// a pending limit counts as none (product owner 2026-11-19), and the
// customers SAP checks would go unchecked from cutover until each is
// approved. Agents never start a migration run (integrationagent).
type Migration struct{ Endpoints *Endpoints }

// TakeOver sets the customer's limit in the company as setLimit checks
// one (insertLimit: a customer set up there, the company's currency, an
// amount of zero or more), with no validity and the next review date
// given, and applies its create change at once (Apply): active, audited
// and published as CreditLimitChanged, the change naming no approval
// request. A second limit of the customer in the company is refused, 409
// credit.limit_exists.
func (m Migration) TakeOver(ctx context.Context, legalEntity, customer uuid.UUID, amount, currency string, nextReview *time.Time) (uuid.UUID, error) {
	set, err := m.Endpoints.insertLimit(ctx, LimitInput{LegalEntityID: legalEntity, CustomerID: customer, Amount: amount, Currency: currency,
		NextReview: nextReview})
	if err != nil {
		return uuid.Nil, err
	}
	c, err := insertChange(ctx, set.tx, set.p, set.limit, set.limit.terms())
	if err != nil {
		return uuid.Nil, err
	}
	// Recorded before the change is applied, so the limit's audit trail
	// reads created, requested, applied. The records go to the unit of
	// work's buffer, which insertLimit already found, so they fail only as
	// a programming error would; Apply runs either way and the error is
	// returned with the limit.
	recorded := errors.Join(recordCreate(ctx, set.limit), recordChange(ctx, c, set.limit, "credit.credit_limit_change.request"))
	if _, err := m.Endpoints.Apply(ctx, c.ID); err != nil {
		return uuid.Nil, err
	}
	return set.limit.ID, recorded
}

// Limits are the limits of the customers in the company, by customer,
// whatever their status, for a migration run's reconciliation and its
// load, which takes over no limit beside one the customer has. Company
// access is the caller's to check.
func (Migration) Limits(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]Limit, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, limitSelect+` WHERE l.legal_entity_id = $1 AND l.customer_id = ANY($2)`, legalEntity, customers)
	limits, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Limit, error) { return scanLimit(r) })
	if err != nil {
		return nil, fmt.Errorf("credit: read the credit limits of %d customers in legal entity %s: %w", len(customers), legalEntity, err)
	}
	out := make(map[uuid.UUID]Limit, len(limits))
	for _, l := range limits {
		out[l.CustomerID] = l
	}
	return out, nil
}
