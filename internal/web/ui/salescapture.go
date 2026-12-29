package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A sales order captured from a customer's purchase order document (ADR-0067
// As built T90a; lane scrsales): the company, the revenue account and
// output tax every item takes, and the document, a PDF or plain text,
// which erp-web streams to the API's signed upload path as it does a
// supplier invoice's (CapturePath) and captures into a draft order for a
// person to check and confirm. The texts are the i18n keys that begin
// with SalesCapture.

// SalesCapturePath is the form, posted to the same path; its fields
// besides FieldCompany and FieldFile.
const (
	SalesCapturePath        = SalesOrdersPath + "/capture"
	FieldCaptureAccount     = "account"
	FieldCaptureTaxCode     = "tax_code"
	FieldCaptureTaxLocation = "tax_jurisdiction"
)

// SalesCaptureForm is the form: the companies, what was typed, what is
// wrong with it and the API's refusal; the document is chosen again each
// time the form is shown.
type SalesCaptureForm struct {
	CSRF, Key                  string
	Companies                  []Option // nil: the companies could not be listed, so the form cannot be sent
	Account, TaxCode, Location string
	Errors                     map[string]i18n.Key
	Again                      bool
	Refusal                    *Refusal
	SentBefore                 string // this form's key was sent before: the order captured then, or SalesCapturePath when none was
	// The pick lists (ADR-0087), each of the company chosen: its accounts
	// searched, its tax codes of sales and the jurisdictions they levy
	// listed.
	Accounts, TaxCodes, Locations Lookup
}

// SalesCapture is the form's page.
func SalesCapture(s Shell, f SalesCaptureForm) templ.Component {
	return Screen(s, salesCapturePage(f))
}

// salesCapturePage fills it: without the companies there is no form to
// send, and the page says so.
func salesCapturePage(f SalesCaptureForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.SalesOrderListTitle), Href: SalesOrdersPath}, {Label: ds.M(i18n.SalesCaptureTitle)}},
		Title: ds.M(i18n.SalesCaptureTitle), Sub: ds.M(i18n.SalesCaptureLead)}
	if f.Companies == nil {
		return ds.DocumentPage{Header: header, Notice: salesCaptureNotices(f)}
	}
	return ds.FormPage{Header: header, Notice: salesCaptureNotices(f), Form: salesCaptureForm(f)}
}

// salesCaptureNotices are the API's refusal, that the form was sent
// before with the order captured then, that the document is to be chosen
// again, and that the companies could not be read.
func salesCaptureNotices(f SalesCaptureForm) templ.Component {
	return uploadNotices(uploadNotice{id: "sales-capture", refusal: f.Refusal, sentBefore: f.SentBefore, form: SalesCapturePath,
		sentLink: i18n.SalesCaptureSentOrder, again: f.Again, noCompanies: f.Companies == nil, refusedTitle: i18n.SalesCaptureRefused})
}

// salesCaptureForm is the multipart form: the CSRF token and the key
// first, the document last (CaptureForm says why). No code is typed
// from memory (ADR-0087): the account is searched in the company's
// accounts, the tax code and the jurisdiction chosen from its lists,
// which are asked for again when the company changes.
func salesCaptureForm(f SalesCaptureForm) ds.Form {
	company := ds.Field{Kind: ds.SelectField, ID: "sales-capture-company", Name: FieldCompany, Label: ds.M(i18n.CaptureCompany), Options: options(f.Companies)}
	if len(f.Companies) > 1 {
		company.Options = append([]ds.Option{{Label: ds.M(i18n.CaptureCompanyChoose)}}, company.Options...)
	}
	const of = "#sales-capture-company"
	fields := []templ.Component{
		msgError(company, f.Errors[FieldCompany]),
		picked(msgError(ds.Field{ID: "sales-capture-account", Name: FieldCaptureAccount, Label: ds.M(i18n.OrderEntryAccount), Help: ds.M(i18n.SalesCaptureAccountHint),
			Value: f.Account, Code: true, Required: true}, f.Errors[FieldCaptureAccount]), f.Accounts.Search(of)),
		picked(msgError(ds.Field{ID: "sales-capture-tax", Name: FieldCaptureTaxCode, Label: ds.M(i18n.OrderEntryTaxCode), Help: ds.M(i18n.SalesCaptureTaxHint),
			Value: f.TaxCode, Code: true, Optional: true}, f.Errors[FieldCaptureTaxCode]), f.TaxCodes.Choose(f.TaxCode, true, of)),
		picked(msgError(ds.Field{ID: "sales-capture-location", Name: FieldCaptureTaxLocation, Label: ds.M(i18n.SalesCaptureLocation),
			Help: ds.M(i18n.SalesCaptureLocationHint), Value: f.Location, Code: true, Optional: true}, f.Errors[FieldCaptureTaxLocation]),
			f.Locations.Choose(f.Location, true, of)),
		ds.File(msgError(ds.Field{ID: "sales-capture-file", Name: FieldFile, Label: ds.M(i18n.SalesCaptureFile), Help: ds.M(i18n.SalesCaptureFileHint)},
			f.Errors[FieldFile]), ""),
	}
	return ds.Form{Action: SalesCapturePath, Multipart: true, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Body: ds.Group(fields...),
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.SalesCaptureSubmit), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.SalesOrderBack), Kind: ds.Subtle, Href: SalesOrdersPath})}
}
