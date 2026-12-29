package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The new supplier's form (ADR-0085's form template): the supplier, and,
// each or none, its data in one company, its legal address, a tax
// identifier and a bank account, as createBusinessPartner takes them.
// The tax identifier's value and the bank account's number are never
// written back into the page: a form shown again asks for them again.

// The form's fields, by the names it posts them under.
const (
	FieldSupplierKind        = "kind"
	FieldSupplierFullName    = "name"
	FieldSupplierLegalName   = "legal_name"
	FieldSupplierCountry     = "country_code"
	FieldSupplierLanguage    = "language"
	FieldSupplierReason      = "reason"
	FieldSupplierAccount     = "reconciliation_account"
	FieldSupplierTerm        = "payment_term_code"
	FieldSupplierLine1       = "address_line1"
	FieldSupplierLine2       = "address_line2"
	FieldSupplierCity        = "address_city"
	FieldSupplierPostalCode  = "address_postal_code"
	FieldSupplierRegion      = "address_region"
	FieldSupplierAddressFrom = "address_valid_from"
	FieldSupplierTaxScheme   = "tax_scheme"
	FieldSupplierTaxValue    = "tax_value"
	FieldSupplierBankScheme  = "bank_account_scheme"
	FieldSupplierBankNumber  = "bank_account_number"
	FieldSupplierBankBIC     = "bank_bic"
	FieldSupplierBankInst    = "bank_institution_number"
	FieldSupplierBankTransit = "bank_transit_number"
	FieldSupplierBankCountry = "bank_country_code"
	FieldSupplierBankHolder  = "bank_holder_name"
	FieldSupplierBankFrom    = "bank_valid_from"
	FieldSupplierConfirm     = "confirm_duplicate"
)

// SupplierSecret are the fields whose values the page never writes back:
// a tax identifier's value and a bank account's number.
var SupplierSecret = map[string]bool{FieldSupplierTaxValue: true, FieldSupplierBankNumber: true}

// PartnerLists are the pick lists of a new partner's form (lookups.go,
// ADR-0087): the countries, the languages and the payment terms listed,
// the accounts of the company chosen searched. A partner's change forms
// hold the countries and the languages alone, the lists the workspace
// ships.
type PartnerLists struct {
	Country, Language, Terms, Accounts Lookup
	// TaxSchemes are the tax number schemes the tenant's partners hold
	// already: suggestions of the scheme's typed field, never a closed
	// list, which waits for a defined set of schemes per country (ADR-0087,
	// lane lks).
	TaxSchemes Lookup
}

// partnerTaxSchemes is the id of the list of schemes a new partner's
// tax number scheme suggests.
const partnerTaxSchemes = "partner-tax-schemes"

// pick is the pick list of the form's field that holds value: the
// partner's country a required drop-down, the bank's country one that
// is required where its form requires it (a new account's), the
// language and the payment term optional ones, the reconciliation
// account a search of the company chosen; none for a field that is
// typed.
func (l PartnerLists) pick(name, value string, required bool) *ds.Pick {
	switch name {
	case FieldSupplierCountry:
		return l.Country.Choose(value, false, "")
	case FieldSupplierBankCountry:
		return l.Country.Choose(value, !required, "")
	case FieldSupplierLanguage:
		return l.Language.Choose(value, true, "")
	case FieldSupplierTerm:
		return l.Terms.Choose(value, true, "")
	case FieldSupplierAccount:
		return l.Accounts.Search("#" + supplierFieldID(FieldCompany))
	}
	return nil
}

// SupplierForm is the new supplier's form: what the person sent by
// field, what is wrong with each, the companies to choose from (nil: the
// company's data is not offered), the pick lists of its fields, whether
// the page asks to confirm a possible duplicate and whether the person
// did, and the API's refusal.
type SupplierForm struct {
	PartnerLists
	CSRF, Key          string
	Companies          []Option
	Values             map[string]string
	Errors             map[string]i18n.Key
	Confirm, Confirmed bool
	Refusal            *Refusal
	Barred             bool // the person may not request suppliers: no form
}

// The kinds of partner and the account number schemes the form offers,
// the first the default.
var (
	supplierKindChoices   = []EnumValue{{"organization", i18n.SupplierKindOrganization}, {"person", i18n.SupplierKindPerson}}
	supplierSchemeChoices = []EnumValue{{"iban", i18n.SupplierSchemeIBAN}, {"domestic", i18n.SupplierSchemeDomestic}, {"ca", i18n.SupplierSchemeCA}}
)

// supplierInput is one field of the form: its name, label and hint, and
// how it is typed.
type supplierInput struct {
	name        string
	label, help i18n.Key
	kind        string
	required    bool
	code        bool
	wide        bool
}

// supplierSection is a group of the form's fields; company is the one
// offered only with companies to choose from.
type supplierSection struct {
	title, help i18n.Key
	company     bool
	fields      []supplierInput
}

