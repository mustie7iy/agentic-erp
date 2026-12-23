package collections

import (
	"context"
	"fmt"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// WrittenOffItems implements receivables.LossHistory (V020; ADR-0063 As
// built V020): what the company's dispute cases resolved by a write-off
// (T86d) and posted after the first date, up to and including the second,
// wrote off of each customer item, in the company's currency as the item
// was booked (accepted_amount_lc). A resolved case and its items are fixed
// and its write-off is never reversed (requireOwnEntry), so no lock is
// taken.
func (WriteOffs) WrittenOffItems(ctx context.Context, legalEntity uuid.UUID, after, until time.Time) (map[ledger.ItemRef]money.Minor, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, `SELECT i.fiscal_year, i.journal_entry_id, i.line_no, sum(i.accepted_amount_lc)::bigint
		FROM collections.dispute_case c JOIN collections.dispute_case_item i ON i.tenant_id = c.tenant_id AND i.dispute_case_id = c.id
		WHERE c.legal_entity_id = $1 AND c.resolution = 'write_off' AND c.posting_date > $2 AND c.posting_date <= $3 AND i.accepted_amount > 0
		GROUP BY i.fiscal_year, i.journal_entry_id, i.line_no`, legalEntity, after, until)
	out := map[ledger.ItemRef]money.Minor{}
	var ref ledger.ItemRef
	var amount money.Minor
	if _, err := pgx.ForEachRow(rows, []any{&ref.FiscalYear, &ref.EntryID, &ref.LineNo, &amount}, func() error {
		out[ref] = amount
		return nil
	}); err != nil {
		return nil, fmt.Errorf("collections: write-offs of company %s from %s to %s: %w", legalEntity, after.Format(time.DateOnly),
			until.Format(time.DateOnly), err)
	}
	return out, nil
}
