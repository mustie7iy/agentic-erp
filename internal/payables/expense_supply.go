package payables

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/currency"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/tax"
)

// An expense line's country of supply, date of supply and receipt tax
// (ADR-0074 As built V115b; ADR-0049 §6 and §8). The currency a line was
// paid in does not say whose tax its receipt shows, so a line names the
// country the supply was made in, the company's unless it says another,
// and a tax code of the company is refused on a supply elsewhere. The
// date of supply, the expense date unless the line names another, is the
// line's tax date. The tax a receipt shows, per component of the line's
// code, is held to the calculated tax within the company's tolerance and
// then posted in its place, as a supplier invoice's stated tax is. The
// tax rules here follow the product owner's research of 2026-12-25 and
// are not signed by the tax specialist.

// ReceiptTaxInput is the tax a receipt shows for one component of the
// line's tax code, as a client sends it.
type ReceiptTaxInput struct {
	Component string
	Amount    Amount
}

// regionOfSupply is an ISO 3166-2 subdivision code
// (expense_report_line_supply_region).
var regionOfSupply = regexp.MustCompile(`^[A-Z]{2}-[A-Z0-9]{1,3}$`)

// taxDay is the line's tax date: its date of supply, which is its
// expense date unless it names another.
func (l ExpenseLine) taxDay() time.Time {
	if l.SupplyDate != nil {
		return l.SupplyDate.Time
	}
	return l.ExpenseDate.Time
}

// country is the country the line's supply was made in: the one it
// names, else the company's.
func (l ExpenseLine) country(company string) string {
	if l.SupplyCountry != nil {
		return *l.SupplyCountry
	}
	return company
}

// supplied sets where and when the line's supply was made. Its country
// is one the platform knows (422 payables.unknown_country), the
// company's when none is named; a region is a subdivision of that
// country in ISO 3166-2's form (422 payables.invalid_supply_region); a
// tax code, which is a code of the company's country, is refused on a
// supply elsewhere, whatever currency it was paid in (422
// payables.tax_code_foreign_supply naming the tax code); and a date of
// supply is not after the company's date today (422
// payables.supply_date_in_future). The line keeps a country only when it
// is another than the company's or has a region, and a date only when it
// is another than the expense's: what it does not keep reads as the
// default.
func (x expenseEntry) supplied(v *invoiceCheck, in ExpenseLineInput, field string, line *ExpenseLine) error {
	home := x.le.CountryCode
	country := home
	if in.SupplyCountry != nil {
		country = *in.SupplyCountry
		if err := x.knownCountry(v, country, field+".supply_country"); err != nil {
			return err
		}
	}
	if r := in.SupplyRegion; r != nil && (!regionOfSupply.MatchString(*r) || !strings.HasPrefix(*r, country+"-")) {
		return problem.Invalid("payables.invalid_supply_region", field+".supply_region",
			"A region of supply is a subdivision of the country of supply, "+country+": an ISO 3166-2 code ("+country+"-…).")
	}
	if in.TaxCode != nil && country != home {
		return problem.Invalid("payables.tax_code_foreign_supply", field+".tax_code", fmt.Sprintf("Tax code %s is a code of the company's country, %s; "+
			"the line's supply was made in %s. A supply in another country takes no tax code: its whole amount is the expense.", *in.TaxCode, home, country))
	}
	if d := in.SupplyDate; d != nil {
		if d.After(x.day) {
			return problem.Invalid("payables.supply_date_in_future", field+".supply_date",
				"A date of supply is on or before the company's date today, "+x.day.Format(time.DateOnly)+".")
		}
		if !d.Equal(in.ExpenseDate) {
			line.SupplyDate = &partner.Date{Time: *d}
		}
	}
	if country != home || in.SupplyRegion != nil {
		line.SupplyCountry, line.SupplyRegion = &country, in.SupplyRegion
	}
	return nil
}

// knownCountry refuses a country the platform does not know (422
// payables.unknown_country naming the field), read once per report.
func (x expenseEntry) knownCountry(v *invoiceCheck, code, field string) error {
	known, read := x.countries[code]
	if !read {
		if err := v.tx.QueryRow(v.ctx, `SELECT EXISTS (SELECT FROM ref.country WHERE code = $1)`, code).Scan(&known); err != nil {
			return fmt.Errorf("payables: country of supply %s: %w", code, err)
		}
		x.countries[code] = known
	}
	if !known {
		return problem.Invalid("payables.unknown_country", field, "The country of supply "+code+" is not known.")
	}
	return nil
}

