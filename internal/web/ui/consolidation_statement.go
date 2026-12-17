package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ConsolidationStatement is a consolidated statement of a run on the
// document template (ADR-0085): the run's header, then the balance sheet
// or the profit and loss as a financial statement (ds.Statement): the
// group accounts under their sections, each section's subtotal and the
// statement's totals, every figure as the API returns it. The workspace
// adds nothing up: a subtotal the API does not give is not shown.
func ConsolidationStatement(s Shell, sp ConsolStatementPage) templ.Component {
	return Screen(s, consolStatementDocument(sp))
}

// consolStatementDocument fills the document: the API's refusal in the
// statement's place, or, for a run with no statements in its status,
// that they come once it is computed.
func consolStatementDocument(sp ConsolStatementPage) ds.DocumentPage {
	p := ds.DocumentPage{Header: consolRunHeader(sp.Header)}
	switch {
	case sp.Refusal != nil:
		p.Notice = RefusalMessage(*sp.Refusal)
		return p
	case sp.NotYet:
		p.Notice = ds.Message{ID: "consol-stmt-not-yet", Title: ds.M(i18n.ConsolStmtNotYetTitle), Body: ds.M(i18n.ConsolStmtNotYet)}
		return p
	}
	if sp.Header.Stale {
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.ConsolStaleTitle), Body: ds.M(i18n.ConsolStaleBody)}
	}
	title, sections, closes := i18n.ConsolStmtBalanceSheet, balanceSheetSections(sp), i18n.ConsolStmtZero
	if sp.Statement != BalanceSheet {
		title, sections, closes = i18n.ConsolStmtProfitLoss, profitAndLossSections(sp), i18n.ConsolStmtComprehensive
	}
	body := []templ.Component{}
	if sp.Paged {
		body = append(body, ds.Message{Title: ds.M(i18n.ConsolStmtPagedTitle), Body: ds.M(i18n.ConsolStmtPagedBody)})
	}
	body = append(body,
		ds.Statement{Caption: ds.M(title), Label: ds.M(i18n.ConsolGroupAccount), Sections: sections,
			Columns: []ds.Msg{ds.M(i18n.ConsolStmtReported), ds.M(i18n.ConsolStmtEliminations), ds.M(i18n.ConsolStmtConsolidated)}},
		ds.Pagination{Next: sp.More},
		ds.Note{Body: ds.M(i18n.ConsolStmtSign, sp.Currency), Muted: true}, ds.Note{Body: ds.M(closes), Muted: true})
	out := []templ.Component{ds.Card{Title: ds.M(title), Aside: ds.Group(ds.M(i18n.ConsolPeriodEnd), ds.Value(" "), ds.Date(sp.Header.End)), Body: ds.Group(body...)}}
	if len(sp.Reserve) > 0 {
		out = append(out, consolReserveCard(sp))
	}
	p.Body = ds.Group(out...)
	return p
}

// consolFigureCells are a line's three figures, in the statement's columns.
func consolFigureCells(f ConsolFigures) []templ.Component {
	return []templ.Component{money(f.Reported), money(f.Eliminations), money(f.Consolidated)}
}

// accountLine is a group account's line: its number, which leads to the
// run's translated balances on it, its name, and its role, if any.
func accountLine(a ConsolAccountLine) ds.StatementLine {
	label := []templ.Component{ds.Link{Label: ds.Raw(a.Account.Number), Href: a.Balances, Code: true}, ds.Value(" "), ds.Data(a.Account.Name)}
	if a.Role.Raw != "" {
		label = append(label, ds.Value(" "), ds.Tag{Label: labelMsg(a.Role), Small: true})
	}
	return ds.StatementLine{Label: ds.Group(label...), Values: consolFigureCells(a.Figures), Level: 1}
}

// totalLine is a subtotal or total the API gives, by its name; none when
// the API gives none.
func totalLine(label i18n.Key, f *ConsolFigures, level int, kind string) []ds.StatementLine {
	if f == nil {
		return nil
	}
	return []ds.StatementLine{{Label: ds.M(label), Values: consolFigureCells(*f), Level: level, Kind: kind}}
}

// accountSection is the section of the accounts of a type under its
// title, closed by the API's total of the type. It is left out when the
// page has none of its accounts and the API gives no total.
func accountSection(title, total i18n.Key, kind string, accounts []ConsolAccountLine, sum *ConsolFigures) []ds.StatementSection {
	sec := ds.StatementSection{Title: ds.M(title)}
	for _, a := range accounts {
		if a.Type == kind {
			sec.Lines = append(sec.Lines, accountLine(a))
		}
	}
	sec.Lines = append(sec.Lines, totalLine(total, sum, 0, ds.Subtotal)...)
	if len(sec.Lines) == 0 {
		return nil
	}
	return []ds.StatementSection{sec}
}

// otherSection are the accounts of a type the statement's sections do
// not hold (the API's types are an open enumeration): listed under their
// own title, without a total, never dropped.
func otherSection(accounts []ConsolAccountLine, known ...string) []ds.StatementSection {
	sec := ds.StatementSection{Title: ds.M(i18n.ConsolStmtOther)}
	for _, a := range accounts {
		listed := false
		for _, k := range known {
			listed = listed || a.Type == k
		}
		if !listed {
			sec.Lines = append(sec.Lines, accountLine(a))
		}
	}
	if len(sec.Lines) == 0 {
		return nil
	}
	return []ds.StatementSection{sec}
}

