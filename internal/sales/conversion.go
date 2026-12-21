package sales

import (
	"context"
	"fmt"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
)

// A list price converted into the document's currency (V274; ADR-0067,
// As built V274). An item priced from the price records takes the record
// in the document's currency, as before; a document in another currency
// than its company's, whose item key has no such record, takes the record
// in the company's currency (the company's price list) converted into the
// document's at the ledger's average rate valid on the day the item is
// priced, the document's pricing date (V275), else its date: the rate
// type and day a posting of the document and the conversion of a foreign
// quotation take (ADR-0005; ADR-0069 As built T82k). The record's unit
// price is converted once, rounded half away from zero to the document
// currency's minor unit (ledger.Conversion), and the item is then priced
// as if the converted price were the record's: quantity × price ÷ price
// unit, its discounts and fixed amounts after it. The item keeps what was
// converted (PriceConversion). A record in a third currency is not
// converted, and neither are fixed amounts and scales by value, which stay
// in the currency they were recorded in.

// PriceRateType is the rate type a list price is converted at: the
// ledger's average rate.
const PriceRateType = "average"

// PriceConversion is how an item's price was converted from a record in
// another currency (V274): the record's unit price in minor units of its
// Currency, whose minor-unit digits are Exponent, the rate type, the
// rate (units of the document's currency per unit of the record's, as the
// ledger shows it) and the first day it is valid.
type PriceConversion struct {
	Currency  string      `json:"currency"`
	Exponent  int         `json:"exponent"`
	UnitPrice money.Minor `json:"unit_price"`
	RateType  string      `json:"rate_type"`
	Rate      string      `json:"rate"`
	ValidFrom time.Time   `json:"valid_from"`
}

// Rates are the ledger's exchange rates as pricing and credit read them
// (ledger context): the conversion at the average rate, which refuses a
// missing rate, and the conversion at a rate type's latest rate, which
// says whether there is one.
type Rates interface {
	Conversion(ctx context.Context, from, to string, date time.Time) (ledger.Conversion, error)
	OfType(ctx context.Context, rateType, from, to string, date time.Time) (ledger.Conversion, bool, error)
}

// sameConversion says whether two items' prices were converted alike (two
// not converted are), the days compared as instants, whatever their zone.
func sameConversion(a, b *PriceConversion) bool {
	if a == nil || b == nil {
		return a == b
	}
	x, y := *a, *b
	x.ValidFrom, y.ValidFrom = time.Time{}, time.Time{}
	return x == y && a.ValidFrom.Equal(b.ValidFrom)
}

// converted is p, priced from a record in the company's currency, with its
// unit price converted into the document's (PriceConversion): refused
// without an average rate on the day (422 sales.no_exchange_rate naming
// field, the pair and the day in its detail), and when the converted price
// is out of range (sales.amount_too_large).
func converted(ctx context.Context, doc document, p priced, field string) (priced, error) {
	from := doc.le.LocalCurrency
	c, found, err := doc.rates.OfType(ctx, PriceRateType, from, doc.currency, doc.date)
	if err != nil {
		return priced{}, fmt.Errorf("sales: rate from %s to %s on %s: %w", from, doc.currency, doc.date.Format(time.DateOnly), err)
	}
	if !found {
		return priced{}, problem.Invalid("sales.no_exchange_rate", field, fmt.Sprintf(
			"The price is recorded in %s, the company's currency, and no average exchange rate from %s to %s is valid on %s to convert it into the document's; record one or give the item a unit price.",
			from, from, doc.currency, doc.date.Format(time.DateOnly)))
	}
	unit, err := c.Convert(p.UnitPrice)
	if err != nil { // money.Convert's only error is the range
		return priced{}, errTooLarge()
	}
	p.conversion = &PriceConversion{Currency: from, Exponent: c.FromExp, UnitPrice: p.UnitPrice, RateType: PriceRateType, Rate: c.Rate,
		ValidFrom: c.ValidFrom}
	p.UnitPrice = unit
	return p, nil
}