// receiptTax sets the tax the line's receipt shows, as entered: only on
// a line with a tax code, every amount zero or more and in one currency,
// the one the line was paid in or the company's, each component named
// once (422 payables.invalid_receipt_tax naming the entry). That the
// components are the ones the code charges, and how far each amount may
// be from the calculated tax, is checked with the calculation
// (receiptStated), which reads the code.
func (x expenseEntry) receiptTax(in ExpenseLineInput, field string, line *ExpenseLine) error {
	if len(in.ReceiptTax) == 0 {
		return nil
	}
	field += ".receipt_tax"
	if in.TaxCode == nil {
		return problem.Invalid("payables.invalid_receipt_tax", field, "A receipt's tax is stated for a line with a tax code; without one the line holds no tax.")
	}
	stated := in.ReceiptTax[0].Amount.Currency
	paid, _ := line.paidIn(x.le.LocalCurrency)
	exp := x.exp
	switch {
	case stated != paid && stated != x.le.LocalCurrency:
		return problem.Invalid("payables.invalid_receipt_tax", field+"[0].amount.currency", fmt.Sprintf("A receipt's tax is stated in the currency the line "+
			"was paid in, %s, or in the company's, %s.", paid, x.le.LocalCurrency))
	case stated != x.le.LocalCurrency:
		exp = *line.PaidExponent
	}
	for k, t := range in.ReceiptTax {
		at := fmt.Sprintf("%s[%d]", field, k)
		if t.Amount.Currency != stated {
			return problem.Invalid("payables.invalid_receipt_tax", at+".amount.currency", "A receipt's tax is stated in one currency, "+stated+", for every component.")
		}
		if slices.Contains(line.ReceiptTaxComponents, t.Component) {
			return problem.Invalid("payables.invalid_receipt_tax", at+".component", "Component "+t.Component+" is stated once.")
		}
		amount, err := currency.ParseAmount(t.Amount.Value, stated, exp, at+".amount.amount")
		if err != nil {
			return err
		}
		if amount < 0 {
			return problem.Invalid("payables.invalid_receipt_tax", at+".amount.amount", "A receipt's tax is zero or more.")
		}
		line.ReceiptTaxComponents, line.ReceiptTaxAmounts = append(line.ReceiptTaxComponents, t.Component), append(line.ReceiptTaxAmounts, amount)
	}
	line.ReceiptTaxCurrency = &stated
	return nil
}

// receiptStated is the tax the receipts of a group's lines state, for the
// calculator to put in the calculated tax's place (tax.Restate): res is
// the group's calculated tax, its lines in the group's order. A line that
// states its receipt's tax states it for every component its code
// charges and no other (422 payables.invalid_receipt_tax), each within
// the company's tolerance of the calculated tax of the component, in the
// currency stated (ADR-0049 §6: units minor units per code, a line having
// one code: each of its components is held to them, and so is their
// sum; beyond it 422
// payables.tax_mismatch naming both figures). A tax stated in the
// report's currency on a line paid in another is the receipt's own
// figure in the company's currency: it is compared with the calculated
// tax converted, and kept as stated, not converted.
func receiptStated(r ExpenseReport, g expenseGroup, res tax.Result, units int) ([]tax.StatedTax, error) {
	var out []tax.StatedTax
	for j, i := range g.lines {
		if r.Lines[i].ReceiptTaxCurrency == nil {
			continue
		}
		stated, err := lineStated(r, i, g, res.Lines[j].Components, units)
		if err != nil {
			return nil, err
		}
		for _, s := range stated {
			s.Line = j
			out = append(out, s)
		}
	}
	return out, nil
}

