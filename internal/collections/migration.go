package collections

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// Migration takes customers' dunning blocks over from a former system for
// the integration context's migration runs (A008; ADR-0063 As built A008,
// ADR-0065 As built A008). SAP's dunning block (KNB5-MANSP) holds until it
// is removed and has no end date, which a block on the platform has: it is
// placed to LastKeyDate, the latest key date a run may name, so it holds
// for every run until a person releases it, as SAP's holds until a person
// removes it.
type Migration struct{ Endpoints *Endpoints }

// TakeOver blocks the customer from dunning in the company with the
// reason, as PlaceBlock places a block (its checks, its audit record),
// up to LastKeyDate.
func (m Migration) TakeOver(ctx context.Context, legalEntity, customer uuid.UUID, reason string) (uuid.UUID, error) {
	b, err := m.Endpoints.PlaceBlock(ctx, BlockInput{LegalEntityID: legalEntity, CustomerID: customer, Reason: reason, ValidTo: LastKeyDate})
	if err != nil {
		return uuid.Nil, err
	}
	return b.ID, nil
}

// Blocks are the reasons of the customers' unreleased blocks of the whole
// customer in the company that end on LastKeyDate, the blocks a migration
// run places, by customer, for its reconciliation; of several, the one
// placed last. Company access is the caller's to check.
func (Migration) Blocks(ctx context.Context, legalEntity uuid.UUID, customers []uuid.UUID) (map[uuid.UUID]string, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT customer_id, reason FROM collections.dunning_block WHERE legal_entity_id = $1 AND customer_id = ANY($2)
		AND journal_entry_id IS NULL AND released_at IS NULL AND valid_to = $3 ORDER BY created_at, id`, legalEntity, customers, LastKeyDate)
	out := map[uuid.UUID]string{}
	var customer uuid.UUID
	var reason string
	if _, err := pgx.ForEachRow(rows, []any{&customer, &reason}, func() error { out[customer] = reason; return nil }); err != nil {
		return nil, fmt.Errorf("collections: read the dunning blocks of %d customers in legal entity %s: %w", len(customers), legalEntity, err)
	}
	return out, nil
}
