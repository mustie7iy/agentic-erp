package payables

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tax"
)

// Expenses paid in another currency (ADR-0074 As built V115). A report
// stays a document in its company's currency, which it posts in and the
// employee is owed in: a line paid in another currency keeps what was
// spent there and is converted once, when the report is entered, at the
// average rate valid on its expense date, the rate a posting dated that
// day converts at (ADR-0005; ledger.Rates). Its tax is calculated in the
// currency paid in and converted at the rate type the company's tax
// settings name, on the line's tax date: its date of supply when it
// names one, otherwise its expense date (ADR-0049 §8, ADR-0074 decision
// 3 and As built V115b). Unlike a supplier invoice's, the tax is kept
// exact through the conversion and rounded once, in the company's
// currency.

// noRateCode is the ledger's refusal of a conversion without a rate.
const noRateCode = "ledger.no_exchange_rate"

// spent is what a line's amount says was spent: its gross in the
// company's currency, and, for an amount in another currency, what was
// paid there with the rate it was converted at. An amount that is not
// above zero is refused, as one that converts to nothing or to more than
// an amount holds.
func (x expenseEntry) spent(v *invoiceCheck, in ExpenseLineInput, field string) (ExpenseLine, error) {
	if in.Amount.Currency == x.le.LocalCurrency {
		amount, err := v.parse(in.Amount, field+".amount")
		if err != nil {
			return ExpenseLine{}, err
		}
		if amount <= 0 {
			return ExpenseLine{}, notSpent(field, "not_positive", "an amount above 0")
		}
		return ExpenseLine{Amount: amount}, nil
	}
	conv, err := x.conversion(v, in.Amount.Currency, in.ExpenseDate, field)
	if err != nil {
		return ExpenseLine{}, err
	}
	paid, err := currency.ParseAmount(in.Amount.Value, conv.From, conv.FromExp, field+".amount.amount")
	if err != nil {
		return ExpenseLine{}, err
	}
	if paid <= 0 {
		return ExpenseLine{}, notSpent(field, "not_positive", "an amount above 0")
	}
	// The conversion's rate and digits are the ledger's own, so it fails
	// only on a result out of range.
	amount, err := conv.Convert(paid)
	if err != nil {
		return ExpenseLine{}, problem.Unprocessable("payables.amount_too_large",
			fmt.Sprintf("%s %s at the rate %s is more %s than can be posted.", in.Amount.Value, conv.From, conv.Rate, conv.To))
	}
	if amount == 0 {
		return ExpenseLine{}, notSpent(field, "converts_to_zero",
			fmt.Sprintf("an amount that is at least the smallest unit of %s at the rate %s", conv.To, conv.Rate))
	}
	return ExpenseLine{Amount: amount, PaidAmount: &paid, PaidCurrency: &conv.From, PaidExponent: &conv.FromExp, ExchangeRate: &conv.Rate}, nil
}

// notSpent refuses a line's amount (422 payables.invalid_amount naming
// it).
func notSpent(field, code, message string) error {
	return problem.Unprocessable("payables.invalid_amount", "An expense is more than zero.",
		problem.FieldError{Field: field + ".amount.amount", Code: code, Message: message})
}

