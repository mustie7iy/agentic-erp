package controlling

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Contribution margin by profitability segment (ADR-0075 As built V157):
// a company's revenue, cost of sales and contribution margin per
// profitability segment over a range of periods, from the leading
// ledger's lines on the accounts the margin report reads, by the segment
// each line was posted with (V158). The ledger reads the figures in one
// statement (ledger.AssignmentBalances.SegmentMargin), so the rows, the
// unassigned row and the totals add up at the moment of the read, and the
// totals are the margin report's; customers are named as the
// profitability report names them (Partners).

// smCursor is where a page of the segment margin report starts: after the
// segment with the id, or, with Tail, after the last of them, where only
// the unassigned row is left.
type smCursor struct {
	ID   uuid.UUID `json:"i,omitzero"`
	Tail bool      `json:"t,omitempty"`
}

// smQuery is a page's request, resolved.
type smQuery struct {
	marginBasis
	margin ledger.SegmentMarginQuery
	scope  string
	tail   bool
}

// GetSegmentMarginReport implements GET /v1/segment-margin-report.
func (e *Endpoints) GetSegmentMarginReport(ctx context.Context, params gen.GetSegmentMarginReportParams) (gen.GetSegmentMarginReportRes, error) {
	q, err := e.segmentMarginQuery(ctx, params)
	if err != nil {
		return nil, err
	}
	m, err := e.Ledger.SegmentMargin(ctx, q.margin)
	if err != nil {
		return nil, fmt.Errorf("controlling: segment margin of %s: %w", q.le.ID, err)
	}
	rows, after, toTail := marginPage(m.Rows, q.size, q.tail, m.Unassigned)
	names, err := e.segmentCustomers(ctx, rows)
	if err != nil {
		return nil, err
	}
	orgs, err := e.segmentOrgs(ctx, rows)
	if err != nil {
		return nil, err
	}
	out := &gen.SegmentMarginReport{LegalEntityID: q.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(q.from), FiscalPeriodTo: int32(q.to),
		Currency: q.le.LocalCurrency, CostOfSalesNamed: q.named, CostOfSalesAccounts: q.numbers, Totals: q.totals(m.Company)}
	if after != nil || toTail {
		c := smCursor{Tail: toTail}
		if after != nil {
			c = smCursor{ID: after.ID}
		}
		tok, _ := e.Pages.Encode(q.scope, c) // a uuid and a flag always encode
		out.NextPageToken.SetTo(tok)
	}
	out.Items = make([]gen.SegmentMarginRow, 0, len(rows)+1)
	for _, r := range rows {
		item := q.segmentRow(r.MarginAmounts)
		item.ProfitabilitySegmentID.SetTo(r.ID)
		item.ItemKey, item.Region, item.ProductGroup = apitypes.OptString(r.ItemKey), apitypes.OptString(r.Region), apitypes.OptString(r.ProductGroup)
		if r.SalesOrganizationID != nil {
			item.SalesOrganizationID.SetTo(*r.SalesOrganizationID)
			if u, ok := orgs[*r.SalesOrganizationID]; ok {
				item.SalesOrganizationCode.SetTo(u.Code)
			}
		}
		if r.CustomerID != nil {
			n := names[*r.CustomerID]
			item.CustomerID.SetTo(*r.CustomerID)
			item.CustomerNumber.SetTo(n.Number)
			item.CustomerName.SetTo(n.Name)
		}
		out.Items = append(out.Items, item)
	}
	if !out.NextPageToken.Set && !zeroMargin(m.Unassigned) {
		item := q.segmentRow(m.Unassigned)
		item.Unassigned = true
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// segmentRow is a row's amounts.
func (q smQuery) segmentRow(a ledger.MarginAmounts) gen.SegmentMarginRow {
	return gen.SegmentMarginRow{Revenue: q.amount(a.Revenue), CostOfSales: q.amount(a.CostOfSales), Margin: q.amount(a.Margin)}
}

// segmentCustomers names the page's customers, once each.
func (e *Endpoints) segmentCustomers(ctx context.Context, rows []ledger.SegmentRow) (map[uuid.UUID]partner.Named, error) {
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, r := range rows {
		if r.CustomerID != nil && !seen[*r.CustomerID] {
			seen[*r.CustomerID] = true
			ids = append(ids, *r.CustomerID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	names, err := e.Partners.Names(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("controlling: customers of the segment margin: %w", err)
	}
	return names, nil
}

// segmentOrgs reads the page's sales organizations, once each, to name
// them by code.
func (e *Endpoints) segmentOrgs(ctx context.Context, rows []ledger.SegmentRow) (map[uuid.UUID]tenancy.Unit, error) {
	var ids []uuid.UUID
	for _, r := range rows {
		if r.SalesOrganizationID != nil && !slices.Contains(ids, *r.SalesOrganizationID) {
			ids = append(ids, *r.SalesOrganizationID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	units, err := e.LegalEntities.OrgUnits(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("controlling: sales organizations of the segment margin: %w", err)
	}
	return units, nil
}

// segmentMarginQuery resolves the request: the selection, the page's
// token and the company, as marginQuery does.
func (e *Endpoints) segmentMarginQuery(ctx context.Context, params gen.GetSegmentMarginReportParams) (smQuery, error) {
	b, err := marginSelection(params.PageSize, params.FiscalPeriodFrom, params.FiscalPeriodTo)
	if err != nil {
		return smQuery{}, err
	}
	q := smQuery{marginBasis: b, scope: fmt.Sprintf("getSegmentMarginReport|%s|%d|%d|%d|%v|%v", params.LegalEntityID, params.FiscalYear, b.from, b.to,
		params.CustomerID, params.ItemKey),
		margin: ledger.SegmentMarginQuery{LegalEntityID: params.LegalEntityID, FiscalYear: int16(params.FiscalYear), PeriodFrom: b.from, PeriodTo: b.to,
			Limit: b.size + 1}}
	if c, ok := params.CustomerID.Get(); ok {
		q.margin.CustomerID = &c
	}
	if k, ok := params.ItemKey.Get(); ok {
		q.margin.ItemKey = &k
	}
	if params.PageToken.Set {
		var c smCursor
		if err := e.Pages.Decode(q.scope, params.PageToken.Value, &c); err != nil {
			return smQuery{}, err
		}
		if q.tail = c.Tail; c.Tail {
			q.margin.Limit = 0
		} else {
			q.margin.After = &c.ID
		}
	}
	if err := e.marginCompany(ctx, &q.marginBasis, params.LegalEntityID); err != nil {
		return smQuery{}, err
	}
	q.margin.CostOfSales = q.numbers
	return q, nil
}
