package procurement

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/ledger"
	"github.com/mustie7iy/agentic-erp/internal/materials"
	"github.com/mustie7iy/agentic-erp/internal/money"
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

// TestConvertFailures: a conversion whose rate cannot be read, and one
// whose result leaves the range of an amount, fail the comparison rather
// than show a wrong figure: a quotation's prices (T82k), a reference
// price, the best contract among references and either kind of reference
// of an RFQ item (T82l).
func TestConvertFailures(t *testing.T) {
	material := uuid.New()
	m := materials.Material{BaseUnit: "EA"}
	bad := fx{Currency: "EUR", Exponent: 2, rates: map[string]ledger.Conversion{"USD": {From: "USD", To: "EUR", Rate: "x", FromExp: 2, ToExp: 2}}}
	huge := fx{Currency: "EUR", Exponent: 2, rates: map[string]ledger.Conversion{"USD": {From: "USD", To: "EUR", Rate: "1000000000", FromExp: 2, ToExp: 2}}}
	price := RefPrice{Currency: "USD", Exponent: 2, UnitPrice: 10_000_000_000_000, PriceUnit: 1, Unit: "EA"}
	it := Item{No: 1, MaterialID: &material, Unit: "EA"}
	r := RFQ{Currency: "EUR", Items: []Item{it}}
	for name, f := range map[string]fx{"a rate that cannot be read": bad, "out of range": huge} {
		t.Run(name, func(t *testing.T) {
			if _, err := price.convert(m, "EA", f); err == nil {
				t.Errorf("a reference price: got no error, want one")
			}
			if _, _, err := bestContract([]ContractPrice{{RefPrice: price}}, m, it, "EUR", f); err == nil {
				t.Errorf("the best contract: got no error, want one")
			}
			refs := References{Last: map[int32]LastPurchase{}, Contract: map[int32]ContractPrice{}}
			if err := refs.convert(r, map[uuid.UUID]LastPurchase{material: {RefPrice: price}}, nil, nil, f); err == nil {
				t.Errorf("a last purchase price: got no error, want one")
			}
			if err := refs.convert(r, nil, map[uuid.UUID][]ContractPrice{material: {{RefPrice: price}}}, nil, f); err == nil {
				t.Errorf("a contract price: got no error, want one")
			}
		})
	}
	t.Run("a quotation's price at a rate that cannot be read", func(t *testing.T) {
		c := Compared{Priced: []Item{{No: 1, UnitPrice: 100, PriceUnit: 1}}, Amounts: []money.Minor{100}}
		if err := c.convert(bad.rates["USD"]); err == nil {
			t.Errorf("got no error, want one")
		}
	})
}

// TestUnitFactor: a reference in the RFQ item's unit needs no unit of the
// material; between two units each must be one of its units, the RFQ
// item's as well as the reference's (T82l).
func TestUnitFactor(t *testing.T) {
	m := materials.Material{BaseUnit: "EA", Units: []materials.Unit{{Code: "BOX", Numerator: 20, Denominator: 1}}}
	for name, c := range map[string]struct {
		from, to, want string
	}{
		"the same unit":                {"L", "L", "1"},
		"a box in each":                {"BOX", "EA", "1/20"},
		"each in boxes":                {"EA", "BOX", "20"},
		"a reference not in its units": {"L", "EA", "none"},
		"an RFQ item not in its units": {"EA", "L", "none"},
	} {
		t.Run(name, func(t *testing.T) {
			got := "none"
			if f, ok := unitFactor(m, c.from, c.to); ok {
				got = f.RatString()
			}
			if got != c.want {
				t.Errorf("unitFactor(%s, %s): got %s, want %s", c.from, c.to, got, c.want)
			}
		})
	}
}
