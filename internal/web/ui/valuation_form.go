package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ValuationFormPage is the form that values a material at a plant
// (createMaterialValuation, SAP MBEW): a material kept in stock needs its
// valuation in a plant before stock moves there. The plant is chosen
// first, so that the price is typed in its company's currency, which the
// form names; then the material by its number, the valuation class, the
// price control and the price per price unit. A person who may not value
// materials gets the page saying so in place of the form.
func ValuationFormPage(s Shell, f ValuationForm) templ.Component {
	return Screen(s, valuationFormPage(f))
}

// valuationFormPage fills the page, under the valuations in the
// breadcrumb.
func valuationFormPage(f ValuationForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.ValuationNewTitle), Sub: ds.M(i18n.ValuationNewLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ValuationTitle), Href: ValuationsPath}, {Label: ds.M(i18n.ValuationNewTitle)}}}
	notice := orderEntryNotice(false, f.Refusal)
	switch {
	case f.Barred:
		return barredPage(header, i18n.ValuationBarredTitle, i18n.ValuationBarred)
	case f.NoPlant:
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.ValuationNoPlant),
			Body: ds.M(i18n.ValuationNoPlantHint)}}
	case f.Plant == "":
		return ds.FormPage{Header: header, Notice: notice, Form: valuationPlantChoice(f)}
	case f.NoCurrency:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "valuation-no-currency", Title: ds.M(i18n.ValuationNoCurrencyTitle),
			Body: ds.M(i18n.ValuationNoCurrency), Items: []ds.Link{{Label: ds.M(i18n.ValuationOtherPlant), Href: NewValuationFor(f.Values[FieldMaterial], "")}}}}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ValuationPlant), Value: ds.Data(f.PlantName)},
		{Label: ds.M(i18n.ValuationCompany), Value: code(f.Company)}, {Label: ds.M(i18n.ValuationCurrency), Value: code(f.Currency)}}}
	return ds.FormPage{Header: header, Notice: notice, Form: valuationForm(f)}
}

// valuationPlantChoice asks for the plant first: a plain GET form, so the
// chosen plant is an address; the material typed so far goes with it.
func valuationPlantChoice(f ValuationForm) ds.Form {
	return ds.Form{ID: "valuation-plant", Action: NewValuationPath, Get: true,
		Sections: []ds.Section{{Help: ds.M(i18n.ValuationChooseHelp), Fields: []ds.Field{
			{Kind: ds.SelectField, ID: "valuation-plant-choice", Name: FieldPlant, Label: ds.M(i18n.ValuationPlant), Required: true, Options: options(f.Plants)},
			materialSearch(ds.Field{ID: "valuation-plant-material", Name: FieldMaterial, Label: ds.M(i18n.ValuationMaterial), Help: ds.M(i18n.ValuationMaterialHint),
				Value: f.Values[FieldMaterial], Code: true, Optional: true, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}, f.Materials),
		}}},
		Actions: ds.Button{Label: ds.M(i18n.ValuationChooseSubmit), Kind: ds.Primary, Submit: true}}
}

// valuationForm is the form itself: a real form posting the CSRF token,
// its own idempotency key and the plant, a summary of what is wrong
// first, and its one primary button.
func valuationForm(f ValuationForm) ds.Form {
	fields := []ds.Field{
		materialSearch(ds.Field{ID: "valuation-material", Name: FieldMaterial, Label: ds.M(i18n.ValuationMaterial), Help: ds.M(i18n.ValuationMaterialHint),
			Code: true, Required: true, Attrs: templ.Attributes{"autocomplete": "off"}}, f.Materials),
		{ID: "valuation-class", Name: FieldValuationClass, Label: ds.M(i18n.ValuationClassLabel), Help: ds.M(i18n.ValuationClassNewHint), Code: true,
			Required: true, Attrs: templ.Attributes{"autocomplete": "off"}, Pick: f.Classes.Choose(f.Values[FieldValuationClass], false, "")},
		{Kind: ds.SelectField, ID: "valuation-control", Name: FieldValuationControl, Label: ds.M(i18n.ValuationControl),
			Help: ds.M(i18n.ValuationControlHint), Required: true, Options: valuationControls(f.Values[FieldValuationControl])},
		{Kind: ds.AmountField, ID: "valuation-price", Name: FieldValuationPrice, Label: ds.M(i18n.ValuationPriceLabel), Help: ds.M(i18n.ValuationPriceNewHint),
			Unit: f.Currency, Required: true},
		{ID: "valuation-per", Name: FieldValuationPriceUnit, Label: ds.M(i18n.ValuationPer), Help: ds.M(i18n.ValuationPerHint), Optional: true,
			Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}},
	}
	var wrong []ds.Link
	for i := range fields {
		fields[i] = saidField(f.Values, f.Errors, fields[i])
		if _, bad := f.Errors[fields[i].Name]; bad {
			wrong = append(wrong, ds.Link{Label: fields[i].Label, Href: "#" + fields[i].ID})
		}
	}
	form := ds.Form{ID: "valuation-form", Action: NewValuationPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldPlant, Value: f.Plant}},
		Sections: []ds.Section{{Title: ds.M(i18n.ValuationFormSection), Help: ds.M(i18n.ValuationFormHelp), Fields: fields}},
		Actions: ds.Region{Row: true, Body: ds.Group(
			ds.Button{Label: ds.M(i18n.ValuationSave), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "valuation-save"}},
			ds.Button{Label: ds.M(i18n.ValuationOtherPlant), Kind: ds.Subtle, Href: NewValuationFor(f.Values[FieldMaterial], "")})}}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "valuation-errors", Title: ds.M(i18n.ValuationFormErrors), Items: wrong}
	}
	return form
}

// valuationControls are the price controls to choose from, the chosen
// one (else the moving average, the first) selected.
func valuationControls(chosen string) []ds.Option {
	return []ds.Option{
		{Value: "moving_average", Label: ds.M(i18n.ValuationMoving), Selected: chosen == "moving_average"},
		{Value: "standard", Label: ds.M(i18n.ValuationStandard), Selected: chosen == "standard"},
	}
}
