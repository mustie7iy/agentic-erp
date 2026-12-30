package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// QuotationFormPage is the form of a new quotation or of a quotation's
// revision, on the form template (ADR-0067 §2-§4, ADR-0085): its header,
// then its items as a table of inputs. The form adds no amounts: the API
// prices each item (from the price records when no unit price is typed)
// and values it, and the quotation's page shows what it made. A person
// who may not write quotations gets no form, and a quotation no longer
// open nothing to revise.
func QuotationFormPage(s Shell, f QuotationForm) templ.Component {
	return Screen(s, quotationFormPage(f))
}

// quotationFormPage fills the page.
func quotationFormPage(f QuotationForm) templ.Component {
	title, crumbs := i18n.QuotationNewTitle, ds.Breadcrumb{{Label: ds.M(i18n.QuotationNav), Href: QuotationsPath}}
	header := ds.PageHeader{Sub: ds.M(i18n.QuotationFormLead)}
	if f.Revise {
		title, header.Code, header.Sub = i18n.QuotationReviseTitle, f.Number, ds.M(i18n.QuotationReviseLead)
		crumbs = append(crumbs, ds.Crumb{Label: ds.M(i18n.QuotationTitle), Href: f.Back})
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.QuotationCustomer), Value: party(f.Customer)}}}
	}
	crumbs = append(crumbs, ds.Crumb{Label: ds.M(title)})
	header.Title, header.Breadcrumb = ds.M(title), crumbs
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.QuotationBarredTitle, i18n.QuotationBarred)
	case f.Closed:
		return ds.DocumentPage{Header: header, Body: ds.Empty{Icon: "lock-closed", Title: ds.M(i18n.QuotationClosed),
			Actions: ds.Button{Label: ds.M(i18n.QuotationBack), Href: f.Back}}}
	case !f.Revise && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.EntryNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: quotationFormOf(f)}
}

// quotationFormOf is the form: a real form posting the CSRF token, its
// own idempotency key and, for a revision, the quotation's ETag as
// If-Match; the send is its first button, so it is the one Enter presses
// in a field.
func quotationFormOf(f QuotationForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Revise {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	}
	var body []templ.Component
	if f.Revise {
		body = append(body, quotationRevisedItems(f))
	} else {
		body = append(body, formSuggestions("quotation-customers", f.Customers))
	}
	if len(f.Lines) > 0 { // a revision opens with no new item: one is added
		body = append(body, formSuggestions("quotation-accounts", f.Accounts))
		if f.Picks.Units.searched() {
			body = append(body, f.Picks.Units.SharedList(quotationUnits))
		}
		body = append(body, quotationLines(f))
	}
	send := ds.Button{Label: ds.M(i18n.QuotationCreateButton), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "quotation-send-button"}}
	if f.Revise {
		send.Label = ds.M(i18n.QuotationReviseSend)
	}
	actions := []templ.Component{send}
	if f.CanAdd() {
		actions = append(actions, addLineButton("quotation-add-button"))
	}
	actions = append(actions, ds.Button{Label: ds.M(i18n.QuotationBack), Kind: ds.LinkKind, Href: f.Back})
	return ds.Form{ID: "quotation-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.QuotationHeaderTitle), Fields: quotationHeader(f)}}, Body: ds.Group(body...), Actions: ds.Group(actions...)}
}

