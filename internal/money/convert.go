package money

import (
	"fmt"
	"math/big"
	"strings"
)

// maxExp bounds currency exponents: ISO 4217 has none above 4, and 10^18
// is the largest power of ten a Minor holds.
const maxExp = 18

// Convert translates an amount from a currency with fromExp minor-unit
// digits to one with toExp at the rate (a plain non-negative decimal such
// as "1.085" or "0.006200000000", as numeric columns render it), rounding
// half away from zero: 0.5 becomes 1 and -0.5 becomes -1. Conversions are
// exact rational arithmetic; floats are never involved (ADR-0005).
func Convert(amount Minor, rate string, fromExp, toExp int) (Minor, error) {
	r, err := ParsePlain(rate)
	if err != nil {
		return 0, err
	}
	return ConvertAt(amount, r, fromExp, toExp)
}

// ConvertAt is Convert at a rate given as an exact rational: the
// reciprocal of a recorded rate, when only the other direction is
// recorded, has no decimal form in general (1/3), and rounding it first
// would change the result, or make it zero for a rate above 2e12 (F19).
// The amount is rounded once, at the end. The rate is not modified.
func ConvertAt(amount Minor, rate *big.Rat, fromExp, toExp int) (Minor, error) {
	if toExp < 0 || toExp > maxExp {
		return 0, fmt.Errorf("money: convert from exponent %d to %d: exponents are 0 to %d", fromExp, toExp, maxExp)
	}
	v, err := ExactAt(amount, rate, fromExp)
	if err != nil {
		return 0, err
	}
	return fromBig(roundHalfAway(v.Mul(v, new(big.Rat).SetInt(pow10(toExp)))))
}

// Exact is an amount of fromExp minor-unit digits at the rate (as for
// Convert) in major units of the other currency, unrounded: for comparing
// a converted amount with a configured one, where rounding to the other
// currency's digits first would let 5.004 pass a limit of 5.00 (F13).
func Exact(amount Minor, rate string, fromExp int) (*big.Rat, error) {
	r, err := ParsePlain(rate)
	if err != nil {
		return nil, err
	}
	return ExactAt(amount, r, fromExp)
}

// ExactAt is Exact at a rate given as an exact rational (ConvertAt), which
// is not modified.
func ExactAt(amount Minor, rate *big.Rat, fromExp int) (*big.Rat, error) {
	if rate == nil || rate.Sign() < 0 {
		return nil, fmt.Errorf("money: convert at %v: a rate is a non-negative number", rate)
	}
	if fromExp < 0 || fromExp > maxExp {
		return nil, fmt.Errorf("money: convert from exponent %d: exponents are 0 to %d", fromExp, maxExp)
	}
	return new(big.Rat).Mul(Rat(amount, fromExp), rate), nil
}

// Scale returns amount × factor / divisor rounded half away from zero, in
// exact rational arithmetic: an extended price, quantity × unit price per
// price unit. The factor is a plain decimal such as "2.5" or "-1"; the
// divisor is positive. A result out of range is ErrOverflow, never wrapped.
func Scale(amount Minor, factor string, divisor int64) (Minor, error) {
	f, err := ParsePlain(strings.TrimPrefix(factor, "-"))
	if err != nil {
		return 0, err
	}
	if divisor <= 0 {
		return 0, fmt.Errorf("money: scale by %s/%d: the divisor must be positive", factor, divisor)
	}
	if strings.HasPrefix(factor, "-") {
		f.Neg(f)
	}
	v := new(big.Rat).Mul(new(big.Rat).SetInt64(int64(amount)), f)
	return fromBig(roundHalfAway(v.Quo(v, new(big.Rat).SetInt64(divisor))))
}

// Divide is amount / divisor rounded half away from zero: Scale(amount,
// "1", divisor) in integers, without its exact rationals, for a hot loop
// (a depreciation walk divides once per period of every asset, T57f2).
// The divisor is positive; a result out of range (the most negative
// amount divided by one) is ErrOverflow, as Scale gives it.
func Divide(amount Minor, divisor int64) (Minor, error) {
	if divisor <= 0 {
		return 0, fmt.Errorf("money: divide by %d: the divisor must be positive", divisor)
	}
	if amount == minMinor && divisor == 1 {
		return 0, ErrOverflow
	}
	// The remainder is below the divisor in size, so divisor - r cannot
	// overflow, and r >= divisor - r is 2r >= divisor: a tie or more.
	q, r := int64(amount)/divisor, int64(amount)%divisor
	if r < 0 {
		r = -r
	}
	if r >= divisor-r {
		if amount < 0 {
			q--
		} else {
			q++
		}
	}
	return Minor(q), nil
}

