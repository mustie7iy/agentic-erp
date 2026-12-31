package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A partner's master data changes that wait for approval (ADR-0040,
// T73k; lane scrsales): the request of a new bank account, of the end of
// one, and of a change of its name, legal name, language or tax numbers. Each opens a
// pending partner change whose approval request decides it; the
// supplier's page lists them. An account number typed goes to the API
// and nowhere else: a form shown again asks for it again.

// The pages' addresses under a partner's and the verb that ends an
// account.
const (
	BankAccountsSub = "bank-accounts"
	BankAccountEnd  = "end"
	PartnerChange   = "change"
)

// FieldBankPurpose is the form's account's use.
const FieldBankPurpose = "purpose"

// The uses of an account the form offers, the API's default first.
var bankPurposeChoices = []EnumValue{{"payments", i18n.SupplierAccountPayments}, {"collections", i18n.SupplierAccountCollections}}

// NewBankAccountPath is the form that requests a new account of the
// partner, BankAccountPath an account's page, PartnerChangePath the form
// that requests a change of its master data.
func NewBankAccountPath(partner string) string {
	return SuppliersPath + "/" + partner + "/" + BankAccountsSub + "/new"
}

// BankAccountPath is an account's page.
func BankAccountPath(partner, account string) string {
	return SuppliersPath + "/" + partner + "/" + BankAccountsSub + "/" + account
}

// SupplierPagePath is a partner's page under the suppliers' list.
func SupplierPagePath(partner string) string { return SuppliersPath + "/" + partner }

// PartnerChangePath is the master data change's form.
func PartnerChangePath(partner string) string {
	return SuppliersPath + "/" + partner + "/" + PartnerChange
}

// PartnerChangeForm is a request's form: the partner's number and page,
// what was sent by field and what is wrong with it, and the API's
// refusal; Barred: the person may not ask for it; Nothing: what was sent
// changes nothing.
type PartnerChangeForm struct {
	SupplierForm
	Number, Partner string
	Nothing         bool
}

// NewBankAccount is the new account's form.
func NewBankAccount(s Shell, f PartnerChangeForm) templ.Component {
	return Screen(s, partnerChangePage(f, i18n.BankChangeTitle, i18n.BankChangeLead, partnerForm{id: "bank-change-form",
		action: NewBankAccountPath(f.Partner), back: SupplierPagePath(f.Partner), submit: i18n.BankChangeSubmit, sections: bankChangeSections}))
}

// MasterDataChange is the master data change's form.
func MasterDataChange(s Shell, f PartnerChangeForm) templ.Component {
	return Screen(s, partnerChangePage(f, i18n.PartnerChangeTitle, i18n.PartnerChangeLead, partnerForm{id: "partner-change-form",
		action: PartnerChangePath(f.Partner), back: SupplierPagePath(f.Partner), submit: i18n.PartnerChangeSubmit, sections: partnerChangeSections, taxes: true}))
}

// bankChangeSections are the new account's: the account, then why.
var bankChangeSections = []supplierSection{
	{title: i18n.SupplierFormBank, help: i18n.BankChangeHelp, fields: []supplierInput{
		{name: FieldSupplierBankScheme, label: i18n.SupplierAccountScheme, kind: ds.SelectField, required: true},
		{name: FieldSupplierBankNumber, label: i18n.SupplierFormBankNumber, help: i18n.SupplierBankNumberHint, code: true, required: true},
		{name: FieldSupplierBankBIC, label: i18n.SupplierBankBIC, help: i18n.SupplierBankBICHint, code: true},
		{name: FieldSupplierBankInst, label: i18n.SupplierBankInstitution, help: i18n.SupplierBankInstitutionHint, code: true},
		{name: FieldSupplierBankTransit, label: i18n.SupplierBankTransit, help: i18n.SupplierBankTransitHint, code: true},
		{name: FieldSupplierBankCountry, label: i18n.SupplierAccountCountry, help: i18n.SupplierCountryHint, code: true, required: true},
		{name: FieldSupplierBankHolder, label: i18n.SupplierAccountHolder, help: i18n.SupplierBankHolderHint, required: true},
		{name: FieldSupplierBankFrom, label: i18n.SupplierValidFrom, kind: ds.DateField, required: true},
		{name: FieldBankPurpose, label: i18n.SupplierAccountPurpose, kind: ds.SelectField},
	}},
	{title: i18n.SupplierFormReason, fields: []supplierInput{
		{name: FieldSupplierReason, label: i18n.SupplierFormReason, kind: ds.TextAreaField, required: true, wide: true},
	}},
}