// conversion is the conversion of a line's currency into the company's
// on the line's expense date, read once per currency and date of a
// report: the currency one the platform knows (422
// payables.unknown_currency), with an average rate valid that day (422
// ledger.no_exchange_rate naming the line's currency) that a line can
// record (422 ledger.rate_not_recordable: the reciprocal of a recorded
// rate above 2e12 is zero to the 12 decimals a rate keeps).
func (x expenseEntry) conversion(v *invoiceCheck, from string, day time.Time, field string) (ledger.Conversion, error) {
	key := from + " " + day.Format(time.DateOnly)
	if c, ok := x.conversions[key]; ok {
		return c, nil
	}
	field += ".amount.currency"
	if _, err := currencyExponent(v.ctx, v.tx, from, field); err != nil {
		return ledger.Conversion{}, err
	}
	to := x.le.LocalCurrency
	c, err := v.e.Rates.Conversion(v.ctx, from, to, day)
	var p *problem.Problem
	switch {
	case errors.As(err, &p) && p.Code == noRateCode:
		// The ledger's words are about a document compared with configured
		// amounts; here the rate is what the line is converted at.
		return ledger.Conversion{}, problem.Unprocessable("ledger.no_exchange_rate",
			fmt.Sprintf("No average exchange rate from %s to %s is valid on %s, the expense's date; an expense paid in another currency is converted "+
				"into the company's at that day's rate.", from, to, day.Format(time.DateOnly)),
			problem.FieldError{Field: field, Code: "no_exchange_rate", Message: "record the average rate into the company's currency first"})
	case err != nil:
		return ledger.Conversion{}, err
	case money.ParseRat(c.Rate).Sign() == 0:
		return ledger.Conversion{}, problem.Unprocessable("ledger.rate_not_recordable",
			fmt.Sprintf("The average rate from %s to %s on %s, the reciprocal of the recorded %s/%s rate, is zero to the 12 decimals a rate is kept with.",
				from, to, day.Format(time.DateOnly), to, from),
			problem.FieldError{Field: field, Code: "rate_not_recordable", Message: "record a " + from + "/" + to + " rate"})
	}
	x.conversions[key] = c
	return c, nil
}

// expenseGroup is the coded lines of a report, by index, that share a
// tax date (ExpenseLine.taxDay) and the currency they were paid in: one
// calculation of the tax their gross amounts hold. supplied says the
// lines name a date of supply of their own, another day than their
// expense's, so that their tax is converted at a rate read on it and not
// at the rate their gross was converted at.
type expenseGroup struct {
	day      time.Time
	currency string
	supplied bool
	lines    []int
}

// groupOf is the key and the head of the group a coded line belongs to;
// the keys sort as the tax dates (ISO), then the currency codes.
func groupOf(l ExpenseLine, company string) (string, expenseGroup) {
	paidIn, _ := l.paidIn(company)
	g := expenseGroup{day: l.taxDay(), currency: paidIn, supplied: l.SupplyDate != nil}
	return fmt.Sprintf("%s %s %t", g.day.Format(time.DateOnly), paidIn, g.supplied), g
}

// paidIn is the currency a line was paid in and its gross there: the
// company's and its amount unless it names another.
func (l ExpenseLine) paidIn(company string) (string, money.Minor) {
	if l.PaidCurrency == nil {
		return company, l.Amount
	}
	return *l.PaidCurrency, *l.PaidAmount
}

// taxConversionOf is how a group's tax is converted into the report's
// currency: at 1 for lines paid in it; for lines paid in another, at the
// rate type the company's tax settings name, valid on the lines' tax
// date (ADR-0049 §8), exactly: the unrounded tax is converted and
// rounded once, in the report's currency (tax.Conversion.Exact, As built
// V115b). For the average on the lines' own expense date that is the
// rate their gross was converted at when the report was entered, kept on
// them, so that a rate recorded since changes neither; lines naming
// another date of supply have their tax converted at the rate read on
// it, whatever the type, their gross staying at the expense date's.
// Without a rate of the type, 422 ledger.no_exchange_rate names the
// group's first line (a posting, whose request has none, drops the
// field: noRateAtPosting).
func (e *Endpoints) taxConversionOf(ctx context.Context, r ExpenseReport, g expenseGroup, rateType string) (*tax.Conversion, error) {
	first := r.Lines[g.lines[0]]
	switch {
	case g.currency == r.Currency:
		return &tax.Conversion{Rate: "1", FromExp: r.Exponent, ToExp: r.Exponent}, nil
	case rateType == "average" && !g.supplied:
		return &tax.Conversion{Rate: *first.ExchangeRate, FromExp: *first.PaidExponent, ToExp: r.Exponent, Exact: true}, nil
	}
	conv, err := e.taxConversion(ctx, g.currency, r.Currency, g.day, rateType)
	var p *problem.Problem
	if errors.As(err, &p) && p.Code == noRateCode {
		for k := range p.Errors {
			p.Errors[k].Field = fmt.Sprintf("lines[%d].amount.currency", g.lines[0])
		}
	}
	if err != nil {
		return nil, err
	}
	return &tax.Conversion{Rate: conv.Rate, FromExp: conv.FromExp, ToExp: conv.ToExp, Exact: true}, nil
}

