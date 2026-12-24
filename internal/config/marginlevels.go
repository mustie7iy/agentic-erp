package config

import "strconv"

// The margin report's levels (ADR-0075 As built V163): per chart, an
// ordered list of account groups, each the revenue accounts or the
// expense accounts it covers, some closing a margin level, the margin
// after the groups up to and including it (SAP's contribution margin
// scheme, from memory). A revenue group adds to the margin, an expense
// group takes from it.

// MaxAccountGroups is the most account groups a chart's margin levels have.
const MaxAccountGroups = 30

// AccountGroup is a group of accounts of the margin report's levels.
type AccountGroup struct {
	Code     string         `yaml:"code" json:"code"`
	Name     string         `yaml:"name" json:"name"`
	Accounts []AccountRange `yaml:"accounts" json:"accounts"`
	// Level, when given, is the margin level the group closes.
	Level *MarginLevel `yaml:"level,omitempty" json:"level,omitempty"`
}

// MarginLevel is a level of the margin report: a code and a name.
type MarginLevel struct {
	Code string `yaml:"code" json:"code"`
	Name string `yaml:"name" json:"name"`
}

// GroupAccounts is an account group as a company's report reads it: the
// numbers of the accounts it covers, in number order, and whether they
// are revenue accounts.
type GroupAccounts struct {
	AccountGroup
	Revenue bool
	Numbers []string
}

// MarginGroups are the account groups of the company's chart, in order,
// each with its accounts (GroupAccounts); none when the document names
// none for the chart.
func (c *Config) MarginGroups(company string) []GroupAccounts {
	co, m := c.marginChart(company)
	if m == nil {
		return []GroupAccounts{}
	}
	out := make([]GroupAccounts, 0, len(m.AccountGroups))
	for _, g := range m.AccountGroups {
		numbers := coveredAccounts(co, g.Accounts)
		revenue := len(numbers) > 0 && co.Account(numbers[0]).Type == Revenue
		out = append(out, GroupAccounts{AccountGroup: g, Revenue: revenue, Numbers: numbers})
	}
	return out
}

// marginLevels checks a chart's account groups: codes of groups and levels
// each once, names given, each group's accounts all revenue or all
// expense accounts of the chart, no account in two groups, and the last
// group closing a level, so every group counts in one.
func (v *validator) marginLevels(c *Config, m MarginChart) {
	co := c.Company(m.Chart)
	if co == nil || len(m.AccountGroups) == 0 {
		return
	}
	p := "controlling.margin_report[" + m.Chart + "].account_groups"
	if len(m.AccountGroups) > MaxAccountGroups {
		v.err(p, "at most %d account groups", MaxAccountGroups)
	}
	codes, owner := map[string]bool{}, map[string]string{}
	for i, g := range m.AccountGroups {
		gp := p + "[" + strconv.Itoa(i) + "]"
		v.levelCode(gp, g.Code, codes)
		v.name(gp, g.Name)
		if g.Level != nil {
			v.levelCode(gp+".level", g.Level.Code, codes)
			v.name(gp+".level", g.Level.Name)
		}
		v.groupAccounts(gp, co, g, owner)
	}
	if m.AccountGroups[len(m.AccountGroups)-1].Level == nil {
		v.err(p+"["+strconv.Itoa(len(m.AccountGroups)-1)+"].level", "the last group closes a level, or its accounts count in none")
	}
}

// levelCode checks a group's or a level's code: 1-10 upper-case letters,
// digits or underscores, once among the chart's groups and levels.
func (v *validator) levelCode(p, code string, seen map[string]bool) {
	if !categoryRe.MatchString(code) || seen[code] {
		v.err(p+".code", "a code is 1-10 upper-case letters, digits or underscores, each once among the chart's groups and levels")
	}
	seen[code] = true
}

// groupAccounts checks a group's accounts: at least one range, each
// covering accounts of the chart (accountRange), all revenue or all
// expense, none already in an earlier group (owner, by number).
func (v *validator) groupAccounts(p string, co *Company, g AccountGroup, owner map[string]string) {
	if len(g.Accounts) == 0 {
		v.err(p+".accounts", "name at least one account")
		return
	}
	for i, r := range g.Accounts {
		v.accountRange(p+".accounts["+strconv.Itoa(i)+"]", co, r, func(a Account) bool { return a.Type == Revenue || a.Type == Expense },
			"a margin level counts revenue and expense accounts")
	}
	types := map[AccountType]bool{}
	for _, n := range coveredAccounts(co, g.Accounts) {
		types[co.Account(n).Type] = true
		if o, ok := owner[n]; ok {
			v.err(p+".accounts", "account %s is in group %s already", n, o)
		}
		owner[n] = g.Code
	}
	if types[Revenue] && types[Expense] {
		v.err(p+".accounts", "a group holds revenue accounts or expense accounts, not both")
	}
}
