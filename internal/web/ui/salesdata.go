package ui

import (
	"net/url"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A customer's sales data in one company (ADR-0067 §13, T80f, V260;
// lane scrsales): its price group and its partial delivery rule, set up
// in a company the customer is set up in, or changed at the version
// read. The customer's page lists its sales data and leads here.

// CustomerSalesDataSub is the form's address under a customer's page.
const CustomerSalesDataSub = "sales-data"

// The form's fields (the price group is FieldPriceGroup): the partial delivery rule, the
// sales data changed ("" to set up) and the values it was read with,
// which a change compares with (the API refuses a change to what is
// already there).
const (
	FieldPartialDelivery = "partial_delivery"
	FieldSalesDataID     = "sales_data"
	FieldWasPriceGroup   = "was_price_group"
	FieldWasPartial      = "was_partial_delivery"
)

// PartialDeliveries are the partial delivery rules the form offers, the
// API's default first, and PartialDeliveryKeys their names.
var (
	PartialDeliveries   = []string{"allowed", "complete_item"}
	PartialDeliveryKeys = map[string]i18n.Key{"allowed": i18n.SalesDataPartialAllowed, "complete_item": i18n.SalesDataPartialComplete}
)

// CustomerSalesDataPath is the form of the customer's sales data in the
// company ("" to choose the company to set it up in).
func CustomerSalesDataPath(customer, company string) string {
	path := CustomersPath + "/" + customer + "/" + CustomerSalesDataSub
	if company == "" {
		return path
	}
	return path + "?" + url.Values{FieldCompany: {company}}.Encode()
}

// SalesDataForm is the form: the customer, the sales data changed (its
// id, company, version and the values read) or the companies to set it
// up in, what was typed, what is wrong with it and the API's refusal.
// The price group is chosen from the tenant's price groups (Groups).
// Barred: the person may not set sales data; None: the customer is set
// up in no company without sales data.
type SalesDataForm struct {
	Barred, None                       bool
	Number, CustomerPath               string
	Action, CSRF, ETag, Key            string
	SalesDataID, Company, CompanyID    string
	Companies                          []Option
	PriceGroup, WasPriceGroup          string
	Partial, WasPartial                string
	CompanyError, GroupError, PartialE i18n.Key
	Nothing                            i18n.Key
	Groups                             Lookup // the price groups' pick list (ADR-0087)
	Refusal                            *Refusal
}

// CustomerSalesData is the form on the form template.
func CustomerSalesData(s Shell, f SalesDataForm) templ.Component {
	return Screen(s, salesDataPage(f))
}

// salesDataPage is the form's page, or, with no form to fill, a page
// saying why.
func salesDataPage(f SalesDataForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: append(customerCrumbs(ds.Raw(f.Number)), ds.Crumb{Label: ds.M(i18n.SalesDataTitle)}),
		Title: ds.M(i18n.SalesDataTitle), Code: f.Number, Sub: ds.M(i18n.SalesDataLead)}
	switch {
	case f.Barred:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SalesDataBarredTitle), Body: ds.M(i18n.SalesDataBarred)}}
	case f.None:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Info, Title: ds.M(i18n.SalesDataNoneTitle), Body: ds.M(i18n.SalesDataNone)}}
	}
	page := ds.FormPage{Header: header}
	if f.Refusal != nil {
		page.Notice = RefusalMessage(*f.Refusal)
	} else if f.Nothing != "" {
		page.Notice = ds.Message{Tone: ds.Warning, Title: ds.M(i18n.SalesDataNothingTitle), Body: ds.M(f.Nothing)}
	}
	company := ds.Field{Kind: ds.SelectField, ID: "sales-data-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Required: true,
		Options: options(f.Companies)}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.SalesDataID != "" {
		company = ds.Field{ID: "sales-data-company", Label: ds.M(i18n.InvoiceCompany), Value: f.Company, ReadOnly: true}
		// The company goes back with the change, so a refused change is
		// shown again as the change of the same company's sales data.
		hidden = append(sentHidden(f.ETag, f.Key), ds.Hidden{Name: FieldCompany, Value: f.CompanyID}, ds.Hidden{Name: FieldSalesDataID, Value: f.SalesDataID},
			ds.Hidden{Name: FieldWasPriceGroup, Value: f.WasPriceGroup}, ds.Hidden{Name: FieldWasPartial, Value: f.WasPartial})
	}
	partial := make([]ds.Option, 0, len(PartialDeliveries))
	for _, v := range PartialDeliveries {
		partial = append(partial, ds.Option{Value: v, Label: ds.M(PartialDeliveryKeys[v]), Selected: v == f.Partial})
	}
	fields := []ds.Field{msgError(company, f.CompanyError),
		picked(msgError(ds.Field{ID: "sales-data-group", Name: FieldPriceGroup, Label: ds.M(i18n.CustomerPriceGroup), Help: ds.M(i18n.SalesDataGroupHint),
			Value: f.PriceGroup, Code: true, Optional: true}, f.GroupError), f.Groups.Choose(f.PriceGroup, true, "")),
		msgError(ds.Field{Kind: ds.SelectField, ID: "sales-data-partial", Name: FieldPartialDelivery, Label: ds.M(i18n.SalesDataPartial),
			Help: ds.M(i18n.SalesDataPartialHint), Options: partial, Required: true}, f.PartialE)}
	page.Form = ds.Form{ID: "sales-data-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.SalesDataSection), Fields: fields}},
		Actions:  formActions(i18n.SalesDataSave, "sales-data-submit", i18n.SalesDataBack, f.CustomerPath)}
	return page
}
