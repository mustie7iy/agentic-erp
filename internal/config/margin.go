package config

import (
	"slices"
	"strconv"
	"strings"
)

// MarginChart names what the margin report counts as cost of sales on one
// chart of accounts (ADR-0075 §2). The document keeps one chart per
// company, named after the company's code, so Chart is a company's code.
// Revenue needs no setting: it is the chart's accounts of type revenue.
type MarginChart struct {
	Chart string `yaml:"chart" json:"chart"`
	// CostOfSalesAccounts are the expense accounts whose balance is the
	// cost of sales, as single numbers or ranges.
	CostOfSalesAccounts []AccountRange `yaml:"cost_of_sales_accounts" json:"cost_of_sales_accounts"`
	// AccountGroups are the margin report's levels (MarginGroups, ADR-0075
	// As built V163), in order; none: the report has one level.
	AccountGroups []AccountGroup `yaml:"account_groups,omitempty" json:"account_groups,omitempty"`
}

// AccountRange is one account number (From alone) or the accounts From to
// To, inclusive, compared as AccountDerivation compares them.
type AccountRange struct {
	From string `yaml:"from" json:"from"`
	To   string `yaml:"to,omitempty" json:"to,omitempty"`
}

// Covers reports whether the account number is the range's one account or
// lies in it.
func (r AccountRange) Covers(number string) bool {
	to := r.To
	if to == "" {
		to = r.From
	}
	return AccountDerivation{From: r.From, To: to}.Covers(number)
}

// String is the range as a finding names it.
func (r AccountRange) String() string {
	if r.To == "" {
		return r.From
	}
	return r.From + " to " + r.To
}

// CostOfSalesAccounts are the numbers of the company's accounts the margin
// report counts as cost of sales, in number order, and whether the
// document names any for the company's chart: a chart without an entry
// has none, and the report says so (ADR-0075 §2).
func (c *Config) CostOfSalesAccounts(company string) (numbers []string, named bool) {
	co, m := c.marginChart(company)
	if m == nil {
		return []string{}, false
	}
	return coveredAccounts(co, m.CostOfSalesAccounts), true
}

// marginChart is the company and its chart's entry of the margin report's
// section; none when either is missing.
func (c *Config) marginChart(company string) (*Company, *MarginChart) {
	co := c.Company(company)
	i := slices.IndexFunc(c.Controlling.MarginReport, func(m MarginChart) bool { return m.Chart == company })
	if co == nil || i < 0 {
		return nil, nil
	}
	return co, &c.Controlling.MarginReport[i]
}

// coveredAccounts are the numbers of the company's accounts the ranges
// cover, in number order.
func coveredAccounts(co *Company, ranges []AccountRange) []string {
	numbers := []string{}
	for _, a := range co.ChartOfAccounts {
		if slices.ContainsFunc(ranges, func(r AccountRange) bool { return r.Covers(a.Number) }) {
			numbers = append(numbers, a.Number)
		}
	}
	slices.SortFunc(numbers, func(a, b string) int { return strings.Compare(alpha(a), alpha(b)) })
	return numbers
}

// marginReport checks the margin report's charts (chartRanges): every
// account covered an expense, since a revenue account would count on both
// sides of the margin and a balance sheet account is no cost.
func (v *validator) marginReport(c *Config) {
	charts := make([]chartRanges, len(c.Controlling.MarginReport))
	for i, m := range c.Controlling.MarginReport {
		charts[i] = chartRanges{m.Chart, m.CostOfSalesAccounts}
	}
	v.chartRanges(c, "controlling.margin_report", "cost_of_sales_accounts", charts, func(a Account) bool { return a.Type == Expense },
		"cost of sales is on expense accounts")
	for _, m := range c.Controlling.MarginReport {
		v.marginLevels(c, m)
	}
}

// chartRanges are the accounts a controlling section names on one chart.
type chartRanges struct {
	chart  string
	ranges []AccountRange
}

// chartRanges checks a controlling section's charts: each a company's,
// once, naming at least one account in its list; each range account
// numbers in order that cover an account of the chart, every one of which
// allowed accepts (why says what the section accepts).
func (v *validator) chartRanges(c *Config, section, list string, charts []chartRanges, allowed func(Account) bool, why string) {
	seen := map[string]bool{}
	for _, ch := range charts {
		p := section + "[" + ch.chart + "]"
		co := c.Company(ch.chart)
		if co == nil || seen[ch.chart] {
			v.err(p+".chart", "a chart is a company's code, each once")
			continue
		}
		seen[ch.chart] = true
		if len(ch.ranges) == 0 {
			v.err(p+"."+list, "name at least one account, or leave the chart out")
		}
		for i, r := range ch.ranges {
			v.accountRange(p+"."+list+"["+strconv.Itoa(i)+"]", co, r, allowed, why)
		}
	}
}

// accountRange checks one account or range of a company's chart that a
// controlling section names: account numbers in order covering at least
// one account of the chart, each of which allowed accepts (why says what
// the section accepts).
func (v *validator) accountRange(p string, co *Company, r AccountRange, allowed func(Account) bool, why string) {
	if !accountRe.MatchString(r.From) || (r.To != "" && !accountRe.MatchString(r.To)) {
		v.err(p, "from, and to if given, must be account numbers")
		return
	}
	if r.To != "" && alpha(r.From) > alpha(r.To) {
		v.err(p+".to", "the range ends before it starts")
		return
	}
	covered := false
	for _, a := range co.ChartOfAccounts {
		if !r.Covers(a.Number) {
			continue
		}
		covered = true
		if !allowed(a) {
			v.err(p, "account %s is of type %s; %s", a.Number, a.Type, why)
		}
	}
	if !covered {
		v.err(p, "company %s has no account %s", co.Code, r)
	}
}