// partnerKeys are a role's words in the sections a partner's form has
// whatever its role.
type partnerKeys struct {
	main, mainHelp, reason, companies, companyHelp, reconciliation, reconciliationHint, addressHelp i18n.Key
}

// partnerSections are the sections of a new partner's form in the role's
// words: its main data, its data in a company, its address and its tax
// number.
func partnerSections(k partnerKeys) []supplierSection {
	return []supplierSection{
		{title: k.main, help: k.mainHelp, fields: []supplierInput{
			{name: FieldSupplierKind, label: i18n.SupplierKind, kind: ds.SelectField, required: true},
			{name: FieldSupplierFullName, label: i18n.SupplierName, help: i18n.SupplierNameHint, required: true},
			{name: FieldSupplierLegalName, label: i18n.SupplierLegalName, help: i18n.SupplierLegalNameHint},
			{name: FieldSupplierCountry, label: i18n.SupplierCountry, help: i18n.SupplierCountryHint, required: true, code: true},
			{name: FieldSupplierLanguage, label: i18n.SupplierLanguage, help: i18n.SupplierLanguageHint, code: true},
			{name: FieldSupplierReason, label: k.reason, help: i18n.SupplierReasonHint, kind: ds.TextAreaField, required: true, wide: true},
		}},
		{title: k.companies, help: k.companyHelp, company: true, fields: []supplierInput{
			{name: FieldCompany, label: i18n.InvoiceCompany, kind: ds.SelectField},
			{name: FieldSupplierAccount, label: k.reconciliation, help: k.reconciliationHint, code: true},
			{name: FieldSupplierTerm, label: i18n.SupplierTerm, help: i18n.SupplierTermHint, code: true},
		}},
		{title: i18n.SupplierFormAddress, help: k.addressHelp, fields: []supplierInput{
			{name: FieldSupplierLine1, label: i18n.SupplierLine1, help: i18n.SupplierLine1Hint, wide: true},
			{name: FieldSupplierLine2, label: i18n.SupplierLine2, help: i18n.SupplierLine1Hint, wide: true},
			{name: FieldSupplierCity, label: i18n.SupplierCity, help: i18n.SupplierCityHint},
			{name: FieldSupplierPostalCode, label: i18n.SupplierPostalCode, help: i18n.SupplierPostalCodeHint},
			{name: FieldSupplierRegion, label: i18n.SupplierRegion, help: i18n.SupplierCityHint},
			{name: FieldSupplierAddressFrom, label: i18n.SupplierValidFrom, kind: ds.DateField},
		}},
		{title: i18n.SupplierFormTax, help: i18n.SupplierFormTaxHelp, fields: []supplierInput{
			{name: FieldSupplierTaxScheme, label: i18n.SupplierTaxScheme, help: i18n.SupplierTaxSchemeHint, code: true},
			{name: FieldSupplierTaxValue, label: i18n.SupplierFormTaxValue, help: i18n.SupplierTaxValueHint, code: true},
		}},
	}
}

// supplierSections are the form's sections in their order: a partner's,
// then its bank account.
var supplierSections = append(partnerSections(partnerKeys{main: i18n.SupplierFormMain, mainHelp: i18n.SupplierFormMainHelp, reason: i18n.SupplierFormReason,
	companies: i18n.SupplierCompaniesTitle, companyHelp: i18n.SupplierFormCompanyHelp, reconciliation: i18n.SupplierReconciliation,
	reconciliationHint: i18n.SupplierReconciliationHint, addressHelp: i18n.SupplierFormAddressHelp}),
	supplierSection{title: i18n.SupplierFormBank, help: i18n.SupplierFormBankHelp, fields: []supplierInput{
		{name: FieldSupplierBankScheme, label: i18n.SupplierAccountScheme, kind: ds.SelectField},
		{name: FieldSupplierBankNumber, label: i18n.SupplierFormBankNumber, help: i18n.SupplierBankNumberHint, code: true},
		{name: FieldSupplierBankBIC, label: i18n.SupplierBankBIC, help: i18n.SupplierBankBICHint, code: true},
		{name: FieldSupplierBankInst, label: i18n.SupplierBankInstitution, help: i18n.SupplierBankInstitutionHint, code: true},
		{name: FieldSupplierBankTransit, label: i18n.SupplierBankTransit, help: i18n.SupplierBankTransitHint, code: true},
		{name: FieldSupplierBankCountry, label: i18n.SupplierAccountCountry, help: i18n.SupplierCountryHint, code: true},
		{name: FieldSupplierBankHolder, label: i18n.SupplierAccountHolder, help: i18n.SupplierBankHolderHint},
		{name: FieldSupplierBankFrom, label: i18n.SupplierValidFrom, kind: ds.DateField},
	}})

