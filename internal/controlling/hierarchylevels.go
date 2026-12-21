package controlling

import (
	"context"
	"fmt"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// The margin levels by hierarchy node (ADR-0075 As built V164): the
// account groups and margin levels of the margin level report
// (marginlevels.go) per node of a profit center hierarchy, each node the
// profit centers placed at it and below it, added up by the ledger in one
// statement (ledger.AssignmentBalances.NodeGroupBalances) with the
// company's figures and what the node asked for does not hold. A node's
// figures hold its children's, so the rows do not add up; the node asked
// for and outside_node do.

// hmCursor is where a page of the margin levels by node starts: after the
// node with this path from the root (ledger.NodeStep), so a page starts
// where the last ended even when the tree changed between them.
type hmCursor struct {
	Path []ledger.NodeStep `json:"p"`
}

// GetHierarchyMarginLevelReport implements GET /v1/hierarchy-margin-level-report.
func (e *Endpoints) GetHierarchyMarginLevelReport(ctx context.Context, params gen.GetHierarchyMarginLevelReportParams) (gen.GetHierarchyMarginLevelReportRes, error) {
	b, err := marginSelection(params.PageSize, params.FiscalPeriodFrom, params.FiscalPeriodTo)
	if err != nil {
		return nil, err
	}
	scope := fmt.Sprintf("getHierarchyMarginLevelReport|%s|%d|%d|%d|%s|%v", params.LegalEntityID, params.FiscalYear, b.from, b.to,
		params.HierarchyID, params.HierarchyNodeID)
	q := ledger.NodeGroupsQuery{HierarchyID: params.HierarchyID, Limit: b.size + 1}
	if n, ok := params.HierarchyNodeID.Get(); ok {
		q.NodeID = &n
	}
	if params.PageToken.Set {
		var c hmCursor
		if err := e.Pages.Decode(scope, params.PageToken.Value, &c); err != nil {
			return nil, err
		}
		q.After = c.Path
	}
	if err := e.marginCompany(ctx, &b, params.LegalEntityID); err != nil {
		return nil, err
	}
	q.GroupsQuery = b.groupsQuery(params.FiscalYear)
	m, err := e.Ledger.NodeGroupBalances(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("controlling: margin levels by node of %s: %w", b.le.ID, err)
	}
	out := &gen.HierarchyMarginLevelReport{LegalEntityID: b.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(b.from),
		FiscalPeriodTo: int32(b.to), Currency: b.le.LocalCurrency, HierarchyID: m.ID, HierarchyCode: m.Code, HierarchyName: m.Name,
		HierarchyNodeID: m.Top, LevelsNamed: len(b.groups) > 0, Lines: b.levelLines(m.Whole), NotGrouped: b.amount(m.Whole.NotGrouped),
		PeriodResult: b.amount(m.Whole.Result), OutsideNode: b.levelFigures(m.Rest)}
	rows := m.Rows
	if len(rows) > b.size {
		rows = rows[:b.size]
		tok, _ := e.Pages.Encode(scope, hmCursor{Path: rows[b.size-1].Path}) // positions and codes always encode
		out.NextPageToken.SetTo(tok)
	}
	out.Items = make([]gen.HierarchyMarginLevelRow, len(rows))
	for i, r := range rows {
		f := b.levelFigures(r.Groups)
		out.Items[i] = gen.HierarchyMarginLevelRow{HierarchyNodeID: r.ID, Code: r.Code, Name: r.Name, Level: int32(r.Level), Lines: f.Lines,
			NotGrouped: f.NotGrouped, PeriodResult: f.PeriodResult}
		if r.ParentID != nil {
			out.Items[i].ParentNodeID.SetTo(*r.ParentID)
		}
	}
	return out, nil
}