// partnerChangeSections are the master data change's: the names and the
// language, then why.
var partnerChangeSections = []supplierSection{
	{title: i18n.PartnerChangeSection, help: i18n.PartnerChangeHelp, fields: []supplierInput{
		{name: FieldSupplierFullName, label: i18n.SupplierName, required: true, wide: true},
		{name: FieldSupplierLegalName, label: i18n.SupplierLegalName, help: i18n.PartnerChangeEmptyHint, wide: true},
		{name: FieldSupplierLanguage, label: i18n.SupplierLanguage, help: i18n.SupplierLanguageHint, code: true},
	}},
	{title: i18n.SupplierFormReason, fields: []supplierInput{
		{name: FieldSupplierReason, label: i18n.SupplierFormReason, kind: ds.TextAreaField, required: true, wide: true},
	}},
}

// partnerChangePage is a request's page, or why there is no form.
func partnerChangePage(f PartnerChangeForm, title, lead i18n.Key, pf partnerForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: append(supplierCrumbs(ds.Raw(f.Number)), ds.Crumb{Label: ds.M(title)}), Title: ds.M(title),
		Code: f.Number, Sub: ds.M(lead)}
	header.Breadcrumb[1].Href = pf.back
	if f.Barred {
		return barredPage(header, i18n.PartnerChangeBarredTitle, i18n.PartnerChangeBarred)
	}
	p := ds.FormPage{Header: header, Form: newPartnerForm(f.SupplierForm, pf)}
	switch {
	case f.Refusal != nil:
		p.Notice = RefusalMessage(*f.Refusal)
	case f.Nothing:
		p.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SalesDataNothingTitle), Body: ds.M(i18n.PartnerChangeNothing)}
	}
	return p
}

// BankAccountPage is an account's page: the partner, the account as the
// API answers it (masked), the form that ends it (nil: none), why there
// is none, and the API's refusal of the end.
type BankAccountPage struct {
	Number, Partner string
	Account         SupplierAccount
	Ended           *time.Time
	End             *SupplierAction
	EndDate         string
	EndDateError    i18n.Key
	Why             i18n.Key
	Refusal         *Refusal
}

// BankAccount is the account's page on the document template.
func BankAccount(s Shell, p BankAccountPage) templ.Component { return Screen(s, bankAccountPage(p)) }

// bankAccountPage fills it.
func bankAccountPage(p BankAccountPage) ds.DocumentPage {
	a := p.Account
	back := SupplierPagePath(p.Partner)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SupplierTitle), Href: SuppliersPath}, {Label: ds.Raw(p.Number), Href: back},
		{Label: ds.M(i18n.BankAccountTitle)}}, Title: ds.M(i18n.BankAccountTitle), Code: Masked(a.Last4), Sub: ds.Raw(a.Holder)}
	facts := []ds.Fact{{Label: ds.M(i18n.SupplierAccountScheme), Value: labelMsg(a.Scheme)}, {Label: ds.M(i18n.SupplierAccountBank), Value: supplierBank(a)},
		{Label: ds.M(i18n.SupplierAccountCountry), Value: code(a.Country)}, {Label: ds.M(i18n.SupplierAccountPurpose), Value: labelMsg(a.Purpose)},
		{Label: ds.M(i18n.SupplierValidFrom), Value: ds.Date(a.From)}, {Label: ds.M(i18n.SupplierValidTo), Value: until(a.To)}}
	if p.Ended != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.BankAccountEndedAt), Value: ds.DateTime(*p.Ended)})
	}
	var notice templ.Component
	if p.Refusal != nil {
		notice = RefusalMessage(*p.Refusal)
	}
	d := ds.Decisions{Label: ds.M(i18n.SupplierActionsTitle)}
	if p.Why != "" {
		d.Note = ds.Note{Body: ds.M(p.Why)}
	}
	if e := p.End; e != nil {
		field := commentField("bank-end-text", i18n.SupplierFormReason, i18n.SupplierReasonHint, e.Text, e.TextError)
		field.Required = true
		d.Forms = []ds.ActionForm{{ID: "bank-end", Action: e.Action, CSRF: e.CSRF, Hidden: sentHidden(e.ETag, e.Key), Help: ds.M(i18n.BankEndHint),
			Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "bank-end-date", Name: FieldValidTo, Label: ds.M(i18n.SupplierValidTo),
				Value: p.EndDate, Required: true}, p.EndDateError), field},
			Submit: ds.Button{Label: ds.M(i18n.BankEndButton), Kind: ds.DangerKind, Submit: true, Attrs: templ.Attributes{"id": "bank-end-button"}}}}
	}
	return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Group(ds.Card{Title: ds.M(i18n.BankAccountTitle), Body: ds.Facts{Items: facts, Rows: true}},
		d, ds.Link{Href: back, Label: ds.M(i18n.SalesDataBack)})}
}
