package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// An expense paid in another currency (ADR-0074 As built V115; lane
// scrfin): the form's line names the currency it was paid in, and a
// report's line shows what was paid, the rate and the converted amount as
// the API gives them. Nothing is converted or computed here.

// FieldExpLineCurrency is a line's currency in the form: the ISO code it
// was paid in, empty for the report's.
const FieldExpLineCurrency = "exp_currency"

// expensePaidColumns are the columns of what was paid in another currency
// and its rate, before the converted gross: none when no line of the
// report was paid in another currency.
func expensePaidColumns(lines []ExpenseLineView) []i18n.Key {
	for _, l := range lines {
		if l.Paid != nil {
			return []i18n.Key{i18n.ExpLinePaid, i18n.ExpLineRate}
		}
	}
	return nil
}

// expensePaidCells are a line's cells under those columns: what was paid
// with its currency's code and the rate as the API writes it, the dash on
// a line paid in the company's currency.
func expensePaidCells(l ExpenseLineView, columns []i18n.Key) []templ.Component {
	switch {
	case len(columns) == 0:
		return nil
	case l.Paid == nil:
		return []templ.Component{none, none}
	}
	return []templ.Component{money(*l.Paid), ds.Number(l.Rate)}
}

// expenseCellError is what is wrong with a field of a form's line: the
// API's words on it, else the screen's own message.
func expenseCellError(l ExpenseLine, name string) ds.Msg {
	if said := l.Said[name]; said != "" {
		return ds.Raw(said)
	}
	return keyMsg(l.Errors[name])
}
