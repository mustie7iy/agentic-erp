package ds

import "github.com/a-h/templ"

// statementExhibit is a consolidated balance sheet in three columns: two
// sections with their lines and subtotals, a line under another, and the
// total that closes it.
func statementExhibit() Exhibit {
	figures := func(vs ...string) []templ.Component {
		out := make([]templ.Component, 0, len(vs))
		for _, v := range vs {
			out = append(out, Money(v, "EUR"))
		}
		return out
	}
	account := func(number, name string) templ.Component { return Group(Code(number), Value(" "), Data(name)) }
	return Exhibit{"Statement", Group(Statement{
		Caption: Raw("Consolidated balance sheet"), Label: Raw("Account"), Columns: []Msg{Raw("Reported"), Raw("Eliminations"), Raw("Consolidated")},
		Sections: []StatementSection{
			{Title: Raw("Assets"), Lines: []StatementLine{
				{Label: account("G1000", "Other assets"), Values: figures("5300.00", "0.00", "5300.00"), Level: 1},
				{Label: account("G1250", "Intercompany receivables"), Values: figures("900.00", "-900.00", "0.00"), Level: 1},
				{Label: Raw("of which loans"), Values: figures("90.00", "-90.00", "0.00"), Level: 2},
				{Label: Raw("Total assets"), Values: figures("6200.00", "-900.00", "5300.00"), Kind: Subtotal}}},
			{Title: Raw("Liabilities"), Lines: []StatementLine{
				{Label: account("G2000", "Liabilities"), Values: figures("-2800.00", "0.00", "-2800.00"), Level: 1},
				{Label: Raw("Total liabilities"), Values: figures("-2800.00", "0.00", "-2800.00"), Kind: Subtotal}}},
			{Lines: []StatementLine{{Label: Raw("Profit for the year to date"), Values: figures("-3400.00", "900.00", "-2500.00"), Kind: GrandTotal}}},
		}}, Statement{})}
}
