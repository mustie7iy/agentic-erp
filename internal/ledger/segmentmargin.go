package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The segment margin's figures (ADR-0075 As built V157): a company's
// revenue, cost of sales and contribution margin by profitability segment
// on the accounts the margin report reads (marginAccounts), from the
// segments its journal lines carry (V158). The company's totals are read
// from period_balance as the margin report's are, the segments' from
// profitability_segment_balance, each with the lines of entries the
// projector has not reached yet, in one statement, so the totals, the
// segments' rows and what no segment carries are of one database state
// and add up.

// SegmentRow is a profitability segment's revenue, cost of sales and
// contribution margin, with its characteristics.
type SegmentRow struct {
	ProfitabilitySegment
	MarginAmounts
}

// SegmentMarginQuery asks for the segment margin of a legal entity in a
// range of periods of a fiscal year, with the cost of sales on the
// accounts with the numbers given: the segments' rows after the segment
// After (nil: from the first), at most Limit; with CustomerID or ItemKey,
// only the segments of that customer or item key.
type SegmentMarginQuery struct {
	LegalEntityID        uuid.UUID
	FiscalYear           int16
	PeriodFrom, PeriodTo int16
	CostOfSales          []string
	CustomerID           *uuid.UUID
	ItemKey              *string
	After                *uuid.UUID
	Limit                int
}

// SegmentMargin is a page of the segments' rows with the selection's
// totals and what the lines without a segment add to them, whatever the
// page: the company's totals (Company less every segment's row) when no
// segment is selected by its characteristics, otherwise the selected
// segments' sum, with nothing unassigned.
type SegmentMargin struct {
	Rows                []SegmentRow
	Company, Unassigned MarginAmounts
}

// segmentBalances are the company's balances by segment and account,
// credit positive, in periods $4 to $5 of $3 fiscal year in $2 ledger:
// projected, and still queued, as marginCompany reads the company's.
const segmentBalances = `SELECT b.profitability_segment_id AS segment_id, b.account_id, b.credit_lc - b.debit_lc AS net
	FROM ledger.profitability_segment_balance b
	WHERE b.legal_entity_id = $1 AND b.ledger_id = $2 AND b.fiscal_year = $3 AND b.fiscal_period BETWEEN $4 AND $5
	UNION ALL
	SELECT l.profitability_segment_id, l.account_id, -l.amount_lc FROM ledger.balance_projection q
	JOIN ledger.journal_entry e ON e.tenant_id = q.tenant_id AND e.fiscal_year = q.fiscal_year AND e.id = q.journal_entry_id
	JOIN ledger.journal_line l ON l.tenant_id = q.tenant_id AND l.fiscal_year = q.fiscal_year AND l.journal_entry_id = q.journal_entry_id
	WHERE q.projected_at IS NULL AND q.fiscal_year = $3 AND e.legal_entity_id = $1 AND e.ledger_id = $2 AND l.fiscal_period BETWEEN $4 AND $5
		AND l.profitability_segment_id IS NOT NULL`

// SegmentMargin reads the leading ledger's segment margin figures
// (ADR-0075 As built V157): a segment with neither revenue nor cost of
// sales in the periods has no row, rows come by the segment's id (a
// version 7 uuid, so about the order segments were first posted in), and
// a tenant without a leading ledger has none. It is planned per call
// (pagination.PlanPerCall), as Margin is.
func (AssignmentBalances) SegmentMargin(ctx context.Context, q SegmentMarginQuery) (SegmentMargin, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return SegmentMargin{}, err
	}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return SegmentMargin{}, err
	}
	// $1-$5 are the company, ledger, year and periods; $6 the cost of
	// sales accounts, $7 the segment the page starts after, $8 its size,
	// $9 and $10 the customer and item key selected.
	rows, _ := tx.Query(ctx, `WITH acc AS MATERIALIZED (`+marginAccounts("$6")+`),
		segments AS (SELECT u.segment_id, `+marginSums+` FROM (`+segmentBalances+`) u JOIN acc ON acc.id = u.account_id
			JOIN ledger.profitability_segment ps ON ps.id = u.segment_id
			WHERE ($9::uuid IS NULL OR ps.customer_id = $9) AND ($10::text IS NULL OR ps.item_key = $10) GROUP BY 1),
		assigned AS (SELECT coalesce(sum(revenue), 0)::bigint AS revenue, coalesce(sum(cost), 0)::bigint AS cost FROM segments),
		whole AS (SELECT `+marginSums+` FROM (`+marginCompany+`) u JOIN acc ON acc.id = u.account_id WHERE $9::uuid IS NULL AND $10::text IS NULL),
		company AS (SELECT CASE WHEN $9::uuid IS NULL AND $10::text IS NULL THEN w.revenue ELSE a.revenue END AS revenue,
			CASE WHEN $9::uuid IS NULL AND $10::text IS NULL THEN w.cost ELSE a.cost END AS cost FROM whole w, assigned a),
		amounts AS (
			SELECT 0 AS kind, NULL::uuid AS id, c.revenue, c.cost FROM company c
			UNION ALL
			SELECT 1, NULL, c.revenue - a.revenue, c.cost - a.cost FROM company c, assigned a
			UNION ALL
			(SELECT 2, s.segment_id, s.revenue, s.cost FROM segments s
				WHERE (s.revenue <> 0 OR s.cost <> 0) AND ($7::uuid IS NULL OR s.segment_id > $7) ORDER BY s.segment_id LIMIT $8))
		SELECT m.kind, m.id, ps.customer_id, ps.item_key, ps.region, ps.sales_organization_id, ps.product_group, m.revenue, m.cost, m.revenue - m.cost
		FROM amounts m LEFT JOIN ledger.profitability_segment ps ON ps.id = m.id
		ORDER BY m.kind, m.id`, pagination.PlanPerCall,
		q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, q.CostOfSales, q.After, q.Limit, q.CustomerID, q.ItemKey)
	out := SegmentMargin{Rows: []SegmentRow{}}
	var kind int
	var id *uuid.UUID
	var r SegmentRow
	_, err = pgx.ForEachRow(rows, []any{&kind, &id, &r.CustomerID, &r.ItemKey, &r.Region, &r.SalesOrganizationID, &r.ProductGroup, &r.Revenue,
		&r.CostOfSales, &r.Margin}, func() error {
		switch kind {
		case 0:
			out.Company = r.MarginAmounts
		case 1:
			out.Unassigned = r.MarginAmounts
		default:
			r.ID = *id
			out.Rows = append(out.Rows, r)
			// The next row scans into fresh values: the row appended
			// keeps the ones it points at.
			r.Characteristics = Characteristics{}
		}
		return nil
	})
	return out, errs.Wrapf(err, "ledger: segment margin of %s in %d", q.LegalEntityID, q.FiscalYear)
}
