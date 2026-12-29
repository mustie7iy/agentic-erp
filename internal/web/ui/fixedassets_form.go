package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms of the fixed assets (ADR-0057; ADR-0085's form template): a
// new asset, and an asset's change (its description, its depreciation
// start and its terms per ledger). Each is a real form posting the CSRF
// token and its own idempotency key; the change posts the ETag it was
// opened at as If-Match, so a change made meanwhile is refused (412)
// rather than overwritten unseen. Residual values are typed in the
// person's locale in the company's currency and sent as the API's
// decimal strings: the forms compute nothing, and every rule is the
// API's.

// NewFixedAsset is the form of a new asset.
func NewFixedAsset(s Shell, f FixedAssetNew) templ.Component {
	return Screen(s, newFixedAssetPage(f))
}

// newFixedAssetPage fills the page: no form for a person who may not
// create assets. The cost center and the profit center are picked from
// the chosen company's.
func newFixedAssetPage(f FixedAssetNew) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.FixedAssetTitle), Href: FixedAssetsPath}, {Label: ds.M(i18n.FixedAssetNew)}},
		Title:      ds.M(i18n.FixedAssetNew), Sub: ds.M(i18n.FixedAssetNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.FixedAssetBarredTitle, i18n.FixedAssetBarred)
	}
	center := func(field ds.Field, l Lookup, pick i18n.Key) ds.Field {
		return picked(rehinted(field, l, pick), l.Search("#fixedasset-new-company"))
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "fixedasset-new-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.FixedAssetCompanyChoose)}}, options(f.Companies)...)},
		{Kind: ds.SelectField, ID: "fixedasset-new-class", Name: FieldFixedAssetClass, Label: ds.M(i18n.FixedAssetClass),
			Help: ds.M(i18n.FixedAssetClassHint), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.FixedAssetClassChoose)}}, options(f.Classes)...)},
		{ID: "fixedasset-new-description", Name: FieldFixedAssetDescription, Label: ds.M(i18n.FixedAssetDescription), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
		center(ds.Field{ID: "fixedasset-new-center", Name: FieldFixedAssetCenter, Label: ds.M(i18n.FixedAssetCenter),
			Help: ds.M(i18n.FixedAssetCenterHint), Optional: true, Code: true}, f.Centers, i18n.FixedAssetCenterPick),
		center(ds.Field{ID: "fixedasset-new-profit", Name: FieldFixedAssetProfit, Label: ds.M(i18n.FixedAssetProfit),
			Help: ds.M(i18n.FixedAssetProfitHint), Optional: true, Code: true}, f.Profits, i18n.FixedAssetProfitPick)})
	form := ds.Form{ID: "fixedasset-new", Action: NewFixedAssetPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Errors:   fixedAssetErrors(wrong),
		Sections: []ds.Section{{Title: ds.M(i18n.FixedAssetWhat), Fields: fields}},
		Actions:  formActions(i18n.FixedAssetCreate, "fixedasset-create", i18n.FixedAssetBack, FixedAssetsPath)}
	return ds.FormPage{Header: header, Notice: fixedAssetRefusal(f.Refusal), Form: form}
}

// fixedAssetErrors is a form's summary of what is wrong, each wrong field
// linked; nil when nothing is.
func fixedAssetErrors(wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: "fixedasset-errors", Title: ds.M(i18n.FixedAssetFormErrors), Items: wrong}
}

// fixedAssetRefusal is the API's refusal as the page's notice, none
// without one.
func fixedAssetRefusal(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}

// ChangeFixedAsset is the form that changes an asset (updateAsset): its
// description and depreciation start, and a section per ledger with its
// terms and, once depreciation is booked there, the period a change in
// estimate applies from.
func ChangeFixedAsset(s Shell, f FixedAssetChange) templ.Component {
	return Screen(s, changeFixedAssetPage(f))
}