// balanceSheetSections are the balance sheet: assets, liabilities and
// equity, each with the API's total, and the fiscal year's profit, which
// closes it.
func balanceSheetSections(sp ConsolStatementPage) []ds.StatementSection {
	t := sp.Totals
	out := accountSection(i18n.ConsolStmtAssets, i18n.ConsolStmtTotalAssets, "asset", sp.Accounts, t.Assets)
	out = append(out, accountSection(i18n.ConsolStmtLiabilities, i18n.ConsolStmtTotalLiabilities, "liability", sp.Accounts, t.Liabilities)...)
	out = append(out, accountSection(i18n.ConsolStmtEquity, i18n.ConsolStmtTotalEquity, "equity", sp.Accounts, t.Equity)...)
	out = append(out, otherSection(sp.Accounts, "asset", "liability", "equity")...)
	return append(out, ds.StatementSection{Lines: totalLine(i18n.ConsolStmtProfit, &t.Profit, 0, ds.GrandTotal)})
}

// profitAndLossSections are the profit and loss: revenue and expenses,
// each with the API's total, the profit and whom it is attributable to,
// then other comprehensive income with its parts, and total
// comprehensive income and whom it is attributable to.
func profitAndLossSections(sp ConsolStatementPage) []ds.StatementSection {
	t := sp.Totals
	out := accountSection(i18n.ConsolStmtRevenue, i18n.ConsolStmtTotalRevenue, "revenue", sp.Accounts, t.Revenue)
	out = append(out, accountSection(i18n.ConsolStmtExpenses, i18n.ConsolStmtTotalExpenses, "expense", sp.Accounts, t.Expenses)...)
	out = append(out, otherSection(sp.Accounts, "revenue", "expense")...)
	profit := ds.StatementSection{Lines: totalLine(i18n.ConsolStmtProfit, &t.Profit, 0, ds.GrandTotal)}
	profit.Lines = append(profit.Lines, totalLine(i18n.ConsolStmtNonControlling, t.NonControlling, 1, "")...)
	profit.Lines = append(profit.Lines, totalLine(i18n.ConsolStmtOwners, t.Owners, 1, "")...)
	out = append(out, profit)
	if t.OtherComprehensive != nil {
		oci := ds.StatementSection{Title: ds.M(i18n.ConsolStmtOCI), Lines: totalLine(i18n.ConsolStmtTranslation, t.OtherComprehensive, 1, "")}
		oci.Lines = append(oci.Lines, totalLine(i18n.ConsolStmtOfRevaluation, t.RevaluationTranslation, 2, "")...)
		oci.Lines = append(oci.Lines, totalLine(i18n.ConsolStmtOfNetInvestment, t.NetInvestment, 2, "")...)
		out = append(out, oci)
	}
	if t.TotalComprehensive != nil {
		tci := ds.StatementSection{Lines: totalLine(i18n.ConsolStmtTotalComprehensive, t.TotalComprehensive, 0, ds.GrandTotal)}
		tci.Lines = append(tci.Lines, totalLine(i18n.ConsolStmtNonControlling, t.ComprehensiveNonControlling, 1, "")...)
		tci.Lines = append(tci.Lines, totalLine(i18n.ConsolStmtOwners, t.ComprehensiveOwners, 1, "")...)
		out = append(out, tci)
	}
	return out
}

// consolReserveCard is the translation reserve of every company of the
// run, as the profit and loss gives it, and the run it opens from.
func consolReserveCard(sp ConsolStatementPage) ds.Card {
	t := ds.Table{
		Caption: ds.M(i18n.ConsolReserveTitle),
		Columns: []ds.Column{{Label: ds.M(i18n.ConsolCompany)}, {Label: ds.M(i18n.ConsolMemberRole)}, {Label: ds.M(i18n.ConsolOwnership), Numeric: true},
			{Label: ds.M(i18n.ConsolReserveOpening), Numeric: true}, {Label: ds.M(i18n.ConsolReserveDifference), Numeric: true},
			{Label: ds.M(i18n.ConsolReserveClosing), Numeric: true}, {Label: ds.M(i18n.ConsolReserveRevaluation), Numeric: true},
			{Label: ds.M(i18n.ConsolReserveNetInvestment), Numeric: true}, {Label: ds.M(i18n.ConsolStmtNonControlling), Numeric: true},
			{Label: ds.M(i18n.ConsolStmtOwners), Numeric: true}},
		Density: "compact",
	}
	for _, r := range sp.Reserve {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{named(r.Code, r.Name), labelMsg(r.Role), decimal(r.Ownership), money(r.Opening),
			money(r.Difference), money(r.Closing), money(r.Revaluation), money(r.NetInvestment), money(r.NonControlling), money(r.Owners)}})
	}
	c := ds.Card{Title: ds.M(i18n.ConsolReserveTitle), Body: ds.Group(ds.Note{Body: ds.M(i18n.ConsolReserveLead), Muted: true}, t)}
	if sp.OpeningRun != "" {
		c.Foot = ds.Link{Label: ds.M(i18n.ConsolReserveOpeningRun), Href: sp.OpeningRun, Standalone: true}
	}
	return c
}
