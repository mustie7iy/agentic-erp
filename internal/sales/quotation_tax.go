package sales

import (
	"context"
	"errors"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// The output tax shown on a quotation (V244; ADR-0067, As built V244). It
// is no tax rule of its own: the items' output tax is the one a sales
// order's value with its tax is calculated with for the customer's credit
// (valuation, ADR-0066 As built T77b), the calculator's (internal/tax) over
// the items that carry a tax code, rounded as the company's tax settings
// say, which is how receivables calculates an invoice's (ADR-0063 §4). It
// is calculated on the day the quotation's items are priced and their tax
// codes checked: its pricing date (V275), else its date, so a quotation
// is never checked on one day and taxed on another (review:batch145; a
// default, to be confirmed by the tax adviser). The invoice calculates
// its tax again on its own tax date (V294): the quotation shows what the
// codes give on the day it was priced.

// quotationTax is the output tax of a quotation's items on the date, the
// day they are priced and their codes checked, in its currency: its
// value with its tax less its net value. A value too
// large for an amount is refused (422 sales.amount_too_large naming
// items); a tax code that is no output code of the company on the date
// (422 sales.unknown_tax_code) names the quotation and the item.
func (e *Endpoints) quotationTax(ctx context.Context, le tenancy.Entity, number string, date time.Time, currency string, items []Item,
	net money.Minor) (money.Minor, error) {
	v, err := e.valuation(ctx, le)
	if err != nil {
		return 0, err
	}
	lines := make([]openLine, len(items))
	for i, it := range items {
		lines[i] = openLine{ItemNo: it.ItemNo, Net: it.Net, TaxCode: it.TaxCode}
	}
	gross, err := v.gross(ctx, openOrder{Number: number, Date: date, TaxDate: date, Currency: currency, Lines: lines, Kind: "quotation"})
	if errors.Is(err, money.ErrOverflow) {
		return 0, errTooLarge()
	}
	if err != nil {
		return 0, err
	}
	return gross - net, nil
}
