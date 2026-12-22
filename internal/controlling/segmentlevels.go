package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// The margin levels by profitability segment (ADR-0075 As built V164): the
// account groups and margin levels of the margin level report
// (marginlevels.go) per profitability segment, added up by the ledger in
// one statement (ledger.AssignmentBalances.SegmentGroupBalances) with the
// selection's figures and what no segment carries, so the rows of every
// page add up to the selection over the pages. Segments are selected,
// paged and named as the segment margin report's (segmentmargin.go).

// GetSegmentMarginLevelReport implements GET /v1/segment-margin-level-report.
func (e *Endpoints) GetSegmentMarginLevelReport(ctx context.Context, params gen.GetSegmentMarginLevelReportParams) (gen.GetSegmentMarginLevelReportRes, error) {
	s, err := e.segmentSelect(ctx, segmentParams{operation: "getSegmentMarginLevelReport", legalEntity: params.LegalEntityID, year: params.FiscalYear,
		from: params.FiscalPeriodFrom, to: params.FiscalPeriodTo, size: params.PageSize, customer: params.CustomerID, itemKey: params.ItemKey,
		pageToken: params.PageToken})
	if err != nil {
		return nil, err
	}
	m, err := e.Ledger.SegmentGroupBalances(ctx, ledger.SegmentGroupsQuery{GroupsQuery: s.groupsQuery(params.FiscalYear), CustomerID: s.customer,
		ItemKey: s.itemKey, After: s.after, Limit: s.limit()})
	if err != nil {
		return nil, fmt.Errorf("controlling: margin levels by segment of %s: %w", s.le.ID, err)
	}
	rows, after, toTail := marginPage(m.Rows, s.size, s.tail, !m.Rest.IsZero())
	segments := make([]ledger.ProfitabilitySegment, len(rows))
	for i, r := range rows {
		segments[i] = r.ProfitabilitySegment
	}
	names, err := e.segmentNames(ctx, segments)
	if err != nil {
		return nil, err
	}
	out := &gen.SegmentMarginLevelReport{LegalEntityID: s.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(s.from),
		FiscalPeriodTo: int32(s.to), Currency: s.le.LocalCurrency, LevelsNamed: len(s.groups) > 0, Lines: s.levelLines(m.Whole),
		NotGrouped: s.amount(m.Whole.NotGrouped), PeriodResult: s.amount(m.Whole.Result)}
	var last *uuid.UUID
	if after != nil {
		last = &after.ID
	}
	if tok, ok := e.segmentToken(s, last, toTail); ok {
		out.NextPageToken.SetTo(tok)
	}
	out.Items = make([]gen.SegmentMarginLevelRow, 0, len(rows)+1)
	for _, r := range rows {
		item := s.segmentLevelRow(r.Groups)
		names.set(&item, r.ProfitabilitySegment)
		out.Items = append(out.Items, item)
	}
	if !out.NextPageToken.Set && !m.Rest.IsZero() {
		item := s.segmentLevelRow(m.Rest)
		item.Unassigned = true
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// segmentLevelRow is a row's figures.
func (s segmentSelection) segmentLevelRow(g ledger.Groups) gen.SegmentMarginLevelRow {
	f := s.levelFigures(g)
	return gen.SegmentMarginLevelRow{Lines: f.Lines, NotGrouped: f.NotGrouped, PeriodResult: f.PeriodResult}
}
