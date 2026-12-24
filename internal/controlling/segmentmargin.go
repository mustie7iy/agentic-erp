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
// profitability report names them (Partners). The margin levels by
// segment (V164, segmentlevels.go) select, page and name segments alike.

// smCursor is where a page of the segment margin report starts: after the
// segment with the id, or, with Tail, after the last of them, where only
// the unassigned row is left.
type smCursor struct {
	ID   uuid.UUID `json:"i,omitzero"`
	Tail bool      `json:"t,omitempty"`
}

// segmentSelection is what a report by segment resolves alike: the
// company and periods (marginBasis), the customer and item key selected,
// and where the page starts.
type segmentSelection struct {
	marginBasis
	customer *uuid.UUID
	itemKey  *string
	after    *uuid.UUID
	tail     bool
	scope    string
}

// segmentParams are a report by segment's parameters.
type segmentParams struct {
	operation          string
	legalEntity        uuid.UUID
	year               int32
	from, to, size     gen.OptInt32
	customer           gen.OptUUID
	itemKey, pageToken gen.OptString
}

// GetSegmentMarginReport implements GET /v1/segment-margin-report.
func (e *Endpoints) GetSegmentMarginReport(ctx context.Context, params gen.GetSegmentMarginReportParams) (gen.GetSegmentMarginReportRes, error) {
	s, err := e.segmentSelect(ctx, segmentParams{operation: "getSegmentMarginReport", legalEntity: params.LegalEntityID, year: params.FiscalYear,
		from: params.FiscalPeriodFrom, to: params.FiscalPeriodTo, size: params.PageSize, customer: params.CustomerID, itemKey: params.ItemKey,
		pageToken: params.PageToken})
	if err != nil {
		return nil, err
	}
	q := ledger.SegmentMarginQuery{LegalEntityID: s.le.ID, FiscalYear: int16(params.FiscalYear), PeriodFrom: s.from, PeriodTo: s.to,
		CostOfSales: s.numbers, CustomerID: s.customer, ItemKey: s.itemKey, After: s.after, Limit: s.limit()}
	m, err := e.Ledger.SegmentMargin(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("controlling: segment margin of %s: %w", s.le.ID, err)
	}
	rows, after, toTail := marginPage(m.Rows, s.size, s.tail, !zeroMargin(m.Unassigned))
	segments := make([]ledger.ProfitabilitySegment, len(rows))
	for i, r := range rows {
		segments[i] = r.ProfitabilitySegment
	}
	names, err := e.segmentNames(ctx, segments)
	if err != nil {
		return nil, err
	}
	out := &gen.SegmentMarginReport{LegalEntityID: s.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(s.from), FiscalPeriodTo: int32(s.to),
		Currency: s.le.LocalCurrency, CostOfSalesNamed: s.named, CostOfSalesAccounts: s.numbers, Totals: s.totals(m.Company)}
	var last *uuid.UUID
	if after != nil {
		last = &after.ID
	}
	if tok, ok := e.segmentToken(s, last, toTail); ok {
		out.NextPageToken.SetTo(tok)
	}
	out.Items = make([]gen.SegmentMarginRow, 0, len(rows)+1)
	for _, r := range rows {
		item := s.segmentRow(r.MarginAmounts)
		names.set(&item, r.ProfitabilitySegment)
		out.Items = append(out.Items, item)
	}
	if !out.NextPageToken.Set && !zeroMargin(m.Unassigned) {
		item := s.segmentRow(m.Unassigned)
		item.Unassigned = true
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// segmentRow is a row's amounts.
func (s segmentSelection) segmentRow(a ledger.MarginAmounts) gen.SegmentMarginRow {
	return gen.SegmentMarginRow{Revenue: s.amount(a.Revenue), CostOfSales: s.amount(a.CostOfSales), Margin: s.amount(a.Margin)}
}

// limit is how many segments a page reads: one more than it shows, to know
// whether more follow; none on the tail page, which holds the unassigned
// row alone.
func (s segmentSelection) limit() int {
	if s.tail {
		return 0
	}
	return s.size + 1
}

// segmentToken is the next page's token: after the segment the page ended
// with, or the tail; none on the last page.
func (e *Endpoints) segmentToken(s segmentSelection, after *uuid.UUID, toTail bool) (string, bool) {
	if after == nil && !toTail {
		return "", false
	}
	c := smCursor{Tail: toTail}
	if after != nil {
		c = smCursor{ID: *after}
	}
	tok, _ := e.Pages.Encode(s.scope, c) // a uuid and a flag always encode
	return tok, true
}

// segmentNamer names a report's segment row: the gen types of the rows by
// segment share these setters.
type segmentNamer interface {
	SetProfitabilitySegmentID(gen.OptUUID)
	SetCustomerID(gen.OptUUID)
	SetCustomerNumber(gen.OptString)
	SetCustomerName(gen.OptString)
	SetItemKey(gen.OptString)
	SetRegion(gen.OptString)
	SetProductGroup(gen.OptString)
	SetSalesOrganizationID(gen.OptUUID)
	SetSalesOrganizationCode(gen.OptString)
}

// segmentNaming is a page's customers and sales organizations, read once.
type segmentNaming struct {
	customers map[uuid.UUID]partner.Named
	orgs      map[uuid.UUID]tenancy.Unit
}

// set names the row's segment: its id and characteristics, its customer's
// number and name, and its sales organization's code.
func (n segmentNaming) set(item segmentNamer, s ledger.ProfitabilitySegment) {
	item.SetProfitabilitySegmentID(gen.NewOptUUID(s.ID))
	item.SetItemKey(apitypes.OptString(s.ItemKey))
	item.SetRegion(apitypes.OptString(s.Region))
	item.SetProductGroup(apitypes.OptString(s.ProductGroup))
	if s.SalesOrganizationID != nil {
		item.SetSalesOrganizationID(gen.NewOptUUID(*s.SalesOrganizationID))
		if u, ok := n.orgs[*s.SalesOrganizationID]; ok {
			item.SetSalesOrganizationCode(gen.NewOptString(u.Code))
		}
	}
	if s.CustomerID != nil {
		c := n.customers[*s.CustomerID]
		item.SetCustomerID(gen.NewOptUUID(*s.CustomerID))
		item.SetCustomerNumber(gen.NewOptString(c.Number))
		item.SetCustomerName(gen.NewOptString(c.Name))
	}
}

// segmentNames reads the page's customers and sales organizations, once
// each.
func (e *Endpoints) segmentNames(ctx context.Context, segments []ledger.ProfitabilitySegment) (segmentNaming, error) {
	var customers, orgs []uuid.UUID
	for _, s := range segments {
		if s.CustomerID != nil && !slices.Contains(customers, *s.CustomerID) {
			customers = append(customers, *s.CustomerID)
		}
		if s.SalesOrganizationID != nil && !slices.Contains(orgs, *s.SalesOrganizationID) {
			orgs = append(orgs, *s.SalesOrganizationID)
		}
	}
	var n segmentNaming
	var err error
	if len(customers) > 0 {
		if n.customers, err = e.Partners.Names(ctx, customers); err != nil {
			return segmentNaming{}, fmt.Errorf("controlling: customers of the segments: %w", err)
		}
	}
	if len(orgs) > 0 {
		if n.orgs, err = e.LegalEntities.OrgUnits(ctx, orgs); err != nil {
			return segmentNaming{}, fmt.Errorf("controlling: sales organizations of the segments: %w", err)
		}
	}
	return n, nil
}

// segmentSelect resolves a report by segment's request: the selection, the
// page's token and the company, as marginQuery does.
func (e *Endpoints) segmentSelect(ctx context.Context, p segmentParams) (segmentSelection, error) {
	b, err := marginSelection(p.size, p.from, p.to)
	if err != nil {
		return segmentSelection{}, err
	}
	s := segmentSelection{marginBasis: b, scope: fmt.Sprintf("%s|%s|%d|%d|%d|%v|%v", p.operation, p.legalEntity, p.year, b.from, b.to,
		p.customer, p.itemKey)}
	if c, ok := p.customer.Get(); ok {
		s.customer = &c
	}
	if k, ok := p.itemKey.Get(); ok {
		s.itemKey = &k
	}
	if p.pageToken.Set {
		var c smCursor
		if err := e.Pages.Decode(s.scope, p.pageToken.Value, &c); err != nil {
			return segmentSelection{}, err
		}
		if s.tail = c.Tail; !c.Tail {
			s.after = &c.ID
		}
	}
	if err := e.marginCompany(ctx, &s.marginBasis, p.legalEntity); err != nil {
		return segmentSelection{}, err
	}
	return s, nil
}
