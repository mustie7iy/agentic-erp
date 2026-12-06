package procurement

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
)

// TestComparedOutOfRange: a quotation whose amount or total, converted
// into the company's currency at a rate far from 1, leaves the range of
// an amount is refused rather than ranked on a wrong figure (T82k): an
// item's amount, and a total of two items each in range.
func TestComparedOutOfRange(t *testing.T) {
	f := fx{Currency: "EUR", Exponent: 2, rates: map[string]ledger.Conversion{
		"USD": {From: "USD", To: "EUR", Rate: "1000000", FromExp: 2, ToExp: 2},
	}}
	r := RFQ{Items: []Item{{No: 1, Quantity: "1", Unit: "EA"}, {No: 2, Quantity: "1", Unit: "EA"}}}
	for name, prices := range map[string][]QuotedPrice{
		"an item's amount": {{RFQItemNo: 1, UnitPrice: 10_000_000_000_000, PriceUnit: 1}},
		"the total":        {{RFQItemNo: 1, UnitPrice: 6_000_000_000_000, PriceUnit: 1}, {RFQItemNo: 2, UnitPrice: 6_000_000_000_000, PriceUnit: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			q := &Quotation{ID: uuid.New(), Currency: "USD", Exponent: 2, ValidUntil: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), Prices: prices}
			if _, err := compared(r, RFQSupplier{}, q, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), f); err == nil {
				t.Errorf("compared: got no error, want the conversion out of range")
			}
		})
	}
}
