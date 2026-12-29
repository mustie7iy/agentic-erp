package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms that post: an acquisition, from a clearing line or against
// an offset account, and an impairment loss or its reversal. Each sends
// its own idempotency key, so a resubmit posts once; each submit is a
// danger saying what it posts and where.

// assetPostAccounts is the offset accounts' suggestions' id.
const assetPostAccounts = "assetpost-accounts"

// assetPostSubmit is a posting form's actions: its danger submit and the
// way back.
func assetPostSubmit(label i18n.Key, id, back string) ds.Region {
	return dangerActions(label, id, i18n.AssetPostBack, back)
}

// assetPostNotice is a form's refusal by the API; nil for none.
func assetPostNotice(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}

// assetPostDates are a posting's optional dates and text, each defaulted
// by the API when left empty.
func assetPostDates(id string) []ds.Field {
	return []ds.Field{
		{Kind: ds.DateField, ID: id + "-value-date", Name: FieldAssetPostValueDate, Label: ds.M(i18n.AssetPostValued), Help: ds.M(i18n.AssetPostValueDateHint),
			Optional: true},
		{Kind: ds.DateField, ID: id + "-posting-date", Name: FieldPostingDate, Label: ds.M(i18n.AssetPostPostingDate), Help: ds.M(i18n.AssetPostPostingDateHint),
			Optional: true},
		{ID: id + "-text", Name: FieldAssetPostText, Label: ds.M(i18n.AssetPostText), Optional: true, Wide: true},
	}
}

// assetPostMoney is an amount and its currency, the amount required or
// not; the currency is chosen from the currencies' list, the one the
// form holds (currency) chosen.
func assetPostMoney(id string, required bool, help i18n.Key, currencies Lookup, currency string) []ds.Field {
	return []ds.Field{
		{Kind: ds.AmountField, ID: id + "-amount", Name: FieldAssetPostAmount, Label: ds.M(i18n.AssetPostAmount), Help: ds.M(help), Required: required,
			Optional: !required, Attrs: templ.Attributes{"inputmode": "decimal"}},
		currencyChosen(ds.Field{ID: id + "-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Code: true, Required: required,
			Optional: !required, Attrs: templ.Attributes{"autocomplete": "off"}}, currencies, currency),
	}
}

// AssetPostAcqFormPage is the form that posts an acquisition on the form
// template; for a person who may not post one, a notice alone.
func AssetPostAcqFormPage(s Shell, f AssetPostAcqForm) templ.Component {
	title := ds.M(i18n.AssetPostAcqFormTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AssetPostNav), Href: AcquisitionsPath}, {Label: title}}, Title: title}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.AssetPostBarredTitle, i18n.AssetPostBarred))
	}
	return Screen(s, ds.FormPage{Header: header, Notice: assetPostNotice(f.Refusal), Form: assetPostAcqForm(f)})
}

// assetPostAcqCompany is the acquisition form's choice of company, by
// its selector: the asset's and the list an asset is searched in.
const assetPostAcqCompany = "#assetpost-acq-company"

// assetPostAcqForm is the acquisition's form: from a line, the asset
// picked from the company's assets unless it was chosen, the amount
// optional; or, against an offset account, the account picked from the
// asset's company's and the amount required.
func assetPostAcqForm(f AssetPostAcqForm) ds.Form {
	var fields []ds.Field
	if f.Asset == nil {
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "assetpost-acq-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany),
			Options: options(f.Companies)},
			picked(ds.Field{ID: "assetpost-acq-asset", Name: FieldAssetPostNumber, Label: ds.M(i18n.AssetPostAssetNumber),
				Help: ds.M(i18n.AssetPostAssetNumberHint), Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"}},
				f.Picks.Assets.Search(assetPostAcqCompany)))
	}
	help, amountHelp := i18n.AssetPostFromLineHelp, i18n.AssetPostAmountLineHint
	if f.Source == "" {
		help, amountHelp = i18n.AssetPostOffsetHelp, i18n.AssetPostAmountOffsetHint
		fields = append(fields, searchOf(rehinted(ds.Field{ID: "assetpost-acq-offset", Name: FieldAssetPostOffset, Label: ds.M(i18n.AssetPostOffsetAccount),
			Help: ds.M(i18n.AssetPostOffsetHint), Code: true, Required: true, Attrs: typed(assetPostAccounts)}, f.Picks.Accounts, i18n.AssetPostOffsetPick),
			f.Picks.Accounts, "", f.Picks.Company))
	}
	fields = append(fields, assetPostMoney("assetpost-acq", f.Source == "", amountHelp, f.Picks.Currencies, f.Values[FieldCurrency])...)
	fields = append(fields, assetPostDates("assetpost-acq")...)
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldSource, Value: f.Source}}
	if f.Asset != nil {
		hidden = append(hidden, ds.Hidden{Name: FieldAsset, Value: f.Asset.ID})
	}
	form := ds.Form{ID: "assetpost-acq-form", Action: NewAcquisitionPath, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Help: ds.M(help), Fields: fields}},
		Body:     ds.Group(assetPostAcqAbout(f), ds.Suggestions{ID: assetPostAccounts, Options: options(f.Accounts)}),
		Actions:  assetPostSubmit(i18n.AssetPostAcqSubmit, "assetpost-acq-submit", AcquisitionsPath)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "assetpost-acq-errors", Title: ds.M(i18n.AssetPostFormErrors), Items: wrong}
	}
	return form
}