// changeFixedAssetPage fills the page under the asset's breadcrumb: no
// form for a person who may not change assets.
func changeFixedAssetPage(f FixedAssetChange) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.FixedAssetTitle), Href: FixedAssetsPath}, {Label: ds.Raw(f.Number), Href: f.Asset},
			{Label: ds.M(i18n.FixedAssetEditTitle)}},
		Title: ds.M(i18n.FixedAssetEditTitle), Code: f.Number, Sub: ds.M(i18n.FixedAssetEditLead),
	}
	if f.Barred {
		return barredPage(header, i18n.FixedAssetBarredTitle, i18n.FixedAssetBarredChange)
	}
	asset, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{ID: "fixedasset-description", Name: FieldFixedAssetDescription, Label: ds.M(i18n.FixedAssetDescription), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
		{Kind: ds.DateField, ID: "fixedasset-start", Name: FieldFixedAssetStart, Label: ds.M(i18n.FixedAssetStart), Help: ds.M(i18n.FixedAssetStartHint),
			Optional: true}})
	sections := []ds.Section{{Title: ds.M(i18n.FixedAssetWhat), Fields: asset}}
	for i, l := range f.Ledgers {
		fields, more := saidWrong(f.Values, f.Errors, fixedAssetLedgerFields(f.Values, i+1, l, f.Fiscal))
		help := ds.M(i18n.FixedAssetLedgerOpen)
		if l.Booked != "" {
			help = ds.M(i18n.FixedAssetLedgerBooked, l.Booked)
		}
		sections = append(sections, ds.Section{Title: ds.M(i18n.FixedAssetLedgerSection, l.Code, l.Name), Help: help, Fields: fields})
		wrong = append(wrong, more...)
	}
	form := ds.Form{ID: "fixedasset-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Errors: fixedAssetErrors(wrong),
		Sections: sections, Actions: formActions(i18n.FixedAssetSave, "fixedasset-save", i18n.FixedAssetBackTo, f.Asset)}
	return ds.FormPage{Header: header, Notice: fixedAssetRefusal(f.Refusal), Form: form}
}

// fixedAssetLedgerFields are a ledger's fields on the change form, its
// n-th: the method, the useful life, the declining factor, the residual
// value in its currency, and the fiscal year and period a change in
// estimate applies from, each chosen from the company's.
func fixedAssetLedgerFields(values map[string]string, n int, l FixedAssetLedger, fiscal FiscalPicks) []ds.Field {
	id := func(name string) string { return "fixedasset-" + name + FixedAssetLineField("", n) }
	method := values[FixedAssetLineField(FieldFixedAssetMethod, n)]
	numeric := templ.Attributes{"inputmode": "numeric"}
	fromYear, fromPeriod := FixedAssetLineField(FieldFixedAssetFromYear, n), FixedAssetLineField(FieldFixedAssetFromPeriod, n)
	return []ds.Field{
		{Kind: ds.SelectField, ID: id("method-"), Name: FixedAssetLineField(FieldFixedAssetMethod, n), Label: ds.M(i18n.FixedAssetMethod), Required: true,
			Options: []ds.Option{{Value: FixedAssetStraightLine, Label: ds.M(i18n.FixedAssetStraightLine), Selected: method == FixedAssetStraightLine},
				{Value: FixedAssetDeclining, Label: ds.M(i18n.FixedAssetDeclining), Selected: method == FixedAssetDeclining}}},
		{ID: id("life-"), Name: FixedAssetLineField(FieldFixedAssetLife, n), Label: ds.M(i18n.FixedAssetLife), Required: true, Code: true, Attrs: numeric},
		{ID: id("factor-"), Name: FixedAssetLineField(FieldFixedAssetFactor, n), Label: ds.M(i18n.FixedAssetFactor), Help: ds.M(i18n.FixedAssetFactorHint),
			Optional: true, Code: true, Attrs: templ.Attributes{"inputmode": "decimal"}},
		{Kind: ds.AmountField, ID: id("residual-"), Name: FixedAssetLineField(FieldFixedAssetResidual, n), Label: ds.M(i18n.FixedAssetResidual),
			Unit: l.Currency, Required: true},
		listedField(ds.Field{ID: id("from-year-"), Name: fromYear, Label: ds.M(i18n.FixedAssetFromYear), Help: ds.M(i18n.FixedAssetFromHint),
			Optional: true, Code: true, Attrs: numeric}, fiscal.Years.Choose(values[fromYear], true, "")),
		listedField(ds.Field{ID: id("from-period-"), Name: fromPeriod, Label: ds.M(i18n.FixedAssetFromPeriod), Optional: true, Code: true,
			Attrs: numeric}, fiscal.Periods.Choose(values[fromPeriod], true, ""))}
}
