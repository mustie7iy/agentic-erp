package money

import (
	"math"
	"math/big"
	"testing"
)

// TestPercentOf: two places, exact, halves away from zero on either side,
// a negative zero without its sign, and the extremes of int64 without
// overflow.
func TestPercentOf(t *testing.T) {
	cases := map[string]struct {
		part, whole Minor
		want        string
	}{
		"whole":                    {100, 100, "100.00"},
		"a third":                  {1, 3, "33.33"},
		"two thirds":               {2, 3, "66.67"},
		"a half up":                {1, 8000, "0.01"},   // 0.0125
		"a half away below zero":   {-1, 8000, "-0.01"}, // -0.0125
		"below a half, negative":   {-1, 30000, "0.00"},
		"over a negative whole":    {50, -200, "-25.00"},
		"the largest over the one": {math.MaxInt64, 1, "922337203685477580700.00"},
		"the smallest over itself": {math.MinInt64, math.MinInt64, "100.00"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := PercentOf(c.part, c.whole); got != c.want {
				t.Errorf("PercentOf(%d, %d): got %s, want %s", c.part, c.whole, got, c.want)
			}
		})
	}
}

// TestPercentOfMagnitude: the percent of a whole's absolute value keeps
// the part's sign, the smallest int64 included.
func TestPercentOfMagnitude(t *testing.T) {
	cases := map[string]struct {
		part, whole Minor
		want        string
	}{
		"over a debit":             {50, 200, "25.00"},
		"over a credit":            {50, -200, "25.00"},
		"a decrease over a credit": {-50, -200, "-25.00"},
		"over the smallest":        {math.MinInt64, math.MinInt64, "-100.00"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := PercentOfMagnitude(c.part, c.whole); got != c.want {
				t.Errorf("PercentOfMagnitude(%d, %d): got %s, want %s", c.part, c.whole, got, c.want)
			}
		})
	}
}

// TestPercentOfSigns: PercentOf keeps the quotient's sign and AbsPercentOf
// gives its size, both two places, halves away from zero, a negative zero
// without its sign (the cases of the forecast variance's percent, T53f3,
// and controlling's plan against actual).
func TestPercentOfSigns(t *testing.T) {
	cases := map[string]struct {
		part, whole  Minor
		signed, size string
	}{
		"a fifth":                                    {200, 1000, "20.00", "20.00"},
		"signs differ":                               {200, -1000, "-20.00", "20.00"},
		"both negative":                              {-1, -3, "33.33", "33.33"},
		"a twentieth of a hundredth":                 {1, 200000, "0.00", "0.00"},
		"a third, negative":                          {-1, 3, "-33.33", "33.33"},
		"below half a hundredth, negative":           {-1, 100000, "0.00", "0.00"},
		"half a hundredth, negative, away from zero": {-1, 20000, "-0.01", "0.01"},
		"the smallest over the one":                  {math.MinInt64, 1, "-922337203685477580800.00", "922337203685477580800.00"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := PercentOf(c.part, c.whole); got != c.signed {
				t.Errorf("PercentOf(%d, %d): got %s, want %s", c.part, c.whole, got, c.signed)
			}
			if got := AbsPercentOf(c.part, c.whole); got != c.size {
				t.Errorf("AbsPercentOf(%d, %d): got %s, want %s", c.part, c.whole, got, c.size)
			}
		})
	}
}

// TestDifferencePercent: a price against a reference price per their own
// quantities, above and below it, equal per unit though stated per
// different quantities, halves away from zero, and the extremes of int64
// and of a price unit without overflow.
func TestDifferencePercent(t *testing.T) {
	cases := map[string]struct {
		price  Minor
		per    int64
		ref    Minor
		refPer int64
		want   string
	}{
		"below":                        {41250, 1, 43000, 1, "-4.07"},
		"above, a half away from zero": {41250, 1, 40000, 1, "3.13"},
		"equal":                        {250, 1, 250, 1, "0.00"},
		"equal per unit, by threes":    {285000, 3, 95000, 1, "0.00"},
		"by threes against by tens":    {300, 3, 1100, 10, "-9.09"},
		"a hair below, unsigned zero":  {99999, 1, 100000, 1, "0.00"},
		"the largest against a cent":   {math.MaxInt64, 1, 1, 10000, "9223372036854775806999900.00"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := DifferencePercent(big.NewRat(int64(c.price), c.per), big.NewRat(int64(c.ref), c.refPer)); got != c.want {
				t.Errorf("DifferencePercent(%d/%d, %d/%d): got %s, want %s", c.price, c.per, c.ref, c.refPer, got, c.want)
			}
		})
	}
}

// TestAbovePercent: strictly above, exact at the boundary, with a zero
// whole, and at the extremes of int64 without overflow.
func TestAbovePercent(t *testing.T) {
	cases := map[string]struct {
		part, whole Minor
		pct         int64
		want        bool
	}{
		"below":                    {89, 100, 90, false},
		"at the limit":             {90, 100, 90, false},
		"above by a minor unit":    {9001, 10000, 90, true},
		"beyond a whole of zero":   {1, 0, 100, true},
		"nothing of zero":          {0, 0, 100, false},
		"a credit":                 {-5, 100, 1, false},
		"the largest at 999":       {math.MaxInt64, math.MaxInt64, 999, false},
		"the largest over the one": {math.MaxInt64, 1, 999, true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := AbovePercent(c.part, c.whole, c.pct); got != c.want {
				t.Errorf("AbovePercent(%d, %d, %d): got %v, want %v", c.part, c.whole, c.pct, got, c.want)
			}
		})
	}
}
