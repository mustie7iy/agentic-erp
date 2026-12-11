package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The new customer's form (ADR-0085's form template): the customer, and,
// each or none, its data in one company, its legal address and a tax
// identifier, as createBusinessPartner takes them with the customer role.
// Its fields are the new supplier's (suppliers_form.go) but the bank
// account, under the customers' words; the tax identifier's value is
// never written back into the page.

// CustomerForm is the new customer's form: the suppliers' form's values,
// and whether the person may not request a customer at all (no form).
type CustomerForm struct {
	SupplierForm
	Barred bool
}

// customerSections are the form's sections in their order: the
// supplier's fields the API takes of a customer too.
var customerSections = partnerSections(partnerKeys{main: i18n.CustomerFormMain, mainHelp: i18n.CustomerFormMainHelp, reason: i18n.CustomerFormReason,
	companies: i18n.CustomerCompaniesTitle, companyHelp: i18n.CustomerFormCompanyHelp, reconciliation: i18n.CustomerReconciliation,
	reconciliationHint: i18n.CustomerReconciliationHint, addressHelp: i18n.CustomerFormAddressHelp})

// customerFormOf is the new customer's form.
var customerFormOf = partnerForm{id: "customer-form", action: NewCustomerPath, back: CustomersPath, sections: customerSections,
	submit: i18n.CustomerNewSubmit, confirm: i18n.SupplierFormTax}

// NewCustomer is the form that requests a new customer, under the
// customers' list.
func NewCustomer(s Shell, f CustomerForm) templ.Component {
	return Screen(s, newCustomerPage(f))
}

// newCustomerPage fills the form page: the API's refusal as its notice;
// for a person who may not request a customer, that alone and no form.
func newCustomerPage(f CustomerForm) templ.Component {
	title := ds.M(i18n.CustomerNewTitle)
	header := ds.PageHeader{Breadcrumb: customerCrumbs(title), Title: title, Sub: ds.M(i18n.CustomerNewLead)}
	if f.Barred {
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.CustomerBarredTitle), Body: ds.M(i18n.CustomerNewBarred)}}
	}
	p := ds.FormPage{Header: header, Form: newPartnerForm(f.SupplierForm, customerFormOf)}
	if f.Refusal != nil {
		p.Notice = RefusalMessage(*f.Refusal)
	}
	return p
}
