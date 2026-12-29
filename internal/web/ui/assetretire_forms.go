package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms that retire and transfer an asset, and the question which
// asset they are for (ADR-0057 §8). Sending either posts at once, an
// entry per ledger the company keeps: its button is a danger and its
// help says what it posts.

// assetRetRetireKinds and assetRetMoveKinds are the kinds the forms
// offer.
var (
	assetRetRetireKinds = []EnumValue{{Value: "sale", Label: i18n.AssetRetKindSale}, {Value: "scrapping", Label: i18n.AssetRetKindScrapping}}
	assetRetMoveKinds   = []EnumValue{{Value: "center", Label: i18n.AssetRetKindCenter}, {Value: "asset", Label: i18n.AssetRetKindAsset}}
)

// assetRetFormTexts are what a form says: its list and the list's name,
// its title, its lead and its button with the button's id.
type assetRetFormTexts struct {
	list, submitID                         string
	listText, titleKey, leadKey, submitKey i18n.Key
}

// assetRetTexts are the texts of the retirement's form, or of the
// transfer's.
func assetRetTexts(transfer bool) assetRetFormTexts {
	if transfer {
		return assetRetFormTexts{list: TransfersPath, listText: i18n.AssetRetNavTransfers, titleKey: i18n.AssetRetMoveTitle,
			leadKey: i18n.AssetRetMoveLead, submitKey: i18n.AssetRetMoveSubmit, submitID: "assetret-move-submit"}
	}
	return assetRetFormTexts{list: RetirementsPath, listText: i18n.AssetRetNav, titleKey: i18n.AssetRetRetireTitle, leadKey: i18n.AssetRetRetireLead,
		submitKey: i18n.AssetRetRetireSubmit, submitID: "assetret-retire-submit"}
}

// AssetRetFormPage is the form that retires or transfers the asset on
// the form template; for a person who may not post, a notice alone.
func AssetRetFormPage(s Shell, f AssetRetForm) templ.Component {
	return Screen(s, assetRetFormPage(f))
}

// assetRetFormPage fills the form template under the list in the
// breadcrumb, the asset in its header.
func assetRetFormPage(f AssetRetForm) templ.Component {
	x := assetRetTexts(f.Transfer)
	title := ds.M(x.titleKey)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(x.listText), Href: x.list}, {Label: title}}, Title: title, Sub: ds.M(x.leadKey)}
	if f.Barred {
		return barredPage(header, i18n.AssetRetBarredTitle, i18n.AssetRetBarred)
	}
	header.Code, header.Status, header.Facts = f.Asset.Asset.Number, assetRetTag(f.Asset.Status), ds.Facts{Items: assetRetAssetFacts(f.Asset)}
	sections := assetRetRetireSections(f)
	if f.Transfer {
		sections = assetRetMoveSections(f)
	}
	var wrong []ds.Link
	for i := range sections {
		var w []ds.Link
		sections[i].Fields, w = saidWrong(f.Values, f.Errors, sections[i].Fields)
		wrong = append(wrong, w...)
	}
	sections[0].Fields[0].Options = assetRetKindOptions(f.Transfer, f.Values[FieldAssetRetKind])
	form := ds.Form{ID: "assetret-form", Action: assetRetFormAction(f.Transfer), CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldAsset, Value: f.Asset.ID}, {Name: FieldIdempotency, Value: f.Key}}, Sections: sections,
		Body: ds.Group(ds.Suggestions{ID: "assetret-centers", Options: options(f.CostCenters)},
			ds.Suggestions{ID: "assetret-profits", Options: options(f.ProfitCenters)}),
		Actions: dangerActions(x.submitKey, x.submitID, i18n.AssetRetBackAsset, f.Asset.Asset.Path)}
	form.Errors = assetRetErrors("assetret-errors", wrong)
	return ds.FormPage{Header: header, Notice: orderEntryNotice(false, f.Refusal), Form: form}
}

// assetRetFormAction is where a form posts.
func assetRetFormAction(transfer bool) string {
	if transfer {
		return NewTransferPath
	}
	return NewRetirementPath
}

