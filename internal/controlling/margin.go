package controlling

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The margin report (ADR-0075, T92b): a company's revenue, cost of sales
// and margin by profit center over a range of periods, from the leading
// ledger's balances. Revenue is the accounts of type revenue; cost of
// sales the accounts the configuration names for the company's chart
// (controlling.margin_report), which a person posts to, since nothing
// posts a cost of goods sold. The ledger reads the figures in one
// statement (ledger.AssignmentBalances.Margin), so the rows, the
// unassigned row and the totals add up at the moment of the read.

// mrCursor is where a page of the margin report starts: after the profit
// center with the code and id, or, with Tail, after the last of them,
// where only the unassigned row is left.
type mrCursor struct {
	Code string    `json:"c,omitempty"`
	ID   uuid.UUID `json:"i,omitzero"`
	Tail bool      `json:"t,omitempty"`
}

// marginBasis is what the margin report and the segment margin report
// resolve alike: the page's size, the periods, the legal entity, its
// currency's exponent and the cost of sales accounts of its chart.
type marginBasis struct {
	le       tenancy.Entity
	exp      int
	numbers  []string               // the cost of sales accounts
	named    bool                   // whether the configuration names any for the chart
	groups   []config.GroupAccounts // the chart's margin levels (V163)
	size     int
	from, to int16
}

// mrQuery is a page's request, resolved.
type mrQuery struct {
	marginBasis
	margin ledger.MarginQuery
	scope  string
	tail   bool
}

// GetMarginReport implements GET /v1/margin-report.
func (e *Endpoints) GetMarginReport(ctx context.Context, params gen.GetMarginReportParams) (gen.GetMarginReportRes, error) {
	q, err := e.marginQuery(ctx, params)
	if err != nil {
		return nil, err
	}
	m, err := e.Ledger.Margin(ctx, q.margin)
	if err != nil {
		return nil, fmt.Errorf("controlling: margin of %s: %w", q.le.ID, err)
	}
	row := func(a ledger.MarginAmounts) gen.MarginReportRow {
		return gen.MarginReportRow{Revenue: q.amount(a.Revenue), CostOfSales: q.amount(a.CostOfSales), Margin: q.amount(a.Margin)}
	}
	out := &gen.MarginReport{LegalEntityID: q.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(q.from), FiscalPeriodTo: int32(q.to),
		Currency: q.le.LocalCurrency, CostOfSalesNamed: q.named, CostOfSalesAccounts: q.numbers, Totals: q.totals(m.Company)}
	rows, after, toTail := marginPage(m.Rows, q.size, q.tail, !zeroMargin(m.Unassigned))
	if after != nil || toTail {
		c := mrCursor{Tail: toTail}
		if after != nil {
			c = mrCursor{Code: after.Code, ID: after.ID}
		}
		tok, _ := e.Pages.Encode(q.scope, c) // a string, a uuid and a flag always encode
		out.NextPageToken.SetTo(tok)
	}
	out.Items = make([]gen.MarginReportRow, 0, len(rows)+1)
	for _, r := range rows {
		item := row(r.MarginAmounts)
		item.ProfitCenterID.SetTo(r.ID)
		item.ProfitCenterCode.SetTo(r.Code)
		item.ProfitCenterName.SetTo(r.Name)
		out.Items = append(out.Items, item)
	}
	if !out.NextPageToken.Set && !zeroMargin(m.Unassigned) {
		item := row(m.Unassigned)
		item.Unassigned = true
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// amount is an amount in the legal entity's local currency.
func (b marginBasis) amount(v money.Minor) gen.Money {
	return apitypes.Money(v, b.le.LocalCurrency, b.exp)
}

// totals are the selection's revenue, cost of sales and margin.
func (b marginBasis) totals(a ledger.MarginAmounts) gen.MarginReportTotals {
	return gen.MarginReportTotals{Revenue: b.amount(a.Revenue), CostOfSales: b.amount(a.CostOfSales), Margin: b.amount(a.Margin)}
}

// zeroMargin says whether the amounts have neither revenue nor cost of
// sales, as a row the reports leave out has.
func zeroMargin(a ledger.MarginAmounts) bool { return a.Revenue == 0 && a.CostOfSales == 0 }

// marginPage cuts a margin report's rows (read one beyond the page's size)
// to the page: it gives the page's last row when more rows follow, the
// next page starting after it, and says whether the next page is the
// tail, when the page is full of rows and the unassigned row (shown when
// unassigned is set) is still to come, so no page holds more rows than
// asked for. Neither is set on the last page.
func marginPage[R any](rows []R, size int, tail, unassigned bool) (page []R, after *R, toTail bool) {
	if len(rows) > size {
		return rows[:size], &rows[size-1], false
	}
	return rows, nil, !tail && len(rows) == size && unassigned
}

// marginSelection resolves what the request selects before its page's
// token: the page's size and the periods.
func marginSelection(pageSize, first, last gen.OptInt32) (marginBasis, error) {
	size, err := pagination.Size(pageSize.Value, pageSize.Set)
	if err != nil {
		return marginBasis{}, err
	}
	from, to, err := periodRange(first, last)
	if err != nil {
		return marginBasis{}, err
	}
	return marginBasis{size: size, from: from, to: to}, nil
}

// marginCompany resolves the legal entity, answered as missing when it does not
// exist or the caller may not act in it (04 §4.9), its currency's
// exponent, the cost of sales accounts of its chart and its account
// groups.
func (e *Endpoints) marginCompany(ctx context.Context, b *marginBasis, id uuid.UUID) error {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return err
	}
	access, err := authz.Companies(ctx)
	if err != nil {
		return err
	}
	if b.le, err = tenancy.Accessible(ctx, e.LegalEntities, access, id, "legal_entity_id"); err != nil {
		return err
	}
	if b.exp, err = currency.Exponent(ctx, tx, b.le.LocalCurrency, nil); err != nil {
		return err
	}
	doc, _, err := e.Settings.Document(ctx)
	if err != nil {
		return err
	}
	b.numbers, b.named = doc.CostOfSalesAccounts(b.le.Code)
	b.groups = doc.MarginGroups(b.le.Code)
	return nil
}

// marginQuery resolves the request: the selection, the page's token and
// the company.
func (e *Endpoints) marginQuery(ctx context.Context, params gen.GetMarginReportParams) (mrQuery, error) {
	b, err := marginSelection(params.PageSize, params.FiscalPeriodFrom, params.FiscalPeriodTo)
	if err != nil {
		return mrQuery{}, err
	}
	q := mrQuery{marginBasis: b, scope: fmt.Sprintf("getMarginReport|%s|%d|%d|%d", params.LegalEntityID, params.FiscalYear, b.from, b.to),
		margin: ledger.MarginQuery{LegalEntityID: params.LegalEntityID, FiscalYear: int16(params.FiscalYear), PeriodFrom: b.from, PeriodTo: b.to,
			Limit: b.size + 1}}
	if params.PageToken.Set {
		var c mrCursor
		if err := e.Pages.Decode(q.scope, params.PageToken.Value, &c); err != nil {
			return mrQuery{}, err
		}
		if q.tail = c.Tail; c.Tail {
			q.margin.Limit = 0
		} else {
			q.margin.After = &ledger.MarginKey{Code: c.Code, ID: c.ID}
		}
	}
	if err := e.marginCompany(ctx, &q.marginBasis, params.LegalEntityID); err != nil {
		return mrQuery{}, err
	}
	q.margin.CostOfSales = q.numbers
	return q, nil
}
