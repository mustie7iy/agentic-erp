package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The lane's two forms with lines (batch 118): a new request for
// quotation and a supplier's quotation recorded against one. Each is a
// real form of the design system posting the CSRF token and its own
// idempotency key; what a person typed is data, never translated, and
// stays on the form when it is refused.

// rfqBarred is a form's page for a person who may not manage requests:
// the notice, and no form.
func rfqBarred(header ds.PageHeader) ds.DocumentPage {
	return barredPage(header, i18n.RfqBarredTitle, i18n.RfqBarred)
}

// rfqField is a form's field with its error, by its name, and its value
// kept from translation.
func rfqField(errs map[string]i18n.Key, field ds.Field) ds.Field {
	if field.Attrs == nil {
		field.Attrs = templ.Attributes{}
	}
	field.Attrs["translate"] = "no"
	return msgError(field, errs[field.Name])
}

// NewRfq is a new request's form (createRfq) on the form template: its
// company, currency and due date, the suppliers invited by their
// numbers, and its items, or the requisition they are taken from.
func NewRfq(s Shell, f RfqForm) templ.Component {
	return Screen(s, rfqFormPage(f))
}

// rfqFormPage fills the page: the form, or for a person who may not
// manage requests the notice alone.
func rfqFormPage(f RfqForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.RfqTitle), Href: RfqsPath}, {Label: ds.M(i18n.RfqNewTitle)}},
		Title:      ds.M(i18n.RfqNewTitle), Sub: ds.M(i18n.RfqNewLead),
	}
	if f.Barred {
		return rfqBarred(header)
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: rfqForm(f)}
}

