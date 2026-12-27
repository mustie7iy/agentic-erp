package tax_test

import (
	"errors"
	"math"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/money"
	"github.com/mustie7iy/agentic-erp/internal/tax"
)

// inclusive is doc with its amounts grosses.
func inclusive(date string, amounts ...any) tax.Document {
	d := doc(date, amounts...)
	d.Inclusive = true
	return d
}

// TestExactConversion: a gross of 1.00 USD holds 4.76… cents of VAT at
// 5%. Converted at 3.6725 from the rounded 5 cents it is 18 fils, rounded
// twice; converted exactly it is 17.49, so 17 fils, rounded once, and the
// base takes the rest of what the gross converts to. A partly recoverable
// code recovers its share of the local tax; a self-assessed pair, taken
// on the rounded bases, is converted as ever.
func TestExactConversion(t *testing.T) {
	d := inclusive("2026-03-01", 100, "V5")
	d.Currency, d.Local = "USD", &tax.Conversion{Rate: "3.6725", FromExp: 2, ToExp: 2}
	twice, err := tax.Calculate(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := twice.Items[0].Local, (tax.Amounts{Base: 349, Tax: 18, Recoverable: 18}); got != want {
		t.Errorf("rounded in USD, then converted: got %+v, want %+v", got, want)
	}
	d.Local.Exact = true
	once, err := tax.Calculate(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := once.Items[0].Local, (tax.Amounts{Base: 350, Tax: 17, Recoverable: 17}); got != want {
		t.Errorf("converted exactly, rounded once: got %+v, want %+v", got, want)
	}
	if got, want := once.Items[0].Amounts, (tax.Amounts{Base: 95, Tax: 5, Recoverable: 5}); got != want {
		t.Errorf("the amounts in USD: got %+v, want %+v", got, want)
	}
	// 1 cent at 5%, half recoverable: nothing in USD, 0.0476… × 367.25 =
	// 17.49 in a local currency of the same digits at a rate a hundred
	// times larger, of which half is recovered.
	half := inclusive("2026-03-01", 1, "IM")
	half.Local = &tax.Conversion{Rate: "367.25", FromExp: 2, ToExp: 2, Exact: true}
	r, err := tax.Calculate(half)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := r.Items[0].Local, (tax.Amounts{Base: 350, Tax: 17, Recoverable: 9, NonRecoverable: 8}); got != want {
		t.Errorf("half recoverable: got %+v, want %+v", got, want)
	}
	if got := r.Items[0].Tax; got != 0 {
		t.Errorf("the tax in the document's currency: got %d, want 0", got)
	}
	self := doc("2026-03-01", 1000, "RC")
	self.Local = &tax.Conversion{Rate: "3.6725", FromExp: 2, ToExp: 2, Exact: true}
	if r, err = tax.Calculate(self); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Items[1].Local, (tax.Amounts{Base: 3673, Tax: 184, Recoverable: 184}); got != want {
		t.Errorf("self-assessed input: got %+v, want %+v", got, want)
	}
}

// TestRestate: a receipt's stated tax takes the calculated tax's place on
// its line and component, the recoverable part the code's share of it,
// never more than stated; the items are their lines' sums again and the
// bases stay as calculated.
func TestRestate(t *testing.T) {
	d := inclusive("2026-03-01", 11498, "IQ", 11498, "IQ", 105, "IM")
	r, err := tax.Calculate(d)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := items(r), "IQ gst 5: 20001 1000 1000/0; IQ qst 9.975: 20001 1995 1995/0; IM gst 5: 100 5 3/2"; got != want {
		t.Fatalf("calculated: got %s, want %s", got, want)
	}
	s, err := tax.Restate(d, r, []tax.StatedTax{{Line: 1, Key: "gst", Tax: 501}, {Line: 2, Key: "gst", Tax: 7}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := items(s), "IQ gst 5: 20001 1001 1001/0; IQ qst 9.975: 20001 1995 1995/0; IM gst 5: 100 7 4/3"; got != want {
		t.Errorf("restated: got %s, want %s", got, want)
	}
	if got, want := lineTax(r), "10000[500 998] 10001[500 997] 100[5]"; got != want {
		t.Errorf("the calculated result is left as it was: got %s, want %s", got, want)
	}
	if got, want := lineTax(s), "10000[500 998] 10001[501 997] 100[7]"; got != want {
		t.Errorf("restated lines: got %s, want %s", got, want)
	}
}

// TestRestateLocal: a tax stated in the document's currency is converted
// to the local one once, from the amount as stated; one stated in the
// local currency is kept as stated and leaves the document currency's
// amounts as calculated.
func TestRestateLocal(t *testing.T) {
	d := inclusive("2026-03-01", 100, "V5", 100, "IM")
	d.Currency, d.Local = "USD", &tax.Conversion{Rate: "3.6725", FromExp: 2, ToExp: 2, Exact: true}
	r, err := tax.Calculate(d)
	if err != nil {
		t.Fatal(err)
	}
	s, err := tax.Restate(d, r, []tax.StatedTax{{Line: 0, Key: "vat", Tax: 4}, {Line: 1, Key: "gst", Tax: 19, Local: true}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := s.Items[0].Amounts, (tax.Amounts{Base: 95, Tax: 4, Recoverable: 4}); got != want {
		t.Errorf("stated in USD: got %+v, want %+v", got, want)
	}
	if got, want := s.Items[0].Local, (tax.Amounts{Base: 350, Tax: 15, Recoverable: 15}); got != want {
		t.Errorf("stated in USD, converted once (4 × 3.6725 = 14.69): got %+v, want %+v", got, want)
	}
	if got, want := s.Items[1].Amounts, r.Items[1].Amounts; got != want {
		t.Errorf("stated in the local currency, the amounts in USD: got %+v, want the calculated %+v", got, want)
	}
	if got, want := s.Items[1].Local, (tax.Amounts{Base: 350, Tax: 19, Recoverable: 10, NonRecoverable: 9}); got != want {
		t.Errorf("stated in the local currency: got %+v, want %+v", got, want)
	}
}

// TestRestateRefusals: what Restate refuses, and amounts out of range
// reported, never wrapped.
func TestRestateRefusals(t *testing.T) {
	d := inclusive("2026-03-01", 100, "V5", 100, "V5", 1000, "RC")
	r, err := tax.Calculate(d)
	if err != nil {
		t.Fatal(err)
	}
	local := d
	local.Local = &tax.Conversion{Rate: "3", FromExp: 2, ToExp: 2}
	lr, err := tax.Calculate(local)
	if err != nil {
		t.Fatal(err)
	}
	bad := d
	bad.Rounding = "item"
	share := func(pct string) tax.Document {
		out := d
		out.Codes = map[string]tax.Code{"V5": {Code: "V5", Kind: "standard", Components: []tax.Component{comp("vat", "AE", tax.KeyInput, pct, undated("5"))}},
			"RC": codes["RC"]}
		return out
	}
	other := d
	other.Codes = map[string]tax.Code{"V5": codes["HO"], "RC": codes["RC"]}
	const top = money.Minor(math.MaxInt64)
	for name, c := range map[string]struct {
		doc    tax.Document
		res    tax.Result
		stated []tax.StatedTax
		want   error
	}{
		"a document that cannot be calculated":      {bad, r, nil, tax.ErrInvalid},
		"a result of another document":              {doc("2026-03-01", 100, "V5"), r, nil, tax.ErrInvalid},
		"a line before the first":                   {d, r, []tax.StatedTax{{Line: -1, Key: "vat"}}, tax.ErrInvalid},
		"a line after the last":                     {d, r, []tax.StatedTax{{Line: 3, Key: "vat"}}, tax.ErrInvalid},
		"a component the code has not":              {d, r, []tax.StatedTax{{Line: 0, Key: "gst"}}, tax.ErrInvalid},
		"a component the document's code has not":   {other, r, []tax.StatedTax{{Line: 0, Key: "vat"}}, tax.ErrInvalid},
		"a self-assessed component":                 {d, r, []tax.StatedTax{{Line: 2, Key: "vat_in"}}, tax.ErrInvalid},
		"a recoverable share that is no number":     {share("half"), r, []tax.StatedTax{{Line: 0, Key: "vat"}}, tax.ErrInvalidCode},
		"a recoverable share above 100":             {share("101"), r, []tax.StatedTax{{Line: 0, Key: "vat"}}, tax.ErrInvalidCode},
		"local tax without a local currency":        {d, r, []tax.StatedTax{{Line: 0, Key: "vat", Tax: 5, Local: true}}, tax.ErrInvalid},
		"a stated tax that converts out of range":   {local, lr, []tax.StatedTax{{Line: 0, Key: "vat", Tax: top}}, money.ErrOverflow},
		"stated taxes that add up out of range":     {d, r, []tax.StatedTax{{Line: 0, Key: "vat", Tax: top}, {Line: 1, Key: "vat", Tax: top}}, money.ErrOverflow},
		"local taxes that add up out of range":      {local, lr, []tax.StatedTax{{Line: 0, Key: "vat", Tax: top, Local: true}, {Line: 1, Key: "vat", Tax: top, Local: true}}, money.ErrOverflow},
		"nothing stated, the result's own (no err)": {d, r, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := tax.Restate(c.doc, c.res, c.stated); !errors.Is(err, c.want) {
				t.Errorf("got %v, want %v", err, c.want)
			}
		})
	}
}
