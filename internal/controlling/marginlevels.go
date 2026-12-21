package controlling

import (
	"context"
	"fmt"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// The margin report's levels (ADR-0075 As built V163): a company's
// account groups and margin levels, in the configuration's order
// (controlling.margin_report[].account_groups), from the leading ledger's
// income statement accounts, added up by the ledger in one statement
// (ledger.AssignmentBalances.GroupBalances): a revenue group is its
// credits less debits, an expense group its debits less credits, a level
// the revenue groups less the expense groups up to the group closing it.
// What no group holds is not_grouped, so the last level and it make the
// period's result. The same levels by profitability segment and by
// hierarchy node (V164) are segmentlevels.go's and hierarchylevels.go's.

// GetMarginLevelReport implements GET /v1/margin-level-report.
func (e *Endpoints) GetMarginLevelReport(ctx context.Context, params gen.GetMarginLevelReportParams) (gen.GetMarginLevelReportRes, error) {
	var b marginBasis
	var err error
	if b.from, b.to, err = periodRange(params.FiscalPeriodFrom, params.FiscalPeriodTo); err != nil {
		return nil, err
	}
	if err := e.marginCompany(ctx, &b, params.LegalEntityID); err != nil {
		return nil, err
	}
	sums, err := e.Ledger.GroupBalances(ctx, b.groupsQuery(params.FiscalYear))
	if err != nil {
		return nil, fmt.Errorf("controlling: margin levels of %s: %w", b.le.ID, err)
	}
	return &gen.MarginLevelReport{LegalEntityID: b.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(b.from), FiscalPeriodTo: int32(b.to),
		Currency: b.le.LocalCurrency, LevelsNamed: len(b.groups) > 0, Lines: b.levelLines(sums),
		NotGrouped: b.amount(sums.NotGrouped), PeriodResult: b.amount(sums.Result)}, nil
}

// groupsQuery asks the ledger for the company's account groups in the
// selection's periods of the year.
func (b marginBasis) groupsQuery(year int32) ledger.GroupsQuery {
	q := ledger.GroupsQuery{LegalEntityID: b.le.ID, FiscalYear: int16(year), PeriodFrom: b.from, PeriodTo: b.to,
		Groups: make([]ledger.AccountGroup, len(b.groups))}
	for i, g := range b.groups {
		q.Groups[i] = ledger.AccountGroup{Numbers: g.Numbers, Revenue: g.Revenue}
	}
	return q
}

// levelLines are the groups and levels in the configuration's order, a
// level after the group closing it, with the figures' amounts.
func (b marginBasis) levelLines(sums ledger.Groups) []gen.MarginLevelLine {
	out := []gen.MarginLevelLine{}
	for i, g := range b.groups {
		line := gen.MarginLevelLine{Kind: "group", Code: g.Code, Name: g.Name, Amount: b.amount(sums.Groups[i].Amount)}
		line.Revenue.SetTo(g.Revenue)
		line.Accounts = g.Numbers
		out = append(out, line)
		if g.Level != nil {
			out = append(out, gen.MarginLevelLine{Kind: "level", Code: g.Level.Code, Name: g.Level.Name, Amount: b.amount(sums.Groups[i].Margin)})
		}
	}
	return out
}

// levelAmounts are a row's amounts of the groups and levels, by code, in
// levelLines' order.
func (b marginBasis) levelAmounts(sums ledger.Groups) []gen.MarginLevelAmount {
	out := []gen.MarginLevelAmount{}
	for i, g := range b.groups {
		out = append(out, gen.MarginLevelAmount{Code: g.Code, Amount: b.amount(sums.Groups[i].Amount)})
		if g.Level != nil {
			out = append(out, gen.MarginLevelAmount{Code: g.Level.Code, Amount: b.amount(sums.Groups[i].Margin)})
		}
	}
	return out
}

// levelFigures are a part of the figures: levelAmounts with what no group
// holds and the result.
func (b marginBasis) levelFigures(sums ledger.Groups) gen.MarginLevelFigures {
	return gen.MarginLevelFigures{Lines: b.levelAmounts(sums), NotGrouped: b.amount(sums.NotGrouped), PeriodResult: b.amount(sums.Result)}
}