// rfqForm is the form. The send is its first button, so it is the one
// Enter presses in a field; a request from a requisition names it and
// has neither a currency nor lines of its own (the API takes both from
// the requisition).
func rfqForm(f RfqForm) ds.Form {
	fields := []ds.Field{rfqField(f.Errors, ds.Field{Kind: ds.SelectField, ID: "rfq-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
		Options: options(f.Companies), Required: true})}
	if f.Requisition == "" {
		fields = append(fields, picked(rfqField(f.Errors, ds.Field{ID: "rfq-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency),
			Help: ds.M(i18n.RfqCurrencyHint), Value: f.Currency, Code: true, Required: true, Attrs: templ.Attributes{"maxlength": "3"}}),
			f.Picks.Currency.Choose(f.Currency, false, "")))
	}
	suppliers := rfqField(f.Errors, ds.Field{Kind: ds.TextAreaField, ID: "rfq-suppliers", Name: FieldSuppliers, Label: ds.M(i18n.RfqSuppliersTitle),
		Help: ds.M(i18n.RfqSuppliersHint), Value: f.Suppliers, Required: true, Wide: true})
	if f.Wrong != "" {
		suppliers.Error = ds.M(f.Errors[FieldSuppliers], f.Wrong)
	}
	fields = append(fields, rfqField(f.Errors, ds.Field{Kind: ds.DateField, ID: "rfq-due", Name: FieldDueDate, Label: ds.M(i18n.RfqDue),
		Help: ds.M(i18n.RfqDueHint), Value: f.Due, Required: true}), suppliers)
	form := ds.Form{ID: "rfq-form", Action: NewRfqPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldRequisition, Value: f.Requisition}},
		Sections: []ds.Section{{Title: ds.M(i18n.RfqHeaderTitle), Fields: fields}}}
	buttons := []templ.Component{ds.Button{Label: ds.M(i18n.RfqCreateSubmit), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send"}}
	if f.Requisition != "" {
		form.Body = ds.Message{ID: "rfq-from-requisition", Title: ds.M(i18n.RfqFromRequisitionTitle), Body: ds.M(i18n.RfqFromRequisition),
			Items: []ds.Link{{Label: ds.M(i18n.RfqRequisition), Href: RequisitionPath(f.Requisition)}}}
	} else {
		form.Body = rfqLines(f)
		if f.Picks.Units.searched() {
			form.Body = ds.Group(f.Picks.Units.SharedList(rfqUnits), rfqLines(f))
		}
		if f.CanAdd {
			buttons = append(buttons, addLineButton("rfq-add-button"))
		}
	}
	form.Actions = ds.Group(buttons...)
	return form
}

// The selector of the form's company, which the accounts' search is
// asked with, and the id of the units the items' column offers.
const (
	rfqCompany = "#rfq-company"
	rfqUnits   = "rfq-units"
)

// pick is the pick list of an item's field: its unit from the column's
// list, its account and its key searched among the company's; none for
// another.
func (p RfqPicks) pick(name string) *ds.Pick {
	switch name {
	case FieldItemUnit:
		return p.Units.Shared(rfqUnits)
	case FieldItemAccount:
		return p.Accounts.Search(rfqCompany)
	case FieldRfqItemKey:
		return p.Keys.Search(rfqCompany)
	}
	return nil
}

// rfqLineFields are an item's fields in the form, in the order of their
// columns: its name, its column, whether it is a number or a code, and
// more of its input (the API's lengths; a date).
var rfqLineFields = []struct {
	name    string
	label   i18n.Key
	numeric bool
	code    bool
	attrs   map[string]any
}{
	{FieldRfqItemKey, i18n.RfqItemKey, false, true, map[string]any{"maxlength": "40"}},
	{FieldItemDescription, i18n.RfqItemDescription, false, false, map[string]any{"maxlength": "200"}},
	{FieldItemQuantity, i18n.RfqItemQuantity, true, false, map[string]any{"inputmode": "decimal"}},
	{FieldItemUnit, i18n.RfqItemUnit, false, true, map[string]any{"maxlength": "6"}},
	{FieldItemAccount, i18n.RfqItemAccount, false, true, nil},
	{FieldRfqItemDelivery, i18n.RfqItemDelivery, false, false, map[string]any{"type": "date"}},
}

// rfqLines are the form's items: a table of inputs, an item a row, each
// field with its error. A row left empty is no item.
func rfqLines(f RfqForm) ds.EditLines {
	lines := ds.EditLines{ID: "rfq-lines", Title: ds.M(i18n.RfqItemsTitle), Help: ds.M(i18n.RfqItemsHint), Error: keyMsg(f.Errors[FieldRfqItemKey]),
		Columns: []ds.Column{{Label: ds.M(i18n.RfqItemNo)}}}
	for _, fd := range rfqLineFields {
		lines.Columns = append(lines.Columns, ds.Column{Label: ds.M(fd.label), Numeric: fd.numeric})
	}
	for _, l := range f.Lines {
		values := map[string]string{FieldRfqItemKey: l.Key, FieldItemDescription: l.Description, FieldItemQuantity: l.Quantity, FieldItemUnit: l.Unit,
			FieldItemAccount: l.Account, FieldRfqItemDelivery: l.Delivery}
		line := ds.EditLine{Head: number(l.No)}
		for _, fd := range rfqLineFields {
			attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
			for k, v := range fd.attrs {
				attrs[k] = v
			}
			line.Cells = append(line.Cells, ds.EditCell{ID: "rfq-" + fd.name + "-" + strconv.Itoa(l.No), Name: fd.name, Value: values[fd.name],
				Numeric: fd.numeric, Code: fd.code, Error: keyMsg(l.Errors[fd.name]), Attrs: attrs, Pick: f.Picks.pick(fd.name)})
		}
		lines.Lines = append(lines.Lines, line)
	}
	return lines
}

// NewRfqQuotation records a supplier's quotation
// (createSupplierQuotation) on the form template: the supplier, one the
// request invites, its reference, the last day and the currency it
// quoted in, and a price for each item it prices.
func NewRfqQuotation(s Shell, f RfqQuoteForm) templ.Component {
	return Screen(s, rfqQuotePage(f))
}

// rfqQuotePage fills the page: the form; for a person who may not manage
// requests the notice alone; for a request that takes no quotation, that
// it does not.
func rfqQuotePage(f RfqQuoteForm) templ.Component {
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.RfqTitle), Href: RfqsPath}}
	if f.Back != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: f.Back})
	}
	header := ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(i18n.RfqQuoteTitle)}), Title: ds.M(i18n.RfqQuoteTitle), Code: f.Number,
		Sub: ds.M(i18n.RfqQuoteLead)}
	switch {
	case f.Barred:
		return rfqBarred(header)
	case f.Closed:
		notices := []templ.Component{ds.Message{Tone: ds.Warning, ID: "rfq-quote-closed", Title: ds.M(i18n.RfqQuoteClosedTitle), Body: ds.M(i18n.RfqQuoteClosed)}}
		if f.Refusal != nil {
			notices = append(notices, RefusalMessage(*f.Refusal))
		}
		return ds.DocumentPage{Header: header, Notice: ds.Group(notices...)}
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: rfqQuoteForm(f)}
}

