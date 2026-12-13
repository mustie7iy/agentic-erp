package web

import (
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A ledger's terms on the asset's change form (fixedassets_change.go):
// each field typed is read and checked by itself, and sent only when it
// differs from the terms as they are; the fiscal year and period of a
// change in estimate are sent when typed, both or neither.

// fixedAssetLine reads one ledger's fields: typed is the form's reader
// (it keeps what was typed), n the ledger's place, errs what is wrong.
type fixedAssetLine struct {
	loc   i18n.Locale
	typed func(string) string
	n     int
	errs  map[string]ui.FormSaid
}

// field is the line's field of the prefix as typed.
func (l fixedAssetLine) field(prefix string) (string, string) {
	name := ui.FixedAssetLineField(prefix, l.n)
	return name, l.typed(name)
}

// wrong says what is wrong with the field.
func (l fixedAssetLine) wrong(name string, k i18n.Key) { l.errs[name] = ui.FormSaid{Key: k} }

// fixedAssetTermsPatch is the change of the ledger's terms typed on the
// n-th line, and whether there is one to send.
func fixedAssetTermsPatch(loc i18n.Locale, typed func(string) string, n int, t gen.AssetTerms, errs map[string]ui.FormSaid) (gen.AssetTermsUpdate,
	bool) {
	l := fixedAssetLine{loc: loc, typed: typed, n: n, errs: errs}
	out := gen.AssetTermsUpdate{LedgerID: t.LedgerID}
	if name, method := l.field(ui.FieldFixedAssetMethod); method != ui.FixedAssetStraightLine && method != ui.FixedAssetDeclining {
		l.wrong(name, i18n.FixedAssetMethodNeeded)
	} else if method != t.Method {
		out.Method = gen.NewOptString(method)
	}
	if life, ok := l.life(); ok && life != t.UsefulLifeMonths {
		out.UsefulLifeMonths = gen.NewOptInt32(life)
	}
	if factor, ok := l.factor(); ok && factor != t.DecliningFactor.Or("") {
		out.DecliningFactor = gen.NewOptString(factor)
	}
	if residual, ok := l.residual(t.ResidualValue); ok && residual != t.ResidualValue.Amount {
		out.ResidualValue = gen.NewOptMoney(gen.Money{Amount: residual, Currency: t.ResidualValue.Currency})
	}
	out.EffectiveFrom = l.from()
	changed := out.Method.Set || out.UsefulLifeMonths.Set || out.DecliningFactor.Set || out.ResidualValue.Set || out.EffectiveFrom.Set
	return out, changed
}

// life is the useful life typed, a whole number of months.
func (l fixedAssetLine) life() (int32, bool) {
	name, v := l.field(ui.FieldFixedAssetLife)
	if v == "" {
		l.wrong(name, i18n.FixedAssetLifeNeeded)
		return 0, false
	}
	life, wrong := numberIn(v, 1, 1200, i18n.FixedAssetLifeInvalid)
	if wrong != "" {
		l.wrong(name, wrong)
		return 0, false
	}
	return life, true
}

// factor is the declining factor typed, as the API writes it; "" (no
// factor, as the straight-line method has) when none is typed.
func (l fixedAssetLine) factor() (string, bool) {
	name, v := l.field(ui.FieldFixedAssetFactor)
	if v == "" {
		return "", true
	}
	factor, ok := l.loc.Amount(v)
	if !ok || strings.HasPrefix(factor, "-") {
		l.wrong(name, i18n.FixedAssetFactorInvalid)
		return "", false
	}
	return factor, true
}

// residual is the residual value typed, in the digits of the currency it
// is in.
func (l fixedAssetLine) residual(was gen.Money) (string, bool) {
	name, v := l.field(ui.FieldFixedAssetResidual)
	if v == "" {
		l.wrong(name, i18n.FixedAssetResidualNeeded)
		return "", false
	}
	amount, wrong := amountBound(l.loc, v, decimals(was.Amount))
	if wrong != "" {
		l.wrong(name, i18n.FixedAssetResidualInvalid)
		return "", false
	}
	return amount.Value, true
}

// from is the period a change in estimate applies from: none when
// neither its year nor its period is typed; one typed without the other
// is said on the one missing.
func (l fixedAssetLine) from() gen.OptAssetEstimateFrom {
	yearName, yearTyped := l.field(ui.FieldFixedAssetFromYear)
	periodName, periodTyped := l.field(ui.FieldFixedAssetFromPeriod)
	year, yearWrong := numberIn(yearTyped, 1900, 2999, i18n.FixedAssetYearInvalid)
	period, periodWrong := numberIn(periodTyped, 1, 16, i18n.FixedAssetPeriodInvalid)
	switch {
	case yearTyped == "" && periodTyped == "":
		return gen.OptAssetEstimateFrom{}
	case yearTyped == "":
		yearWrong = i18n.FixedAssetFromNeeded
	case periodTyped == "":
		periodWrong = i18n.FixedAssetFromNeeded
	}
	if yearWrong != "" {
		l.wrong(yearName, yearWrong)
	}
	if periodWrong != "" {
		l.wrong(periodName, periodWrong)
	}
	return gen.NewOptAssetEstimateFrom(gen.AssetEstimateFrom{FiscalYear: year, Period: period})
}