// Share is the part of amount that part of whole takes: amount × part ÷
// whole, rounded half away from zero, in exact rational arithmetic. It
// values a part of a document item's quantity at the item's value, as a
// billing document bills what is delivered of an order item and an open
// order holds what is not (ADR-0067 §9; ADR-0044 As built, open orders):
// taking the shares of growing parts and differencing them, the parts of
// a whole add up to the amount to the minor unit. The whole is positive;
// a result out of range is ErrOverflow.
func Share(amount Minor, part, whole *big.Rat) (Minor, error) {
	if whole.Sign() <= 0 {
		return 0, fmt.Errorf("money: share of %s in %s: the whole must be positive", part.RatString(), whole.RatString())
	}
	v := new(big.Rat).Mul(new(big.Rat).SetInt64(int64(amount)), part)
	return fromBig(roundHalfAway(v.Quo(v, whole)))
}

// Remainder is what is left of amount once part of whole is taken: amount
// less its Share, so the share and the remainder add up to amount to the
// minor unit (an open order item's value not yet delivered, the share
// delivered being what billing bills). A share out of range is
// ErrOverflow; the remainder of a part between none and the whole is in
// range.
func Remainder(amount Minor, part, whole *big.Rat) (Minor, error) {
	taken, err := Share(amount, part, whole)
	if err != nil {
		return 0, err
	}
	return Diff(amount, taken)
}

// Round returns a rational number of major units in minor units with exp
// digits, rounding half away from zero: a quotient of amounts, or a ratio
// kept to a fixed number of digits, without a float in between. A result
// out of range is ErrOverflow.
func Round(major *big.Rat, exp int) (Minor, error) {
	if exp < 0 || exp > maxExp {
		return 0, fmt.Errorf("money: round to exponent %d: exponents are 0 to %d", exp, maxExp)
	}
	return fromBig(roundHalfAway(new(big.Rat).Mul(major, new(big.Rat).SetInt(pow10(exp)))))
}

// Rat is an amount of exp minor-unit digits as an exact rational in major
// units: 123456 at exponent 3 is 123456/1000. A negative exponent scales
// up, so Rat(5, -2) is 500; a currency exponent is never negative.
func Rat(m Minor, exp int) *big.Rat {
	if exp < 0 {
		return new(big.Rat).SetInt(new(big.Int).Mul(big.NewInt(int64(m)), pow10(-exp)))
	}
	return new(big.Rat).SetFrac(big.NewInt(int64(m)), pow10(exp))
}

// pow10 is 10^n for n >= 0.
func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

// ParsePlain reads a plain non-negative decimal, the grammar Convert and
// Scale read: digits and an optional "." with digits. big.Rat alone would
// also take fractions ("1/3") and exponents ("1e1000000", whose expansion
// is unbounded): a rate or factor validated with ParsePlain is one Convert
// and Scale read.
func ParsePlain(s string) (*big.Rat, error) {
	if _, _, ok := plainParts(s); !ok {
		return nil, fmt.Errorf("money: %q is not a plain decimal", s)
	}
	r, _ := new(big.Rat).SetString(s) // digits with at most one dot always parse
	return r, nil
}

// plainParts splits a plain non-negative decimal: digits, and an optional
// "." with digits. No sign, no space, no bare "." side: the form a numeric
// column prints and Scale reads.
func plainParts(s string) (intPart, frac string, ok bool) {
	intPart, frac, hasFrac := strings.Cut(s, ".")
	if intPart == "" || !digits(intPart) || !digits(frac) || (hasFrac && frac == "") {
		return "", "", false
	}
	return intPart, frac, true
}

// roundHalfAway rounds a rational to the nearest integer, ties away from
// zero.
func roundHalfAway(v *big.Rat) *big.Int {
	num, den := new(big.Int).Abs(v.Num()), v.Denom()
	q, m := new(big.Int).QuoRem(num, den, new(big.Int))
	if m.Mul(m, big.NewInt(2)).Cmp(den) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if v.Sign() < 0 {
		q.Neg(q)
	}
	return q
}

