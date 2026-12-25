package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewBilling is the form that bills a sales order (ADR-0085): the order
// with what is ordered, delivered and billed of each item, as the API
// counts them, and the billing date. Without an order it says where an
// order is billed from; for a person who may not bill it says so and
// offers no form.
func NewBilling(s Shell, f BillingForm) templ.Component {
	return Screen(s, billingFormPage(f))
}

// billingFormPage fills the page: the form template, or the document
// template with a message alone where there is no form to fill.
func billingFormPage(f BillingForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.BillingNav), Href: BillingPath}, {Label: ds.M(i18n.BillingNewTitle)}},
		Title:      ds.M(i18n.BillingNewTitle), Sub: ds.M(i18n.BillingNewLead),
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.BillingBarredTitle, i18n.BillingBarred)
	case f.NoOrder, f.Invalid:
		body := ds.M(i18n.BillingNoOrder)
		if f.Invalid {
			body = ds.M(i18n.FilterInvalid)
		}
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.BillingNoOrderTitle), Body: body,
			Actions: ds.Link{Label: ds.M(i18n.BillingOrdersLink), Href: SalesOrdersPath, Inline: true}}}
	}
	var notices []templ.Component
	if f.Refusal != nil {
		notices = append(notices, RefusalMessage(*f.Refusal))
	}
	if f.OrderRefusal != nil {
		notices = append(notices, RefusalMessage(*f.OrderRefusal))
	}
	return ds.FormPage{Header: header, Notice: noticeGroup(notices), Form: ds.Form{
		ID: "billing-form", Action: NewBillingPath, CSRF: f.CSRF,
		Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: BillingOrder, Value: f.OrderID}},
		Sections: []ds.Section{{Title: ds.M(i18n.BillingNewSection), Fields: []ds.Field{msgError(ds.Field{Kind: ds.DateField, ID: "billing-date",
			Name: FieldDate, Label: ds.M(i18n.BillingDate), Help: ds.M(i18n.BillingNewDateHint), Value: f.Date, Optional: true}, f.DateError)}}},
		Body:    billingOrderCard(f.Order),
		Actions: ds.Button{Label: ds.M(i18n.BillingNew), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "billing-submit"}},
	}}
}

// billingOrderCard is the order the form bills: its key facts and its
// items with what is ordered, delivered and billed of each; nothing where
// it was not read.
func billingOrderCard(o *BillingOrderView) templ.Component {
	if o == nil {
		return nil
	}
	t := ds.Table{
		Caption: ds.M(i18n.BillingItemsTitle),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.LineDescription, i18n.BillingOrdered, i18n.BillingDelivered, i18n.BillingBilled},
			i18n.BillingOrdered, i18n.BillingDelivered, i18n.BillingBilled),
		Density: "compact",
	}
	for _, it := range o.Items {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(it.No), ds.Data(it.Description), ds.Money(it.Ordered, it.Unit),
			ds.Money(it.Delivered, it.Unit), ds.Money(it.Billed, it.Unit)}})
	}
	facts := ds.Facts{Items: []ds.Fact{
		{Label: ds.M(i18n.BillingOrder), Value: ds.Link{Label: ds.Raw(o.Number), Href: o.Path, Code: true}},
		{Label: ds.M(i18n.BillingCustomer), Value: ds.Data(o.Customer)},
		{Label: ds.M(i18n.SalesOrderBillTo), Value: party(o.BillTo)},
		{Label: ds.M(i18n.SalesOrderPayer), Value: party(o.Payer)},
		{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(o.Company)},
		{Label: ds.M(i18n.BillingOrderDate), Value: ds.Date(o.Date)},
		{Label: ds.M(i18n.BillingAmount), Value: money(o.Amount)},
	}}
	return ds.Card{Title: ds.M(i18n.BillingNewOrderTitle), Body: ds.Group(facts, t)}
}
