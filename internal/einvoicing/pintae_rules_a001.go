package einvoicing

import (
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// The rules of PINT AE Billing 1.0.4 (PDK 1.4.4, read 3 Dec 2026) the
// format met only after A001 (ADR-0061 As built A001, its rule table):
// each message names the rule's id, as the rule-by-rule test reads it.

// rateForm is BTAE-04's form: digits with at most six decimals
// (IBR-002-AE's pattern).
var rateForm = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,6})?$`)

// aeTRN is the form of a UAE party's VAT identifier: 15 digits, starting
// with 1 and ending with 03 (IBR-132-AE).
var aeTRN = regexp.MustCompile(`^1[0-9]{12}03$`)

// maxDecimals is the most decimals PINT AE's amounts have (IBR-091,
// IBR-123, IBR-124, IBR-125; the IBR-CO rules round to two).
const maxDecimals = 2

// slackCents is ALIGNED-IBRP-S-09's tolerance, 0.02, in cents.
const slackCents = 2

// standardRate is the one rate of standard-rated VAT (IBR-190-AE).
var standardRate = big.NewRat(5, 1)

// uuidRule checks BTAE-07, the document's unique identifier (IBR-193-AE).
func uuidRule(d Document) []string {
	if strings.TrimSpace(d.UUID) == "" {
		return []string{"the document's unique identifier (BTAE-07) is missing (IBR-193-AE)"}
	}
	return nil
}

// currencyDecimals checks that the document's currency has at most two
// decimals, as PINT AE's totals do (IBR-091, IBR-123, IBR-124, IBR-125).
func currencyDecimals(d Document) []string {
	if d.Exponent > maxDecimals {
		return []string{fmt.Sprintf("amounts in %s have %d decimals; PINT AE's have at most 2 (IBR-091, IBR-123, IBR-124, IBR-125)",
			d.Currency, d.Exponent)}
	}
	return nil
}

// dueDate checks the payment due date (IBT-009) of an invoice with an
// amount due (IBR-127-AE): a credit note (381, 81) and a deemed supply
// (BTAE-02's second flag) need none.
func dueDate(d Document) []string {
	creditNote := d.TypeCode == TypeTaxCreditNote || d.TypeCode == TypeCommercialCreditNote
	deemed := flagsForm.MatchString(d.TransactionType) && d.TransactionType[1] == '1'
	if creditNote || deemed || d.Payable <= 0 || d.DueDate != nil {
		return nil
	}
	return []string{"an invoice with an amount due states its payment due date (IBT-009, IBR-127-AE)"}
}

// paymentAccount checks that a credit transfer names the account it pays
// into (IBT-084, IBR-192-AE).
func paymentAccount(d Document) []string {
	if d.PaymentMeans == creditTransfer && strings.TrimSpace(d.PaymentAccount) == "" {
		return []string{"a credit transfer names the account it pays into (IBT-084, IBR-192-AE): configure the IBAN of the company's main house bank"}
	}
	return nil
}

// exchangeRate checks the currency exchange rate of a document not in AED:
// stated (IBR-159-AE), from the document's currency to the tax accounting
// currency (IBR-153-AE), with at most six decimals (IBR-002-AE).
func exchangeRate(d Document) []string {
	x := d.Exchange
	switch {
	case d.Currency == accountingCurrency:
		return nil
	case x == nil:
		return []string{"a document not in AED states its currency exchange rate (BTAE-04, IBR-159-AE): its posting's rate is not known"}
	case x.Source != d.Currency || x.Target != d.TaxCurrency:
		return []string{fmt.Sprintf("the exchange rate is from %s to %s, not from the document's currency to the tax accounting currency (IBR-153-AE)",
			quoted(x.Source), quoted(x.Target))}
	case !rateForm.MatchString(x.Rate):
		return []string{fmt.Sprintf("the exchange rate %s is not a decimal of at most six places (IBR-002-AE)", quoted(x.Rate))}
	}
	return nil
}

// accountingTotalRule checks that a document not in AED states its total
// with VAT in AED (BTAE-20, IBR-175-AE).
func accountingTotalRule(d Document) []string {
	if d.Currency != accountingCurrency && d.AccountingTotal == nil {
		return []string{"a document not in AED states its total with VAT in AED (BTAE-20, IBR-175-AE)"}
	}
	return nil
}

// lineVATInAED checks each line's VAT in AED (BTAE-08): stated on a line
// that is not exempt (IBR-104-AE), on none that is (IBR-163-AE), and zero on
// a zero-rated or reverse-charge line (IBR-165-AE, IBR-162-AE).
func lineVATInAED(d Document) []string {
	var out []string
	for i, l := range d.Lines {
		at := fmt.Sprintf("line %d: ", i+1)
		switch {
		case l.Category == "E" && l.AccountingTax != nil:
			out = append(out, at+"an exempt line states no VAT in AED (BTAE-08, IBR-163-AE)")
		case l.Category != "E" && l.AccountingTax == nil:
			out = append(out, at+"its VAT in AED (BTAE-08) is not stated (IBR-104-AE): its tax code has no posted local amounts")
		case l.Category == "Z" && *l.AccountingTax != 0:
			out = append(out, at+"a zero-rated line's VAT in AED (BTAE-08) is zero (IBR-165-AE)")
		case l.Category == "AE" && *l.AccountingTax != 0:
			out = append(out, at+"a reverse-charge line's VAT in AED (BTAE-08) is zero (IBR-162-AE)")
		}
	}
	return out
}

// lineAmountInAED checks that each line states its amount with VAT in AED
// (BTAE-10, IBR-194-AE; with BTAE-08, IBR-104-AE).
func lineAmountInAED(d Document) []string {
	var out []string
	for i, l := range d.Lines {
		if l.AccountingAmount == nil {
			out = append(out, fmt.Sprintf("line %d: its amount with VAT in AED (BTAE-10) is not stated (IBR-194-AE, IBR-104-AE): "+
				"its tax code has no posted local amounts", i+1))
		}
	}
	return out
}

// prices checks each line's price details (IBG-29): a base quantity and a
// gross price (IBR-126-AE), the base quantity above zero (IBR-087) in the
// line's unit (IBR-088), the gross price not negative (IBR-028) and less
// the discount the net price (ALIGNED-IBRP-004), and the net amount the
// quantity at the price per base quantity, to the cent (IBR-147-AE).
func prices(d Document) []string {
	var out []string
	for i, l := range d.Lines {
		at := fmt.Sprintf("line %d: ", i+1)
		if l.BaseQuantity == "" || l.GrossPrice == nil {
			out = append(out, at+"its price states no base quantity (IBT-149) or gross price (IBT-148) (IBR-126-AE)")
			continue
		}
		out = append(out, priceDetails(l, d.Exponent, at)...)
	}
	return out
}

// priceDetails checks one line's base quantity and gross price, given.
func priceDetails(l Line, exp int, at string) []string {
	var out []string
	if money.PositiveQuantity(l.BaseQuantity) != nil {
		return []string{at + "its price's base quantity (IBT-149) is not a number above zero (IBR-087)"}
	}
	if l.BaseUnit != "" && l.BaseUnit != l.Unit {
		out = append(out, at+"its price's base quantity is in "+quoted(l.BaseUnit)+", not the line's unit (IBT-150, IBR-088)")
	}
	if *l.GrossPrice < 0 {
		out = append(out, at+"its gross price (IBT-148) is below zero (IBR-028)")
	}
	net, gross, discount := money.Rat(l.Price, exp), money.Rat(*l.GrossPrice, exp), money.Rat(l.PriceDiscount, exp)
	if net.Cmp(new(big.Rat).Sub(gross, discount)) != 0 {
		out = append(out, at+"its net price (IBT-146) is not its gross price less its price discount (ALIGNED-IBRP-004)")
	}
	qty, errQty := money.ParseDecimalRat(l.Quantity)
	base, _ := money.ParseDecimalRat(l.BaseQuantity) // a number above zero, checked above
	if errQty == nil && !sameCents(money.Rat(l.Net, exp), new(big.Rat).Quo(new(big.Rat).Mul(qty, net), base)) {
		out = append(out, at+"its net amount (IBT-131) is not its quantity at its net price per base quantity (IBR-147-AE)")
	}
	return out
}

// sameCents reports whether two amounts round to the same cents (to two
// decimals, halves away from zero, as the IBR-CO rules round).
func sameCents(a, b *big.Rat) bool {
	x, errA := money.Round(a, maxDecimals)
	y, errB := money.Round(b, maxDecimals)
	return errA == nil && errB == nil && x == y
}

// standardSubtotal checks a standard-rated subtotal's VAT against its
// taxable amount at its rate: within 0.02 of it rounded to the cent
// (ALIGNED-IBRP-S-09; its u:slack of 0.02, which the rule's test names, is
// read as a tolerance either way, from memory of the Schematron's
// function).
func standardSubtotal(s Subtotal, exp int) bool {
	rate, err := money.ParseDecimalRat(s.Percent)
	if err != nil {
		return false
	}
	want, errWant := money.Round(new(big.Rat).Quo(new(big.Rat).Mul(money.Rat(s.Taxable.Abs(), exp), rate), big.NewRat(100, 1)), maxDecimals)
	got, errGot := money.Round(money.Rat(s.Tax.Abs(), exp), maxDecimals)
	if errWant != nil || errGot != nil {
		return false
	}
	diff, err := money.Diff(got, want)
	return err == nil && diff.Abs() <= slackCents
}

// creditReasonCode checks a credit note's reason code against PINT AE's
// list (IBR-001-AE).
func creditReasonCode(r *Reason) []string {
	if r == nil || r.Code == "" || slices.Contains(CreditReasons, r.Code) {
		return nil
	}
	return []string{fmt.Sprintf("the credit note's reason code %q is not one of %s (IBR-001-AE)", r.Code, strings.Join(CreditReasons, ", "))}
}