// NewSupplier is the form that requests a new supplier, under the
// suppliers' list.
func NewSupplier(s Shell, f SupplierForm) templ.Component {
	return Screen(s, newSupplierPage(f))
}

// newSupplierPage fills the form page: the API's refusal as its notice.
// A person who may not request suppliers is told so in place of the form.
func newSupplierPage(f SupplierForm) templ.Component {
	title := ds.M(i18n.SupplierNewTitle)
	header := ds.PageHeader{Breadcrumb: supplierCrumbs(title), Title: title, Sub: ds.M(i18n.SupplierNewLead)}
	if f.Barred {
		return barredPage(header, i18n.SupplierBarredTitle, i18n.SupplierBarred)
	}
	p := ds.FormPage{Header: header, Form: supplierForm(f)}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	return p
}

// supplierFieldID is the id of the form's field of the name.
func supplierFieldID(name string) string { return "supplier-" + name }

// partnerForm is what tells one role's form of a new partner from
// another's (the suppliers', the customers'): its id, address, sections,
// button and the way back, and the section that asks to confirm a
// possible duplicate.
type partnerForm struct {
	id, action, back string
	sections         []supplierSection
	submit, confirm  i18n.Key
}

// supplierFormOf is the new supplier's.
var supplierFormOf = partnerForm{id: "supplier-form", action: NewSupplierPath, back: SuppliersPath, sections: supplierSections,
	submit: i18n.SupplierNewSubmit, confirm: i18n.SupplierFormTax}

// supplierForm is the form itself.
func supplierForm(f SupplierForm) ds.Form { return newPartnerForm(f, supplierFormOf) }

// newPartnerForm is a role's form: a real form posting the CSRF token
// and its own idempotency key; a summary of what is wrong first, linking
// to each field; its one primary button, and the way back.
func newPartnerForm(f SupplierForm, pf partnerForm) ds.Form {
	form := ds.Form{ID: pf.id, Action: pf.action, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Actions: ds.Group(ds.Button{Label: ds.M(pf.submit), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.SupplierNewCancel), Href: pf.back})}
	var wrong []ds.Link
	for _, sec := range pf.sections {
		if sec.company && f.Companies == nil {
			continue
		}
		section := ds.Section{Title: ds.M(sec.title), Help: ds.M(sec.help)}
		for _, in := range sec.fields {
			section.Fields = append(section.Fields, supplierField(f, in))
			if f.Errors[in.name] != "" {
				wrong = append(wrong, ds.Link{Label: ds.M(in.label), Href: "#" + supplierFieldID(in.name)})
			}
		}
		if sec.title == pf.confirm && f.Confirm {
			section.Fields = append(section.Fields, ds.Field{Kind: ds.CheckboxField, ID: supplierFieldID(FieldSupplierConfirm), Name: FieldSupplierConfirm,
				Label: ds.M(i18n.SupplierConfirmDuplicate), Help: ds.M(i18n.SupplierConfirmDuplicateHint), Checked: f.Confirmed, Wide: true})
		}
		form.Sections = append(form.Sections, section)
	}
	if len(wrong) > 0 {
		form.Errors = &ds.Message{ID: "supplier-errors", Title: ds.M(i18n.SupplierFormErrors), Items: wrong}
	}
	if f.TaxSchemes.searched() {
		form.Body = f.TaxSchemes.SharedList(partnerTaxSchemes)
	}
	return form
}

// supplierField is one field with what the person sent and what is wrong
// with it; a secret one is always empty, and the browser is asked not to
// keep it.
func supplierField(f SupplierForm, in supplierInput) ds.Field {
	field := ds.Field{Kind: in.kind, ID: supplierFieldID(in.name), Name: in.name, Label: ds.M(in.label), Help: keyMsg(in.help), Value: f.Values[in.name],
		Required: in.required, Code: in.code, Wide: in.wide, Pick: f.pick(in.name, f.Values[in.name], in.required)}
	switch in.name {
	case FieldSupplierKind:
		field.Options = choices("", supplierKindChoices, field.Value)
	case FieldSupplierBankScheme:
		field.Options = choices("", supplierSchemeChoices, field.Value)
	case FieldBankPurpose:
		field.Options = choices("", bankPurposeChoices, field.Value)
	case FieldCompany:
		field.Options = append([]ds.Option{{Value: "", Label: ds.M(i18n.SupplierFormNoCompany)}}, options(f.Companies)...)
	}
	if in.name == FieldSupplierTaxScheme && f.TaxSchemes.searched() {
		field.Attrs = templ.Attributes{"list": partnerTaxSchemes, "autocomplete": "off"} // suggestions: any scheme is still sent
	}
	if SupplierSecret[in.name] {
		field.Value, field.Attrs = "", templ.Attributes{"autocomplete": "off"}
	}
	return msgError(field, f.Errors[in.name])
}