// noRateAtPosting is the refusal of a report's posting, whose request
// has no lines: a missing rate of the tax settings' type (422
// ledger.no_exchange_rate) keeps its words, which name the type, the
// pair and the date, and names no field, where entering the report names
// the line's `amount.currency`.
func noRateAtPosting(err error) error {
	var p *problem.Problem
	if errors.As(err, &p) && p.Code == noRateCode {
		p.Errors = nil
	}
	return err
}

// inReportCurrency is the tax of a group as the report keeps and posts
// it, in the company's currency: each component's amounts its converted
// ones (tax.ComponentTax.Local), which for a group paid in the company's
// currency, converted at 1, are the amounts themselves, and which carry
// a receipt's tax stated in the company's currency (tax.Restate). The
// lines' bases follow from them (expenseCalculation.charge).
func inReportCurrency(res tax.Result) tax.Result {
	for j := range res.Lines {
		for k := range res.Lines[j].Components {
			res.Lines[j].Components[k].Amounts = res.Lines[j].Components[k].Local
		}
	}
	for k := range res.Items {
		res.Items[k].Amounts = res.Items[k].Local
	}
	return res
}

// charge sets the calculation's lines, in the coded lines' order, and
// the tax each is charged (tax.LineTax.Charged, the self-assessed
// aside). A line's base is its gross in the company's currency less that
// tax, so that the line's debit and its tax add up to the gross whatever
// rate type converted the tax and whatever its receipt stated: the
// expense takes the remainder. The converted components of a line paid
// in another currency are each in range but, at a rate type far from the
// average, need not add up to an amount: 422 payables.amount_too_large
// then, as for an invoice's tax.
func (c *expenseCalculation) charge(r ExpenseReport, lines map[int]tax.LineTax) error {
	for _, i := range c.coded {
		l := lines[i]
		charged, err := l.Charged()
		if err != nil {
			return calculationFailed(r.ID, err)
		}
		l.Base = r.Lines[i].Amount - charged // the tax is zero or more: no wrap
		c.lines, c.charged = append(c.lines, l), append(c.charged, charged)
	}
	return nil
}

// requireTaxBelowGross refuses a report a line of which holds, in the
// company's currency, as much tax as its gross or more (422
// payables.invalid_amount naming the line's amount): the tax of a line
// paid in another currency is converted at the tax settings' rate type
// and its gross at the average rate, and rates far apart, or a gross of
// a minor unit or two, leave nothing to post as the expense. A line paid
// in the company's currency never does: its tax is taken out of its
// gross.
func requireTaxBelowGross(r ExpenseReport, lines []ExpenseLine) error {
	for i, l := range lines {
		if l.TaxCode != nil && l.TaxAmount >= l.Amount {
			return problem.Unprocessable("payables.invalid_amount",
				fmt.Sprintf("Line %d's tax converts to %s %s, not less than its gross of %s %s: nothing is left to post as the expense.", l.LineNo, l.TaxAmount.Plain(r.Exponent), r.Currency, l.Amount.Plain(r.Exponent), r.Currency),
				problem.FieldError{Field: fmt.Sprintf("lines[%d].amount.amount", i), Code: "tax_not_below_amount", Message: "an amount above its tax"})
		}
	}
	return nil
}
