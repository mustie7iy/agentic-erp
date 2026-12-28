package ui

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A supplier invoice entered without its document (createSupplierInvoice;
// lane scrpay): its header and its first item, not based on an order,
// created parked. The invoice's page then changes it and adds items as
// it does for a captured invoice. The gross and tax are what the supplier
// billed, typed as they stand on the paper; whether they agree with the
// items is the API's to say when it posts.

// The form's address and its fields besides FieldCompany.
const (
	NewInvoicePath       = InvoicesPath + "/new"
	FieldNewInvSupplier  = "supplier"
	FieldNewInvReference = "supplier_reference"
	FieldNewInvKind      = "kind"
	FieldNewInvDate      = "invoice_date"
	FieldNewInvCurrency  = "currency"
	FieldNewInvGross     = "gross"
	FieldNewInvTax       = "tax"
	FieldNewInvText      = "item_text"
	FieldNewInvQuantity  = "item_quantity"
	FieldNewInvUnit      = "item_unit"
	FieldNewInvAmount    = "item_amount"
	FieldNewInvTaxCode   = "item_tax_code"
	FieldNewInvAccount   = "item_account"
	FieldNewInvCenter    = "item_cost_center"
	newInvoiceID         = "newinvoice"
)

// NewInvoiceLists are the pick lists of the form's fields (lookups.go,
// ADR-0087): the suppliers, the company's accounts and its cost centers
// searched, the currencies, the units and the company's input tax codes
// listed.
type NewInvoiceLists struct {
	Supplier, Currency, Units, TaxCodes, Accounts, Centers Lookup
}

// NewInvoiceForm is the form: the companies, the pick lists of its
// fields, what was typed, what is wrong with it, and the API's refusal.
// Barred is the page of a person who may not enter invoices.
type NewInvoiceForm struct {
	NewInvoiceLists
	Barred    bool
	CSRF, Key string
	Companies []Option
	Values    map[string]string
	Errors    map[string]FormSaid
	Refusal   *Refusal
}

// NewInvoice is the form on the form template.
func NewInvoice(s Shell, f NewInvoiceForm) templ.Component {
	title := ds.M(i18n.NewInvTitle)
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvoicesTitle), Href: InvoicesPath}, {Label: title}}, Title: title,
		Sub: ds.M(i18n.NewInvLead)}
	if f.Barred {
		return Screen(s, barredPage(header, i18n.NewInvBarredTitle, i18n.NewInvBarred))
	}
	field := func(fd ds.Field, code bool) ds.Field {
		fd.ID, fd.Code = newInvoiceID+"-"+fd.Name, code
		return fd
	}
	company, v := "#"+newInvoiceID+"-company", f.Values
	head := []ds.Field{
		{Kind: ds.SelectField, ID: newInvoiceID + "-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
			Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.ScrChooseCompany)}}, options(f.Companies)...)},
		{Kind: ds.SelectField, ID: newInvoiceID + "-kind", Name: FieldNewInvKind, Label: ds.M(i18n.NewInvKind), Options: []ds.Option{
			{Value: "invoice", Label: ds.M(i18n.NewInvKindInvoice)}, {Value: "credit_memo", Label: ds.M(i18n.NewInvKindMemo)}}},
		field(ds.Field{Name: FieldNewInvSupplier, Label: ds.M(i18n.DPReqSupplier), Help: ds.M(i18n.DPReqSupplierHint), Required: true,
			Attrs: typed(""), Pick: f.Supplier.Search("")}, true),
		field(ds.Field{Name: FieldNewInvReference, Label: ds.M(i18n.NewInvReference), Help: ds.M(i18n.NewInvReferenceHint), Required: true}, true),
		field(ds.Field{Kind: ds.DateField, Name: FieldNewInvDate, Label: ds.M(i18n.NewInvDate), Required: true}, false),
		field(ds.Field{Name: FieldNewInvCurrency, Label: ds.M(i18n.DPReqCurrency), Help: ds.M(i18n.NewInvCurrencyHint), Required: true,
			Pick: f.Currency.Choose(v[FieldNewInvCurrency], false, "")}, true),
		field(ds.Field{Kind: ds.AmountField, Name: FieldNewInvGross, Label: ds.M(i18n.NewInvGross), Help: ds.M(i18n.NewInvGrossHint), Required: true}, false),
		field(ds.Field{Kind: ds.AmountField, Name: FieldNewInvTax, Label: ds.M(i18n.NewInvTax), Help: ds.M(i18n.NewInvTaxHint), Required: true}, false),
	}
	item := []ds.Field{
		field(ds.Field{Name: FieldNewInvText, Label: ds.M(i18n.ExpText), Optional: true}, false),
		field(ds.Field{Name: FieldNewInvQuantity, Label: ds.M(i18n.NewInvQuantity), Required: true, Attrs: templ.Attributes{"inputmode": "decimal"}}, false),
		field(ds.Field{Name: FieldNewInvUnit, Label: ds.M(i18n.NewInvUnit), Help: ds.M(i18n.NewInvUnitHint), Required: true,
			Pick: f.Units.Choose(v[FieldNewInvUnit], false, "")}, true),
		field(ds.Field{Kind: ds.AmountField, Name: FieldNewInvAmount, Label: ds.M(i18n.NewInvAmount), Help: ds.M(i18n.NewInvAmountHint), Required: true}, false),
		field(ds.Field{Name: FieldNewInvTaxCode, Label: ds.M(i18n.DPReqTaxCode), Optional: true,
			Pick: f.TaxCodes.Choose(v[FieldNewInvTaxCode], true, company)}, true),
		field(ds.Field{Name: FieldNewInvAccount, Label: ds.M(i18n.NewInvAccount), Help: ds.M(i18n.NewInvAccountHint), Required: true,
			Attrs: typed(""), Pick: f.Accounts.Search(company)}, true),
		field(ds.Field{Name: FieldNewInvCenter, Label: ds.M(i18n.ExpLineCenter), Help: ds.M(i18n.NewInvCenterHint), Optional: true,
			Attrs: typed(""), Pick: f.Centers.Search(company)}, true),
	}
	head, wrongHead := saidWrong(f.Values, f.Errors, head)
	item, wrongItem := saidWrong(f.Values, f.Errors, item)
	form := ds.Form{ID: newInvoiceID, Action: NewInvoicePath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.NewInvHeader), Fields: head}, {Title: ds.M(i18n.NewInvItem), Help: ds.M(i18n.NewInvItemHint), Fields: item}},
		Actions:  formActions(i18n.NewInvSubmit, newInvoiceID+"-submit", i18n.NewInvBack, InvoicesPath)}
	if wrong := slices.Concat(wrongHead, wrongItem); len(wrong) > 0 {
		form.Errors = &ds.Message{ID: newInvoiceID + "-errors", Title: ds.M(i18n.ScrFormErrors), Items: wrong}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return Screen(s, ds.FormPage{Header: header, Notice: notice, Form: form})
}