// assetPostAcqAbout is what the form is about: the asset chosen and the
// line it takes from; nothing when neither is.
func assetPostAcqAbout(f AssetPostAcqForm) templ.Component {
	var facts []ds.Fact
	if f.Asset != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostAsset), Value: assetPostAssetLink(*f.Asset)},
			ds.Fact{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(f.Asset.Company)})
	}
	if f.Source != "" {
		line := []templ.Component{ds.M(i18n.AssetPostLineNo, f.SourceLine)}
		if f.SourcePath != "" {
			line = append(line, ds.Data(" "), ds.Link{Label: ds.M(i18n.AssetPostOpenEntry), Href: f.SourcePath})
		}
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetPostSourceLine), Value: ds.Group(line...)})
	}
	if facts == nil {
		return none
	}
	return ds.Facts{Items: facts}
}

// assetPostKinds are an impairment's kinds to choose: a loss or its
// reversal.
func assetPostKinds() []ds.Option {
	return []ds.Option{{Value: "loss", Label: ds.M(i18n.AssetPostKindLoss)}, {Value: "reversal", Label: ds.M(i18n.AssetPostKindReversal)}}
}

// AssetPostImpFormPage is the form that posts an impairment loss or its
// reversal on the asset; for a person who may not post one, a notice
// alone.
func AssetPostImpFormPage(s Shell, f AssetPostImpForm) templ.Component {
	title := ds.M(i18n.AssetPostImpFormTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.AssetPostImpNav), Href: ImpairmentsPath}, {Label: title}}, Title: title}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.AssetPostBarredTitle, i18n.AssetPostBarred))
	}
	header.Code, header.Sub = f.Asset.Number, ds.Raw(f.Asset.Description)
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "assetpost-imp-kind", Name: FieldAssetPostKind, Label: ds.M(i18n.AssetPostKind), Help: ds.M(i18n.AssetPostKindHint),
			Options: assetPostKinds()},
		{Kind: ds.SelectField, ID: "assetpost-imp-ledger", Name: FieldLedger, Label: ds.M(i18n.AssetPostLedger), Help: ds.M(i18n.AssetPostLedgerHint),
			Options: options(f.Ledgers)},
	}
	fields = append(fields, assetPostMoney("assetpost-imp", true, i18n.AssetPostImpAmountHint, f.Currencies, f.Values[FieldCurrency])...)
	fields = append(fields, assetPostDates("assetpost-imp")...)
	fields, wrong := saidWrong(f.Values, f.Errors, fields)
	for i := range fields {
		fields[i].Options = assetPostSelected(fields[i].Options, f.Values[fields[i].Name])
	}
	form := ds.Form{ID: "assetpost-imp-form", Action: NewImpairmentFor(f.Asset.ID), CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key),
		Sections: []ds.Section{{Help: ds.M(i18n.AssetPostImpHelp), Fields: fields}},
		Body: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.AssetPostAsset), Value: assetPostAssetLink(f.Asset)},
			{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(f.Asset.Company)}}},
		Actions: assetPostSubmit(i18n.AssetPostImpSubmit, "assetpost-imp-submit", f.Asset.Path)}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "assetpost-imp-errors", Title: ds.M(i18n.AssetPostFormErrors), Items: wrong}
	}
	return Screen(s, ds.FormPage{Header: header, Notice: assetPostNotice(f.Refusal), Form: form})
}

// assetPostSelected marks the option of the value chosen; the options as they are
// when none is one of them.
func assetPostSelected(in []ds.Option, value string) []ds.Option {
	for i := range in {
		in[i].Selected = in[i].Value == value
	}
	return in
}