// ConvertAll converts each amount (Convert) and puts the rounding
// difference on the largest converted amount, the first of equals, so the
// results add up to the converted total of the amounts. A balanced set of
// amounts, adding up to zero, stays balanced: what a journal entry needs in
// each of its currencies.
func ConvertAll(amounts []Minor, rate string, fromExp, toExp int) ([]Minor, error) {
	r, err := ParsePlain(rate)
	if err != nil {
		return nil, err
	}
	return ConvertAllAt(amounts, r, fromExp, toExp)
}

// ConvertAllAt is ConvertAll at a rate given as an exact rational
// (ConvertAt), which is not modified.
func ConvertAllAt(amounts []Minor, rate *big.Rat, fromExp, toExp int) ([]Minor, error) {
	total, err := Sum(amounts...)
	if err != nil {
		return nil, err
	}
	want, err := ConvertAt(total, rate, fromExp, toExp)
	if err != nil {
		return nil, err
	}
	out := make([]Minor, len(amounts))
	largest := 0
	for i, a := range amounts {
		if out[i], err = ConvertAt(a, rate, fromExp, toExp); err != nil {
			return nil, err
		}
		if magnitude(out[i]) > magnitude(out[largest]) {
			largest = i
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	// The largest takes want less the others, in big integers: the sum of
	// the others alone may be out of range when the result is not.
	adjusted := big.NewInt(int64(want))
	for i, o := range out {
		if i != largest {
			adjusted.Sub(adjusted, big.NewInt(int64(o)))
		}
	}
	if out[largest], err = fromBig(adjusted); err != nil {
		return nil, err
	}
	return out, nil
}

// magnitude is |m| without overflow at the most negative amount.
func magnitude(m Minor) uint64 {
	if m < 0 {
		return uint64(-(m + 1)) + 1
	}
	return uint64(m)
}

// PlainQuantity renders an exact quantity of up to six decimals, the
// scale of every quantity column, as the database's trim_scale and SAP's
// extract write one: "12.5", "-3", "0".
func PlainQuantity(r *big.Rat) string {
	return strings.TrimSuffix(strings.TrimRight(r.FloatString(6), "0"), ".")
}

// HasDecimals reports whether r has at most places decimals: its
// denominator divides 10^places, however large r is (a unit's decimals,
// ADR-0082 As built V336). A nil r, what ParseRat gives for text that is
// no number, is no quantity and has none.
func HasDecimals(r *big.Rat, places int) bool {
	if r == nil {
		return false
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	return new(big.Int).Mod(scale, r.Denom()).Sign() == 0
}

// FloorQuantity is r, not below zero, rounded down to a quantity's
// QuantityDecimals decimals: the most of r a quantity can say without
// promising more than r.
func FloorQuantity(r *big.Rat) *big.Rat {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(QuantityDecimals), nil)
	n := new(big.Int).Mul(r.Num(), scale)
	n.Div(n, r.Denom()) // Euclidean division rounds down for the non-negative r it is given
	return new(big.Rat).SetFrac(n, scale)
}

// CeilQuantity is r, not below zero, rounded up to a quantity's
// QuantityDecimals decimals: the least a quantity can say that covers r
// (a planning run's shortage, ADR-0084 §3).
func CeilQuantity(r *big.Rat) *big.Rat {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(QuantityDecimals), nil)
	n := new(big.Int).Mul(r.Num(), scale)
	n.Add(n, new(big.Int).Sub(r.Denom(), big.NewInt(1)))
	n.Div(n, r.Denom()) // (n + d - 1) / d rounds up for the non-negative r it is given
	return new(big.Rat).SetFrac(n, scale)
}

// MinRat is the lesser of a and b (a when they are equal).
func MinRat(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) <= 0 {
		return a
	}
	return b
}

// MaxRat is the greater of a and b (a when they are equal).
func MaxRat(a, b *big.Rat) *big.Rat {
	if a.Cmp(b) >= 0 {
		return a
	}
	return b
}

// ParseRat reads a decimal a numeric column rendered as text ("12.500"),
// exactly. A decimal always parses; anything else is nil, so it is for
// database values and input already checked as a decimal.
func ParseRat(s string) *big.Rat {
	r, _ := new(big.Rat).SetString(s) // a nil result is the documented outcome for non-decimal text
	return r
}