// assetRetKindOptions are the form's kinds, the chosen one selected.
func assetRetKindOptions(transfer bool, chosen string) []ds.Option {
	kinds := assetRetRetireKinds
	if transfer {
		kinds = assetRetMoveKinds
	}
	return choices("", kinds, chosen)
}

// assetRetAssetFacts are the asset's facts a form shows: its
// description, company, class, centers, and its cost and book value as
// the API wrote them in its first ledger.
func assetRetAssetFacts(a AssetRetFormAsset) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.AssetRetDescription), Value: ds.Excerpt(a.Asset.Description)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Code(a.Company)}, {Label: ds.M(i18n.AssetRetClass), Value: ds.Code(a.Class)},
		{Label: ds.M(i18n.AssetRetCostCenterShort), Value: assetRetCenterCode(a.CostCenter, a.CostCenterPath)},
		{Label: ds.M(i18n.AssetRetProfitCenterShort), Value: codeOrNone(a.ProfitCenter)}}
	if a.Cost != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.AssetRetCostIn, a.Ledger), Value: money(*a.Cost)},
			ds.Fact{Label: ds.M(i18n.AssetRetNetBookIn, a.Ledger), Value: optionalMoney(a.NetBook)})
	}
	return facts
}

// assetRetCenterCode is a cost center's code linked to its page where
// the person may open it, or the word for none.
func assetRetCenterCode(code, path string) templ.Component {
	if code == "" {
		return codeOrNone(code)
	}
	return codeLink(code, path)
}

// assetRetKindField is a form's kind, its first field.
func assetRetKindField() ds.Field {
	return ds.Field{Kind: ds.SelectField, ID: "assetret-kind", Name: FieldAssetRetKind, Label: ds.M(i18n.AssetRetKind), Required: true}
}

// assetRetShareFields are the share as a percentage or a cost, either
// optional: none is all of it.
func assetRetShareFields(currency string) []ds.Field {
	return []ds.Field{
		{ID: "assetret-percent", Name: FieldAssetRetPercent, Label: ds.M(i18n.AssetRetPercent), Help: ds.M(i18n.AssetRetPercentHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "decimal", "autocomplete": "off"}},
		{Kind: ds.AmountField, ID: "assetret-cost", Name: FieldAssetRetCost, Label: ds.M(i18n.AssetRetShareCost), Help: ds.M(i18n.AssetRetShareCostHint),
			Unit: currency, Optional: true},
	}
}

// assetRetWhenFields are the dates and the text, every one optional.
func assetRetWhenFields(valueHint i18n.Key) []ds.Field {
	return []ds.Field{
		{Kind: ds.DateField, ID: "assetret-value-date", Name: FieldAssetRetValueDate, Label: ds.M(i18n.AssetRetValueDate), Help: ds.M(valueHint),
			Optional: true},
		{Kind: ds.DateField, ID: "assetret-posting-date", Name: FieldAssetRetPostingDate, Label: ds.M(i18n.AssetRetPostingDate),
			Help: ds.M(i18n.AssetRetPostingDateHint), Optional: true},
		{ID: "assetret-text", Name: FieldAssetRetText, Label: ds.M(i18n.AssetRetText), Optional: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "200"}},
	}
}

// assetRetRetireSections are the retirement's: its kind and proceeds,
// its share, its dates and text.
func assetRetRetireSections(f AssetRetForm) []ds.Section {
	proceeds := ds.Field{Kind: ds.AmountField, ID: "assetret-proceeds", Name: FieldAssetRetProceeds, Label: ds.M(i18n.AssetRetProceeds),
		Help: ds.M(i18n.AssetRetProceedsHint), Unit: f.Asset.Currency, Optional: true}
	return []ds.Section{
		{Title: ds.M(i18n.AssetRetRetireSection), Help: ds.M(i18n.AssetRetRetireHelp), Fields: []ds.Field{assetRetKindField(), proceeds}},
		{Title: ds.M(i18n.AssetRetShareSection), Help: ds.M(i18n.AssetRetShareHelp), Fields: assetRetShareFields(f.Asset.Currency)},
		{Title: ds.M(i18n.AssetRetWhenSection), Fields: assetRetWhenFields(i18n.AssetRetValueDateHint)},
	}
}

