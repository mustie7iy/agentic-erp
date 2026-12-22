package controlling

import (
	"context"
	"fmt"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The margin report's levels (ADR-0075 As built V163): a company's
// account groups and margin levels, in the configuration's order
// (controlling.margin_report[].account_groups), from the leading ledger's
// income statement accounts, added up by the ledger in one statement
// (ledger.AssignmentBalances.ComparedGroupBalances): a revenue group is its
// credits less debits, an expense group its debits less credits, a level
// the revenue groups less the expense groups up to the group closing it.
// What no group holds is not_grouped, so the last level and it make the
// period's result. The same levels by profitability segment and by
// hierarchy node (V164) are segmentlevels.go's and hierarchylevels.go's.
// The figures compared with the year before or a plan (V165) are
// margincompare.go's.

// GetMarginLevelReport implements GET /v1/margin-level-report.
func (e *Endpoints) GetMarginLevelReport(ctx context.Context, params gen.GetMarginLevelReportParams) (gen.GetMarginLevelReportRes, error) {
	var b marginBasis
	var err error
	if b.from, b.to, err = periodRange(params.FiscalPeriodFrom, params.FiscalPeriodTo); err != nil {
		return nil, err
	}
	cp := levelCompareParams{with: params.CompareWith, centers: params.PlanCenters, category: params.PlanCategoryID}
	if err := cp.check(); err != nil {
		return nil, err
	}
	if err := e.marginCompany(ctx, &b, params.LegalEntityID); err != nil {
		return nil, err
	}
	c, err := b.comparison(ctx, cp, params.FiscalYear)
	if err != nil {
		return nil, err
	}
	var compare *ledger.Comparison
	if c != nil {
		compare = &c.ledger
	}
	sums, compared, err := e.Ledger.ComparedGroupBalances(ctx, b.groupsQuery(params.FiscalYear), compare)
	if err != nil {
		return nil, fmt.Errorf("controlling: margin levels of %s: %w", b.le.ID, err)
	}
	out := &gen.MarginLevelReport{LegalEntityID: b.le.ID, FiscalYear: params.FiscalYear, FiscalPeriodFrom: int32(b.from), FiscalPeriodTo: int32(b.to),
		Currency: b.le.LocalCurrency, LevelsNamed: len(b.groups) > 0, Lines: b.levelLines(sums),
		NotGrouped: b.amount(sums.NotGrouped), PeriodResult: b.amount(sums.Result)}
	if c != nil {
		if err := b.compareLines(out.Lines, c, sums, compared); err != nil {
			return nil, err
		}
		out.Comparison.SetTo(c.shown)
	}
	return out, nil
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

// levelEntry is a group's or a level's code with an amount.
type levelEntry struct {
	code  string
	value money.Minor
}

// levelEntries are a row's amounts of the groups and levels, by code, in
// levelLines' order.
func (b marginBasis) levelEntries(sums ledger.Groups) []levelEntry {
	out := []levelEntry{}
	for i, g := range b.groups {
		out = append(out, levelEntry{g.Code, sums.Groups[i].Amount})
		if g.Level != nil {
			out = append(out, levelEntry{g.Level.Code, sums.Groups[i].Margin})
		}
	}
	return out
}

// levelAmounts are levelEntries as the API shows them.
func (b marginBasis) levelAmounts(sums ledger.Groups) []gen.MarginLevelAmount {
	out := []gen.MarginLevelAmount{}
	for _, e := range b.levelEntries(sums) {
		out = append(out, gen.MarginLevelAmount{Code: e.code, Amount: b.amount(e.value)})
	}
	return out
}

// levelFigures are a part of the figures: levelAmounts with what no group
// holds and the result.
func (b marginBasis) levelFigures(sums ledger.Groups) gen.MarginLevelFigures {
	return gen.MarginLevelFigures{Lines: b.levelAmounts(sums), NotGrouped: b.amount(sums.NotGrouped), PeriodResult: b.amount(sums.Result)}
}
