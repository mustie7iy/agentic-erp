package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

// The margin levels by profitability segment (ADR-0075 As built V164): a
// company's account groups added up per segment its journal lines carry
// (V158), from profitability_segment_balance and the lines still queued
// (segmentBalances), with the company's figures from period_balance
// (marginCompany) and what no segment carries, in one statement, so the
// rows, the rest and the whole are of one database state and add up.

// SegmentGroupsQuery asks for the account groups of a legal entity's
// profitability segments in a range of periods of a fiscal year: the
// segments after the segment After (nil: from the first), at most Limit;
// with CustomerID or ItemKey, only the segments of that customer or item
// key.
type SegmentGroupsQuery struct {
	GroupsQuery
	CustomerID *uuid.UUID
	ItemKey    *string
	After      *uuid.UUID
	Limit      int
}

// SegmentGroupRow is a profitability segment's groups, with its
// characteristics.
type SegmentGroupRow struct {
	ProfitabilitySegment
	Groups
}

// SegmentGroups are a page of the segments' rows with the selection's
// whole figures and what the lines without a segment add to them,
// whatever the page: the company's figures (Whole less every segment's)
// when no segment is selected by its characteristics, otherwise the
// selected segments' sum, with nothing left over.
type SegmentGroups struct {
	Rows        []SegmentGroupRow
	Whole, Rest Groups
}

// SegmentGroupBalances reads the leading ledger's account groups by
// profitability segment: a segment whose income statement accounts all
// net to zero in the periods has no row, rows come by the segment's id, as
// the segment margin report's (SegmentMargin), and a tenant without a
// leading ledger has none. It is planned per call
// (pagination.PlanPerCall), as SegmentMargin is.
func (AssignmentBalances) SegmentGroupBalances(ctx context.Context, q SegmentGroupsQuery) (SegmentGroups, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return SegmentGroups{}, err
	}
	none := figures{groups: len(q.Groups)}
	out := SegmentGroups{Rows: []SegmentGroupRow{}, Whole: none.of(setWhole, uuid.Nil), Rest: none.of(setRest, uuid.Nil)}
	leading, ok, err := ledgerOrLeading(ctx, tx, nil)
	if err != nil || !ok {
		return out, err
	}
	numbers, group, revenue := groupArgs(q.Groups)
	// $1-$5 are the company, ledger, year and periods (segmentBalances,
	// marginCompany); $6-$8 groupFigures'; $9 and $10 the customer and
	// item key selected; $11 the segment the page starts after, $12 its
	// size.
	rows, _ := tx.Query(ctx, `WITH seg AS MATERIALIZED (SELECT u.segment_id AS key, a.number, sum(u.net) AS net FROM (`+segmentBalances+`) u
			JOIN ledger.gl_account a ON a.id = u.account_id JOIN ledger.profitability_segment ps ON ps.id = u.segment_id
			WHERE `+incomeAccount+` AND ($9::uuid IS NULL OR ps.customer_id = $9) AND ($10::text IS NULL OR ps.item_key = $10) GROUP BY 1, 2),
		page AS (SELECT key FROM seg WHERE $11::uuid IS NULL OR key > $11 GROUP BY key HAVING bool_or(net <> 0) ORDER BY key LIMIT $12),
		inside AS (SELECT number, sum(net) AS net FROM seg GROUP BY number),
		whole AS (SELECT a.number, sum(u.net) AS net FROM (`+marginCompany+`) u JOIN ledger.gl_account a ON a.id = u.account_id
				WHERE `+incomeAccount+` AND $9::uuid IS NULL AND $10::text IS NULL GROUP BY a.number
			UNION ALL
			SELECT number, net FROM inside WHERE $9::uuid IS NOT NULL OR $10::text IS NOT NULL),
		sets AS (SELECT `+sqlWhole+` AS kind, `+noKey+` AS key, number, net FROM whole
			UNION ALL
			`+restSet(`SELECT number, net FROM whole`, `SELECT number, net FROM inside`)+`
			UNION ALL
			SELECT `+sqlRow+`, s.key, s.number, s.net FROM seg s JOIN page p ON p.key = s.key),
		keys AS (`+rowKeys(`SELECT key FROM page`)+`),
		`+groupFigures("$6", "$7", "$8"), pagination.PlanPerCall,
		q.LegalEntityID, leading, q.FiscalYear, q.PeriodFrom, q.PeriodTo, numbers, group, revenue, q.CustomerID, q.ItemKey, q.After, q.Limit)
	f, err := scanFigures(rows, len(q.Groups))
	if err != nil {
		return SegmentGroups{}, errs.Wrapf(err, "ledger: account groups by segment of %s in %d", q.LegalEntityID, q.FiscalYear)
	}
	out.Whole, out.Rest = f.of(setWhole, uuid.Nil), f.of(setRest, uuid.Nil)
	var ids []uuid.UUID
	for k := range f.sets {
		if k.kind == setRow {
			ids = append(ids, k.key)
		}
	}
	segments, err := segmentsByID(ctx, tx, ids)
	if err != nil {
		return SegmentGroups{}, err
	}
	for _, s := range segments {
		out.Rows = append(out.Rows, SegmentGroupRow{ProfitabilitySegment: s, Groups: f.of(setRow, s.ID)})
	}
	return out, nil
}

// segmentsByID reads segments with their characteristics, in the order of
// their id. A segment never changes (V158), so a second statement reads
// what the first added up.
func segmentsByID(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]ProfitabilitySegment, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, _ := tx.Query(ctx, `SELECT id, customer_id, item_key, region, sales_organization_id, product_group FROM ledger.profitability_segment
		WHERE id = ANY($1) ORDER BY id`, ids)
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ProfitabilitySegment, error) {
		var s ProfitabilitySegment
		return s, r.Scan(&s.ID, &s.CustomerID, &s.ItemKey, &s.Region, &s.SalesOrganizationID, &s.ProductGroup)
	})
	return out, errs.Wrapf(err, "ledger: profitability segments of the account groups")
}
