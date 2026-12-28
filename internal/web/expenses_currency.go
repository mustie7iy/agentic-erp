package web

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// An expense paid in another currency (ADR-0074 As built V115; lane
// scrfin): a line of the form names the currency it was paid in, the
// report's when it names none, and the API converts it when the report is
// entered. The workspace converts nothing and previews nothing: a line's
// page shows what was paid, the rate and the converted amount as the API
// answers them, and the API's refusal of an amount or a currency (no
// exchange rate for the date, an amount out of range) stands at that
// field in the API's words, with what was typed kept.

// expPaidIn is the currency a line's amount is in: the one typed on the
// line, else the report's. A code typed that is none is said at its
// field.
func expPaidIn(l *expLine, report string) string {
	typed := strings.ToUpper(l.values[ui.FieldExpLineCurrency])
	if typed == "" {
		return report
	}
	if !currencyCode.MatchString(typed) {
		l.errs[ui.FieldExpLineCurrency] = i18n.ScrCurrencyInvalid
	}
	return typed
}

// expPaidListed holds a line's own currency, a search picker's, to the
// currencies' list (pickedCode): a code that is no entry of it is said
// at its field and the report is not sent.
func (s *Server) expPaidListed(ctx context.Context, m me, l *expLine) {
	typed := strings.ToUpper(l.values[ui.FieldExpLineCurrency])
	if typed == "" || l.errs[ui.FieldExpLineCurrency] != "" {
		return
	}
	if why := s.pickedCode(ctx, m, ui.LookupCurrency, uuid.Nil, typed, false); why != "" {
		l.errs[ui.FieldExpLineCurrency] = why
	}
}

// expPaid is what a line was paid in another currency and the rate the
// API converted it at; nil and "" for a line paid in the company's.
func expPaid(l gen.ExpenseReportLine) (*ui.Money, string) {
	paid, foreign := l.PaidAmount.Get()
	if !foreign {
		return nil, ""
	}
	m := moneyOf(paid)
	return &m, string(l.ExchangeRate.Or(""))
}

// expAmountFields are the form's fields of a line's amount, by the names
// the API's field errors give them after `lines[i].`.
var expAmountFields = map[string]string{"amount.amount": ui.FieldExpLineAmount, "amount.currency": ui.FieldExpLineCurrency}

// expRefusedLines puts the API's field errors on the lines they name, in
// the API's words: one about a line's amount or its currency at that
// field, every other under the line (refusedLines).
func expRefusedLines(prob gen.Problem, lines []expLine) {
	rest := prob
	rest.Errors = nil
	for _, fe := range prob.Errors {
		i, name, held := expAmountField(fe.Field, len(lines))
		if !held {
			rest.Errors = append(rest.Errors, fe)
			continue
		}
		if lines[i].said == nil {
			lines[i].said = map[string]string{}
		}
		lines[i].said[name] = fe.Message
	}
	refusedLines(rest, "lines[", func(i int, why string) {
		if i < len(lines) {
			lines[i].refused = append(lines[i].refused, why)
		}
	})
}

// expAmountField is the line (of n) and the form's field an API field
// error names; held is false when it names neither a line's amount nor
// its currency.
func expAmountField(field string, n int) (line int, name string, held bool) {
	rest, isLine := strings.CutPrefix(field, "lines[")
	no, of, closed := strings.Cut(rest, "].")
	i, err := strconv.Atoi(no)
	name, held = expAmountFields[of]
	if !isLine || !closed || err != nil || i < 0 || i >= n || !held {
		return 0, "", false
	}
	return i, name, true
}
