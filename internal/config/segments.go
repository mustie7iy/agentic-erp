package config

import (
	"slices"
)

// SegmentChart names the accounts of one chart of accounts whose journal
// lines carry a profitability segment, the customer and item key the
// ledger derives at posting (ADR-0075 As built V158). The document keeps
// one chart per company, named after the company's code, so Chart is a
// company's code. A chart without an entry carries no segment on any line.
type SegmentChart struct {
	Chart string `yaml:"chart" json:"chart"`
	// SegmentAccounts are the profit and loss accounts whose lines carry
	// a segment, as single numbers or ranges.
	SegmentAccounts []AccountRange `yaml:"segment_accounts" json:"segment_accounts"`
}

// SegmentAccounts are the numbers of the company's accounts whose lines
// carry a profitability segment, in number order: none when the document
// names no entry for the company's chart.
func (c *Config) SegmentAccounts(company string) []string {
	co := c.Company(company)
	i := slices.IndexFunc(c.Controlling.ProfitabilitySegments, func(s SegmentChart) bool { return s.Chart == company })
	if co == nil || i < 0 {
		return []string{}
	}
	return coveredAccounts(co, c.Controlling.ProfitabilitySegments[i].SegmentAccounts)
}

// profitabilitySegments checks the segments' charts as the margin
// report's are checked (chartRanges): every account covered a profit and
// loss account, revenue or expense, since a profitability segment
// analyses the result, not the balance sheet.
func (v *validator) profitabilitySegments(c *Config) {
	charts := make([]chartRanges, len(c.Controlling.ProfitabilitySegments))
	for i, s := range c.Controlling.ProfitabilitySegments {
		charts[i] = chartRanges{s.Chart, s.SegmentAccounts}
	}
	v.chartRanges(c, "controlling.profitability_segments", "segment_accounts", charts,
		func(a Account) bool { return a.Type == Revenue || a.Type == Expense }, "a profitability segment is on revenue and expense accounts")
}
