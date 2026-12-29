package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The company's forms (createLegalEntity, updateLegalEntity; ADR-0003,
// ADR-0085's form template) on Finance's companies: a new company (its
// code, legal name, country, local currency and fiscal calendar, every
// one but the name immutable once created) and a company's change (its
// legal name alone). A new company starts inactive; its page activates
// it. Each form posts the CSRF token and its own idempotency key, the
// change the ETag it was opened at as If-Match.

// CompanyFormNewScreen is the form of a new company.
func CompanyFormNewScreen(s Shell, f CompanyFormNew) templ.Component {
	return Screen(s, companyFormNewPage(f))
}

// companyFormNewPage fills the page: no form for a person who may not
// create companies.
func companyFormNewPage(f CompanyFormNew) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MasterNavCompanies), Href: CompaniesPath}, {Label: ds.M(i18n.OrgUnitCompanyNew)}},
		Title:      ds.M(i18n.OrgUnitCompanyNew), Sub: ds.M(i18n.OrgUnitCompanyNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.OrgUnitBarredTitle, i18n.OrgUnitCompanyBarred)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{
		{ID: "company-new-code", Name: FieldOrgUnitCode, Label: ds.M(i18n.MasterCompanyCode), Help: ds.M(i18n.OrgUnitCompanyCodeHint), Required: true,
			Code: true, Attrs: orgUnitCodeAttrs("10")},
		companyFormNameField("company-new-name"),
		picked(ds.Field{ID: "company-new-country", Name: FieldCompanyFormCountry, Label: ds.M(i18n.MasterCompanyCountry),
			Help: ds.M(i18n.OrgUnitCompanyCountryHint), Required: true, Code: true, Attrs: orgUnitCodeAttrs("2")},
			f.Countries.Choose(f.Values[FieldCompanyFormCountry], false, "")),
		picked(ds.Field{ID: "company-new-currency", Name: FieldCompanyFormCurrency, Label: ds.M(i18n.MasterCompanyCurrency),
			Help: ds.M(i18n.OrgUnitCompanyCurrencyHint), Required: true, Code: true, Attrs: orgUnitCodeAttrs("3")},
			f.Currencies.Choose(f.Values[FieldCompanyFormCurrency], false, "")),
		{Kind: ds.SelectField, ID: "company-new-calendar", Name: FieldCompanyFormCalendar, Label: ds.M(i18n.OrgUnitCompanyCalendar),
			Help: ds.M(i18n.OrgUnitCompanyCalendarHint), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.OrgUnitCompanyCalendarChoose)}}, options(f.Calendars)...)}})
	form := ds.Form{ID: "company-new", Action: NewCompanyPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Errors: orgUnitErrors(wrong), Sections: []ds.Section{{Title: ds.M(i18n.OrgUnitCompanyWhat), Fields: fields}},
		Actions: formActions(i18n.OrgUnitCompanyCreate, "company-create", i18n.OrgUnitCompanyBack, CompaniesPath)}
	return ds.FormPage{Header: header, Notice: orgUnitRefusal(f.Refusal), Form: form}
}

// orgUnitCodeAttrs are a typed code's attributes: at most n characters, never
// completed by the browser.
func orgUnitCodeAttrs(n string) templ.Attributes {
	return templ.Attributes{"maxlength": n, "autocomplete": "off"}
}

// CompanyFormEditScreen is the form that changes a company's name.
func CompanyFormEditScreen(s Shell, f CompanyFormEdit) templ.Component {
	return Screen(s, companyFormEditPage(f))
}

// companyFormEditPage fills the page under the company's breadcrumb: no
// form for a person who may not change companies.
func companyFormEditPage(f CompanyFormEdit) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.MasterNavCompanies), Href: CompaniesPath}, {Label: ds.Raw(f.Code), Href: f.Company},
			{Label: ds.M(i18n.OrgUnitCompanyEdit)}},
		Title: ds.M(i18n.OrgUnitCompanyEdit), Code: f.Code, Sub: ds.M(i18n.OrgUnitCompanyEditLead),
	}
	if f.Barred {
		return barredPage(header, i18n.OrgUnitBarredTitle, i18n.OrgUnitCompanyBarredChange)
	}
	fields, wrong := saidWrong(f.Values, f.Errors, []ds.Field{companyFormNameField("company-name")})
	form := ds.Form{ID: "company-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Errors: orgUnitErrors(wrong),
		Sections: []ds.Section{{Title: ds.M(i18n.OrgUnitCompanyWhat), Fields: fields}},
		Actions:  formActions(i18n.OrgUnitSave, "company-save", i18n.OrgUnitCompanyBackTo, f.Company)}
	return ds.FormPage{Header: header, Notice: orgUnitRefusal(f.Refusal), Form: form}
}

// companyFormNameField is a company's legal name.
func companyFormNameField(id string) ds.Field {
	return ds.Field{ID: id, Name: FieldOrgUnitName, Label: ds.M(i18n.OrgUnitCompanyLegalName), Required: true, Wide: true,
		Attrs: templ.Attributes{"maxlength": "200"}}
}
