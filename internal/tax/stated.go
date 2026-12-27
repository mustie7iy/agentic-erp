package tax

import (
	"fmt"
	"math/big"
	"slices"

	"github.com/mustie7iy/agentic-erp/internal/money"
)

// StatedTax is the tax a document's partner states for one component of
// one line (a receipt's GST, its QST), in place of the calculated one:
// Line is the line's index in the document, Key the component. Tax is in
// minor units of the document's currency, or, with Local, of the local
// currency: the partner's document states it there, and it is kept as
// stated, not converted (ADR-0074 As built V115b).
type StatedTax struct {
	Line  int
	Key   string
	Tax   money.Minor
	Local bool
}

// Restate is a calculated result with the partner's stated tax in place
// of the calculated tax of the components named: the stated amount is
// the component's tax on the line, its recoverable part the code's
// recoverable share of it, rounded half away from zero, so never more
// than the stated tax. A tax stated in the document's currency is
// converted to the local currency once, from the amount as stated; one
// stated in the local currency leaves the document currency's amounts as
// calculated. The lines' bases stay the calculated ones, and the items
// are the sums of their lines again. Whether a stated tax is close
// enough to the calculated one is the caller's rule: Restate holds it to
// nothing but a component the line's code charges (a self-assessed one
// is not charged by the partner). res is Calculate's result of doc.
func Restate(doc Document, res Result, stated []StatedTax) (Result, error) {
	conv, err := check(doc)
	if err != nil {
		return Result{}, err
	}
	if len(res.Lines) != len(doc.Lines) {
		return Result{}, fmt.Errorf("%w: a result of %d lines for a document of %d", ErrInvalid, len(res.Lines), len(doc.Lines))
	}
	out := Result{Lines: make([]LineTax, len(res.Lines)), Items: slices.Clone(res.Items)}
	for i, l := range res.Lines {
		out.Lines[i] = LineTax{Base: l.Base, Components: slices.Clone(l.Components)}
	}
	for _, s := range stated {
		if s.Line < 0 || s.Line >= len(out.Lines) {
			return Result{}, fmt.Errorf("%w: tax stated for line %d of %d", ErrInvalid, s.Line+1, len(out.Lines))
		}
		c, share, err := chargedComponent(doc, out.Lines[s.Line], s)
		if err != nil {
			return Result{}, err
		}
		if err := c.restate(s, share, conv); err != nil {
			return Result{}, fmt.Errorf("tax: line %d component %s: %w", s.Line+1, s.Key, err)
		}
	}
	for k := range out.Items {
		if err := out.sumItem(doc, k, conv != nil); err != nil {
			return Result{}, fmt.Errorf("tax: code %s: %w", out.Items[k].Code, err)
		}
	}
	return out, nil
}

// chargedComponent is the component of the line a stated tax names, with
// its code's recoverable share of it: a component the partner charges.
func chargedComponent(doc Document, line LineTax, s StatedTax) (*ComponentTax, *big.Rat, error) {
	code := doc.Lines[s.Line].Code
	i := slices.IndexFunc(line.Components, func(c ComponentTax) bool { return c.Key == s.Key })
	j := slices.IndexFunc(doc.Codes[code].Components, func(c Component) bool { return c.Key == s.Key })
	if i < 0 || j < 0 || selfAssessed(line.Components[i].AccountKey) {
		return nil, nil, fmt.Errorf("%w: line %d states tax for %s, no component its code %s charges", ErrInvalid, s.Line+1, s.Key, code)
	}
	share, err := money.ParsePlain(doc.Codes[code].Components[j].RecoverablePct)
	if err != nil || share.Cmp(hundred) > 0 {
		return nil, nil, fmt.Errorf("%w %s: component %s: recoverable share %q is 0 to 100", ErrInvalidCode, code, s.Key, doc.Codes[code].Components[j].RecoverablePct)
	}
	return &line.Components[i], share.Quo(share, hundred), nil
}

// restate puts the stated tax in the component's place: in the local
// currency alone when stated there, else in the document's currency and,
// converted once, in the local one.
func (c *ComponentTax) restate(s StatedTax, share, conv *big.Rat) error {
	if s.Local && conv == nil {
		return fmt.Errorf("%w: tax stated in the local currency of a document without one", ErrInvalid)
	}
	local := s.Tax
	if !s.Local {
		c.Amounts = c.with(s.Tax, share) // the document currency's amounts, embedded
		if conv == nil {
			return nil
		}
		var err error
		if local, err = money.Round(new(big.Rat).Mul(new(big.Rat).SetInt64(int64(s.Tax)), conv), 0); err != nil {
			return err
		}
	}
	c.Local = c.Local.with(local, share)
	return nil
}

// with is the amounts with another tax, its recoverable part the share
// of it (0 to 1), rounded half away from zero: between zero and the tax,
// so neither the rounding nor the difference can leave an amount's range.
func (a Amounts) with(tax money.Minor, share *big.Rat) Amounts {
	rec, _ := money.Round(new(big.Rat).Mul(new(big.Rat).SetInt64(int64(tax)), share), 0) // cannot fail: no larger than the tax
	return Amounts{Base: a.Base, Tax: tax, Recoverable: rec, NonRecoverable: tax - rec}
}

// sumItem makes item k the sum of its component on the lines of its code
// again, in the local currency too when the document converts to one.
func (r *Result) sumItem(doc Document, k int, local bool) error {
	item := &r.Items[k]
	var amounts, locals []Amounts
	for i, l := range r.Lines {
		if doc.Lines[i].Code != item.Code {
			continue
		}
		for _, c := range l.Components {
			if c.Key == item.Key {
				amounts, locals = append(amounts, c.Amounts), append(locals, c.Local)
			}
		}
	}
	var err error
	if item.Amounts, err = total(amounts); err != nil {
		return err
	}
	if local {
		item.Local, err = total(locals)
	}
	return err
}