// assetRetMoveSections are the transfer's: its kind, a center
// transfer's new centers, an asset transfer's receiver and share, its
// dates and text. The centers and the receiver are picked from the
// lists of the asset's company; a picker says nothing of how a code is
// typed.
func assetRetMoveSections(f AssetRetForm) []ds.Section {
	p := f.Picks
	center := func(id, name string, label, help, pick i18n.Key, list string, l Lookup) ds.Field {
		return searchOf(rehinted(ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(help), Code: true, Optional: true,
			Attrs: templ.Attributes{"list": list, "autocomplete": "off", "maxlength": "10"}}, l, pick), l, "", p.Company)
	}
	receiver := searchOf(ds.Field{ID: "assetret-receiver", Name: FieldAssetRetReceiver, Label: ds.M(i18n.AssetRetReceiverNumber),
		Help: ds.M(i18n.AssetRetReceiverHint), Code: true, Optional: true, Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "40"}},
		p.Assets, "", p.Company)
	return []ds.Section{
		{Title: ds.M(i18n.AssetRetMoveSection), Help: ds.M(i18n.AssetRetMoveHelp), Fields: []ds.Field{assetRetKindField()}},
		{Title: ds.M(i18n.AssetRetCentersSection), Help: ds.M(i18n.AssetRetCentersHelp), Fields: []ds.Field{
			center("assetret-cost-center", FieldAssetRetCostCenter, i18n.AssetRetNewCostCenter, i18n.AssetRetNewCostCenterHint, "", "assetret-centers",
				p.CostCenters),
			center("assetret-profit-center", FieldAssetRetProfitCenter, i18n.AssetRetNewProfitCenter, i18n.AssetRetNewProfitCenterHint,
				i18n.AssetRetNewProfitCenterPick, "assetret-profits", p.ProfitCenters)}},
		{Title: ds.M(i18n.AssetRetReceiverSection), Help: ds.M(i18n.AssetRetReceiverHelp),
			Fields: append([]ds.Field{receiver}, assetRetShareFields(f.Asset.Currency)...)},
		{Title: ds.M(i18n.AssetRetWhenSection), Fields: assetRetWhenFields(i18n.AssetRetMoveValueDateHint)},
	}
}

// assetRetErrors is a form's summary of the fields in error, each
// linked; nil when none is.
func assetRetErrors(id string, wrong []ds.Link) *ds.Message {
	if len(wrong) == 0 {
		return nil
	}
	return &ds.Message{ID: id, Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
}

// AssetRetChooserPage asks which asset a form is for, on the form
// template: a GET form, the company and the asset's number, picked from
// the company's assets, which leads to the asset's form.
func AssetRetChooserPage(s Shell, c AssetRetChooser) templ.Component {
	return Screen(s, assetRetChooserPage(c))
}

// assetRetChooserPage fills the form template.
func assetRetChooserPage(c AssetRetChooser) templ.Component {
	x := assetRetTexts(c.Transfer)
	title := ds.M(x.titleKey)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(x.listText), Href: x.list}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.AssetRetChooseLead)}
	fields := []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "assetret-choose-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.AssetRetChooseCompany)}}, options(c.Companies)...)}, c.CompanyError),
		picked(msgError(ds.Field{ID: "assetret-choose-number", Name: FieldAssetRetNumber, Label: ds.M(i18n.AssetRetAssetNumber), Value: c.Number,
			Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off", "maxlength": "40"}}, c.NumberError),
			c.Assets.Search("#assetret-choose-company")),
	}
	form := ds.Form{ID: "assetret-choose", Action: assetRetFormAction(c.Transfer), Get: true, Errors: settleErrors("assetret-choose-errors", fields),
		Sections: []ds.Section{{Help: ds.M(i18n.AssetRetChooseHelp), Fields: fields}},
		Actions:  formActions(i18n.AssetRetChooseSubmit, "assetret-choose-submit", i18n.AssetRetBackList, x.list)}
	return ds.FormPage{Header: header, Form: form}
}