// lineStated is receiptStated for line i of the report, a line of the
// group that states its receipt's tax, whose calculated components are
// given; the stated taxes' line is the caller's to set.
func lineStated(r ExpenseReport, i int, g expenseGroup, components []tax.ComponentTax, units int) ([]tax.StatedTax, error) {
	l := r.Lines[i]
	local := *l.ReceiptTaxCurrency != g.currency
	field := fmt.Sprintf("lines[%d].receipt_tax", i)
	for _, c := range components {
		if onReceipt(c) && !slices.Contains(l.ReceiptTaxComponents, c.Key) {
			return nil, problem.Invalid("payables.invalid_receipt_tax", field, fmt.Sprintf("Tax code %s charges %s, which the receipt's tax does not state: "+
				"a receipt's tax is stated for every component of the code.", *l.TaxCode, c.Key))
		}
	}
	out := make([]tax.StatedTax, len(l.ReceiptTaxComponents))
	var statedAll, calculatedAll money.Minor
	for k, key := range l.ReceiptTaxComponents {
		at := slices.IndexFunc(components, func(c tax.ComponentTax) bool { return c.Key == key && onReceipt(c) })
		if at < 0 {
			return nil, problem.Invalid("payables.invalid_receipt_tax", fmt.Sprintf("%s[%d].component", field, k),
				fmt.Sprintf("Tax code %s charges no component %s on the line's tax date %s.", *l.TaxCode, key, g.day.Format(time.DateOnly)))
		}
		calculated := components[at].Tax
		if local {
			calculated = components[at].Local.Tax
		}
		// Both are zero or more (a line's gross is above zero), so their
		// difference is an amount.
		stated := l.ReceiptTaxAmounts[k]
		if (stated - calculated).Abs() > money.Minor(units) {
			return nil, receiptMismatch(r, l, fmt.Sprintf("%s[%d].amount.amount", field, k), key, stated, calculated)
		}
		// Neither sum leaves an amount's range: the calculated taxes are
		// the components of one line's tax, ten at most, each in range,
		// and each stated one is within the company's tolerance of its
		// calculated one, a hundred minor units at most.
		statedAll, calculatedAll = statedAll+stated, calculatedAll+calculated
		out[k] = tax.StatedTax{Key: key, Tax: stated, Local: local}
	}
	// The tolerance is the code's (ADR-0049 §6), not each component's:
	// components each a unit above would otherwise add up beyond it.
	if (statedAll - calculatedAll).Abs() > money.Minor(units) {
		return nil, receiptMismatch(r, l, field, "tax in all", statedAll, calculatedAll)
	}
	return out, nil
}

// withReceiptTax is a group's calculated tax with the tax its lines'
// receipts state in its place (receiptStated, tax.Restate), in the
// report's currency (inReportCurrency). Stated amounts that add up out of
// range are refused as a tax out of range is (422
// payables.amount_too_large); within the company's tolerance of a
// calculated tax that was in range they do not, the tolerance being a
// hundred minor units at most.
func withReceiptTax(r ExpenseReport, g expenseGroup, doc tax.Document, res tax.Result, units int) (tax.Result, error) {
	stated, err := receiptStated(r, g, res, units)
	if err != nil {
		return tax.Result{}, err
	}
	if len(stated) > 0 {
		if res, err = tax.Restate(doc, res, stated); err != nil {
			return tax.Result{}, calculationFailed(r.ID, err)
		}
	}
	return inReportCurrency(res), nil
}

// onReceipt is whether the supplier charges the component: every one but a
// self-assessed pair's, which a receipt does not show.
func onReceipt(c tax.ComponentTax) bool {
	return c.AccountKey != tax.KeySelfInput && c.AccountKey != tax.KeySelfOutput
}

// receiptMismatch refuses a line whose receipt states a tax beyond the
// company's tolerance of the calculated one (422 payables.tax_mismatch,
// as a supplier invoice's, ADR-0049 §6), naming both figures in the
// currency stated.
func receiptMismatch(r ExpenseReport, l ExpenseLine, field, key string, stated, calculated money.Minor) error {
	exp := r.Exponent
	if *l.ReceiptTaxCurrency != r.Currency {
		exp = *l.PaidExponent
	}
	return problem.Unprocessable("payables.tax_mismatch", fmt.Sprintf("Line %d's receipt states %s of %s %s; the tax calculated at tax code %s's rate on %s is %s %s, "+
		"beyond the company's tolerance. A receipt that holds more than the taxed amount (a tip) is entered as two lines, the part without tax without a tax code.",
		l.LineNo, key, stated.Plain(exp), *l.ReceiptTaxCurrency, *l.TaxCode, l.taxDay().Format(time.DateOnly), calculated.Plain(exp), *l.ReceiptTaxCurrency),
		problem.FieldError{Field: field, Code: "tax_mismatch", Message: "the tax the code's rate gives: " + calculated.Plain(exp)})
}

// expenseWarnings are what a person should check on a line (the
// representation's warnings, never refusals): a line paid in another
// currency that carries a tax code of the company, whose receipt should
// show the tax of the company's country, which the currency does not
// say.
func expenseWarnings(l ExpenseLine) []ExpenseWarning {
	if l.TaxCode == nil || l.PaidCurrency == nil {
		return nil
	}
	return []ExpenseWarning{{Code: "tax_code_in_foreign_currency", Message: fmt.Sprintf("The line was paid in %s and carries tax code %s: "+
		"check that its receipt shows the tax of the country of supply.", *l.PaidCurrency, *l.TaxCode)}}
}

// ExpenseWarning is a warning on an expense line.
type ExpenseWarning struct{ Code, Message string }