// quotationHeader are the form's header fields: a new quotation's
// company, customer and currency, its validity, and a revision's reason.
// What the person typed is data, never translated.
func quotationHeader(f QuotationForm) []ds.Field {
	var fields []ds.Field
	if !f.Revise {
		fields = append(fields,
			quotationField(f, ds.Field{Kind: ds.SelectField, ID: "quotation-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)}),
			offered(quotationField(f, ds.Field{ID: "quotation-customer", Name: FieldQuotationCustomer, Label: ds.M(i18n.QuotationCustomerNumber),
				Help: ds.M(i18n.QuotationCustomerHint), Value: f.Customer, Code: true, Required: true,
				Attrs: templ.Attributes{"list": "quotation-customers", "autocomplete": "off"}}), f.Picks.Customers.Search(quotationCompany)),
			offered(quotationField(f, ds.Field{ID: "quotation-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: ds.M(i18n.QuotationCurrencyHint),
				Value: f.Currency, Code: true, Required: true}), f.Picks.Currencies.Choose(f.Currency, false, "")))
	}
	fields = append(fields, quotationField(f, ds.Field{Kind: ds.DateField, ID: "quotation-valid-until", Name: FieldValidUntil,
		Label: ds.M(i18n.QuotationValidUntil), Help: ds.M(i18n.QuotationValidUntilHint), Value: f.ValidUntil, Required: !f.Revise}))
	if f.Revise {
		fields = append(fields, quotationField(f, ds.Field{Kind: ds.TextAreaField, ID: "quotation-reason", Name: FieldComment,
			Label: ds.M(i18n.QuotationReason), Help: ds.M(i18n.QuotationReasonHint), Value: f.Reason, Optional: true, Wide: true}))
	}
	return fields
}

// quotationField is a header's field with its error, by its name, and
// its value kept from translation.
func quotationField(f QuotationForm, field ds.Field) ds.Field {
	if err := f.Errors[field.Name]; err != "" {
		field.Error = ds.M(err)
	}
	if field.Attrs == nil {
		field.Attrs = templ.Attributes{}
	}
	field.Attrs["translate"] = "no"
	return field
}

// quotationLineFields are a new item's inputs in their order, by name and
// label; the numeric ones end-aligned.
var quotationLineFields = []struct {
	name    string
	label   i18n.Key
	numeric bool
}{
	{FieldItemKey, i18n.QuotationItemKey, false}, {FieldItemDescription, i18n.QuotationItemDescription, false},
	{FieldItemQuantity, i18n.LineQuantity, true}, {FieldItemUnit, i18n.QuotationItemUnit, false}, {FieldQuotationPrice, i18n.QuotationItemPrice, true},
	{FieldItemAccount, i18n.QuotationItemAccount, false}, {FieldItemTaxCode, i18n.LineTaxCode, false}, {FieldItemArea, i18n.QuotationItemArea, false},
}

// The company's field of a new quotation, which its pick lists send
// their company from, and the list of units every item's unit offers.
const (
	quotationCompany = "#quotation-company"
	quotationUnits   = "quotation-units"
)

// quotationLinePick is the pick list of a new item's field that holds
// value (ADR-0087): the company's accounts searched, the units offered
// from the one list drawn with the form, the company's tax codes of sales
// and the jurisdictions they levy listed, the item keys in use searched;
// none for a field that is typed (a text, a quantity, a price). A new quotation's lists
// follow its company's field; a revision's company is its quotation's,
// named in the lookup's address.
func quotationLinePick(f QuotationForm, name, value string) *ds.Pick {
	choose := quotationCompany
	if f.Revise {
		choose = ""
	}
	switch name {
	case FieldItemUnit:
		return f.Picks.Units.Shared(quotationUnits)
	case FieldItemAccount:
		if f.Revise {
			return searchIn(f.Picks.Accounts, f.Company)
		}
		return f.Picks.Accounts.Search(quotationCompany)
	case FieldItemKey:
		if f.Revise {
			return searchIn(f.Picks.Keys, f.Company)
		}
		return f.Picks.Keys.Search(quotationCompany)
	case FieldItemTaxCode:
		return f.Picks.TaxCodes.Choose(value, true, choose)
	case FieldItemArea:
		return f.Picks.Regions.Choose(value, true, choose)
	}
	return nil
}

// quotationLines are the new items: a table of inputs, an item a row,
// each with its errors, what the API refused of it, and its box to leave
// it out.
func quotationLines(f QuotationForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range quotationLineFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.label), Numeric: fd.numeric})
	}
	title, help := i18n.QuotationLinesTitle, i18n.QuotationLinesHint
	if f.Revise {
		title, help = i18n.QuotationNewItemsTitle, i18n.QuotationNewItemsHint
	}
	lines := ds.EditLines{ID: "quotation-lines", Title: ds.M(title), Help: ds.M(help), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, quotationLine(f, l))
	}
	return lines
}

// quotationLine is one new item of the form. Its account takes the
// chart's suggestions only where it is no search of the accounts' list.
func quotationLine(f QuotationForm, l QuotationLine) ds.EditLine {
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	values := []string{l.Key, l.Description, l.Quantity, l.Unit, l.Price, l.Account, l.TaxCode, l.Jurisdiction}
	for i, fd := range quotationLineFields {
		attrs, pick := templ.Attributes{"translate": "no", "autocomplete": "off"}, quotationLinePick(f, fd.name, values[i])
		switch {
		case fd.numeric:
			attrs["inputmode"] = "decimal"
		case fd.name == FieldItemAccount && (pick == nil || pick.Unread):
			attrs["list"] = "quotation-accounts"
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: "quotation-line-" + strconv.Itoa(l.No) + "-" + fd.name, Name: fd.name, Value: values[i],
			Numeric: fd.numeric, Code: !fd.numeric && fd.name != FieldItemDescription, Error: keyMsg(l.Errors[fd.name]), Attrs: attrs, Pick: pick})
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: "quotation-line-" + strconv.Itoa(l.No) + "-remove", Name: FieldItemRemove, Value: strconv.Itoa(l.No),
		Check: true})
	for _, rf := range l.Refused {
		line.Notes = append(line.Notes, refusedText(rf))
	}
	return line
}

// quotationRevisedItems are a revision's items as they stand: each one's
// new quantity, in its own unit, and its box to remove it.
func quotationRevisedItems(f QuotationForm) ds.EditLines {
	lines := ds.EditLines{ID: "quotation-items", Title: ds.M(i18n.QuotationItems), Help: ds.M(i18n.QuotationRevisedHint),
		Columns: []ds.Column{{Label: ds.M(i18n.LineNo)}, {Label: ds.M(i18n.LineQuantity), Numeric: true}, {Label: ds.M(i18n.QuotationRemoveItem)}}}
	for _, it := range f.Items {
		no := strconv.Itoa(int(it.No))
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.QuotationItemHeading, it.No, it.Description, it.Unit), Cells: []ds.EditCell{
			{ID: "quotation-item-" + no + "-quantity", Name: FieldRevisedQuantity + no, Value: it.Quantity, Numeric: true, Error: keyMsg(it.Error),
				Attrs: templ.Attributes{"translate": "no", "autocomplete": "off", "inputmode": "decimal"}},
			{ID: "quotation-item-" + no + "-remove", Name: FieldRevisedRemove, Value: no, Check: true, Attrs: checkedIf(it.Removed)},
		}})
	}
	return lines
}

// checkedIf ticks a box the person ticked.
func checkedIf(on bool) templ.Attributes {
	if on {
		return templ.Attributes{"checked": true}
	}
	return nil
}