// rfqQuoteForm is the form: the quotation's header, the request's items
// to read, and a line of price and price unit for each, the item's number
// sent hidden in the same order. A line left empty is an item the
// quotation leaves out.
func rfqQuoteForm(f RfqQuoteForm) ds.Form {
	choose := []ds.Option{{Value: "", Label: ds.M(i18n.RfqQuoteChooseSupplier)}}
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	prices := ds.EditLines{ID: "rfq-prices", Title: ds.M(i18n.RfqQuotePricesTitle), Help: ds.M(i18n.RfqQuotePricesHint),
		Error:   keyMsg(f.Errors[FieldRfqPrice]),
		Columns: []ds.Column{{Label: ds.M(i18n.RfqItemNo)}, {Label: ds.M(i18n.RfqQuotePrice), Numeric: true}, {Label: ds.M(i18n.RfqQuotePriceUnit), Numeric: true}}}
	for _, l := range f.Lines {
		no := strconv.FormatInt(int64(l.No), 10)
		hidden = append(hidden, ds.Hidden{Name: FieldRfqItemNo, Value: no})
		prices.Lines = append(prices.Lines, ds.EditLine{Head: ds.M(i18n.RfqQuoteLine, l.No, l.Key), Cells: []ds.EditCell{
			{ID: "rfq-price-" + no, Name: FieldRfqPrice, Value: l.Price, Numeric: true, Error: keyMsg(l.Errors[FieldRfqPrice]),
				Attrs: templ.Attributes{"translate": "no", "autocomplete": "off", "inputmode": "decimal"}},
			{ID: "rfq-price-unit-" + no, Name: FieldRfqPriceUnit, Value: l.PriceUnit, Numeric: true, Error: keyMsg(l.Errors[FieldRfqPriceUnit]),
				Attrs: templ.Attributes{"translate": "no", "autocomplete": "off", "inputmode": "numeric"}}}})
	}
	return ds.Form{ID: "rfq-quote-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.RfqQuoteHeaderTitle), Fields: []ds.Field{
			rfqField(f.Errors, ds.Field{Kind: ds.SelectField, ID: "rfq-quote-supplier", Name: FieldRfqSupplier, Label: ds.M(i18n.RfqSupplier),
				Options: append(choose, options(f.Suppliers)...), Required: true}),
			rfqField(f.Errors, ds.Field{ID: "rfq-quote-reference", Name: FieldSupplierReference, Label: ds.M(i18n.RfqQuoteReference),
				Help: ds.M(i18n.RfqQuoteReferenceHint), Value: f.Reference, Required: true, Attrs: templ.Attributes{"maxlength": "40"}}),
			rfqField(f.Errors, ds.Field{Kind: ds.DateField, ID: "rfq-quote-until", Name: FieldRfqValidUntil, Label: ds.M(i18n.RfqQuoteUntil),
				Help: ds.M(i18n.RfqQuoteUntilHint), Value: f.Until, Required: true}),
			picked(rfqField(f.Errors, ds.Field{ID: "rfq-quote-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency),
				Help: ds.M(i18n.RfqQuoteCurrencyHint), Value: f.Currency, Code: true, Required: true, Attrs: templ.Attributes{"maxlength": "3"}}),
				f.Currencies.Choose(f.Currency, false, "")),
		}}},
		Body:    ds.Group(ds.Card{Title: ds.M(i18n.RfqItemsTitle), Body: rfqItemsTable(f.Items)}, prices),
		Actions: ds.Button{Label: ds.M(i18n.RfqQuoteSubmit), Kind: ds.Primary, Submit: true}}
}
