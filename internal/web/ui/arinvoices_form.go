package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The form of a new customer invoice, credit memo or debit memo
// (createCustomerInvoice, ADR-0063 §2, §7): its header, its lines as a
// table of inputs (ds.EditLines), each an account by number, a net amount
// and an output tax code with the region its tax is levied in. No code is
// typed from memory (ADR-0087): the customer and a line's account are
// searched, the currency, the payment term, the tax code and the region
// chosen from the company's lists; a person who may not read a list
// types that field. The API calculates the tax and the totals when the
// document is entered; the form sums nothing.

// arInvoiceLineFields are a line's inputs in their order, and their
// columns' labels.
var arInvoiceLineFields = []struct {
	name  string
	label i18n.Key
}{
	{FieldLineText, i18n.ArInvoiceLineDescription}, {FieldLineAccount, i18n.ArInvoiceLineAccount}, {FieldLineAmount, i18n.ArInvoiceNet},
	{FieldLineTaxCode, i18n.ArInvoiceLineTaxCode}, {FieldLineTaxArea, i18n.ArInvoiceLineRegion},
}

// NewArInvoice is the form's page; a person who may not enter one gets a
// notice in its place.
func NewArInvoice(s Shell, f ArInvoiceForm) templ.Component {
	return Screen(s, arInvoiceFormPage(f))
}

// arInvoiceFormPage fills the page.
func arInvoiceFormPage(f ArInvoiceForm) templ.Component {
	header := ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArInvoiceNav), Href: ArInvoicesPath}, {Label: ds.M(i18n.ArInvoiceNew)}},
		Title: ds.M(i18n.ArInvoiceNew), Sub: ds.M(i18n.ArInvoiceFormLead)}
	if e := f.Edit; e != nil {
		header = ds.PageHeader{Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ArInvoiceNav), Href: ArInvoicesPath}, {Label: ds.Raw(e.Number)}},
			Title: ds.M(i18n.ArDocEditTitle), Code: e.Number, Sub: ds.M(i18n.ArDocEditLead), Facts: ds.Facts{Items: []ds.Fact{
				{Label: ds.M(i18n.ProposeCompany), Value: ds.Data(e.CompanyName)}, {Label: ds.M(i18n.ArInvoiceKind), Value: labelMsg(e.Kind)},
				{Label: ds.M(i18n.ArInvoiceCustomer), Value: code(f.Customer)}}}}
	}
	switch {
	case f.Barred:
		return barredPage(header, i18n.ArInvoiceBarredTitle, i18n.ArInvoiceBarred)
	case len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.EntryNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: doneOrRefused("", "", f.Refusal), Form: arInvoiceFormOf(f)}
}

// arInvoiceFormOf is the form: a real form posting the CSRF token and the
// form's own idempotency key, its header, its lines and its buttons. The
// send is the form's first button, so it is the one Enter presses.
func arInvoiceFormOf(f ArInvoiceForm) ds.Form {
	buttons := []templ.Component{ds.Button{Label: ds.M(i18n.ArInvoiceSend), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "arinvoice-send-form"}}}
	if f.CanAdd {
		buttons = append(buttons, addLineButton("arinvoice-add-line"))
	}
	hidden, fields := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, arInvoiceHeader(f)
	if e := f.Edit; e != nil {
		// The draft's company, kind and customer do not change: sent as
		// they are, with the draft's ETag, and shown in the header.
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: e.ETag}, ds.Hidden{Name: FieldCompany, Value: e.Company},
			ds.Hidden{Name: FieldArInvoiceKind, Value: f.Kind}, ds.Hidden{Name: FieldArInvoiceCustomerNumber, Value: f.Customer})
		fields = fields[3:]
	}
	return ds.Form{ID: "arinvoice-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.EntryHeaderTitle), Fields: fields}},
		Body:     ds.Group(arInvoiceAccounts(f.Accounts), arInvoiceLines(f)), Actions: ds.Group(buttons...)}
}

// arInvoiceCompany is the form's company as its pick lists send it: the
// field a search sends its company from (search), and the one whose
// change asks a drop-down for the other company's list (choose). A
// draft's company is hidden and never changes, so nothing is asked again.
func arInvoiceCompany(f ArInvoiceForm) (search, choose string) {
	if f.Edit != nil {
		return "#arinvoice-form input[name=" + FieldCompany + "]", ""
	}
	return "#arinvoice-company", "#arinvoice-company"
}

// arInvoiceHeader are the header's fields; what the person typed is data,
// never translated.
func arInvoiceHeader(f ArInvoiceForm) []ds.Field {
	field := func(fd ds.Field) ds.Field {
		fd.Attrs = templ.Attributes{"translate": "no", "autocomplete": "off"}
		return msgError(fd, f.Errors[fd.Name])
	}
	return []ds.Field{
		msgError(ds.Field{Kind: ds.SelectField, ID: "arinvoice-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany), Options: options(f.Companies)},
			f.Errors[FieldCompany]),
		msgError(ds.Field{Kind: ds.SelectField, ID: "arinvoice-kind", Name: FieldArInvoiceKind, Label: ds.M(i18n.ArInvoiceKind),
			Options: choices("", f.Kinds, f.Kind)}, f.Errors[FieldArInvoiceKind]),
		field(ds.Field{ID: "arinvoice-customer", Name: FieldArInvoiceCustomerNumber, Label: ds.M(i18n.ArInvoiceCustomer), Help: ds.M(i18n.ArInvoiceCustomerHint),
			Value: f.Customer, Code: true, Required: true, Pick: f.Picks.Customers.Search("")}),
		field(ds.Field{ID: "arinvoice-reference", Name: FieldArInvoiceReferenceNumber, Label: ds.M(i18n.ArInvoiceReference),
			Help: ds.M(i18n.ArInvoiceReferenceHint), Value: f.Reference, Code: true, Optional: true}),
		field(ds.Field{Kind: ds.DateField, ID: "arinvoice-date", Name: FieldInvoiceDate, Label: ds.M(i18n.ArInvoiceDate), Help: ds.M(i18n.ArInvoiceDateHint),
			Value: f.Date, Required: true}),
		field(ds.Field{Kind: ds.DateField, ID: "arinvoice-posting", Name: FieldPostingDate, Label: ds.M(i18n.ArInvoicePostingDate),
			Help: ds.M(i18n.ArInvoicePostDateHint), Value: f.Posting, Optional: true}),
		field(ds.Field{ID: "arinvoice-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: ds.M(i18n.EntryCurrencyHint), Value: f.Currency,
			Code: true, Required: true, Pick: f.Picks.Currencies.Choose(f.Currency, false, "")}),
		field(ds.Field{ID: "arinvoice-term", Name: FieldArInvoiceTerm, Label: ds.M(i18n.ArInvoiceTerm), Help: ds.M(i18n.ArInvoiceTermHint), Value: f.Term,
			Code: true, Optional: true, Pick: f.Picks.Terms.Choose(f.Term, true, "")}),
	}
}

// arInvoiceAccounts are the company's accounts, suggested by number on a
// line's account.
func arInvoiceAccounts(accounts []Option) ds.Suggestions {
	s := ds.Suggestions{ID: "arinvoice-accounts"}
	for _, o := range accounts {
		s.Options = append(s.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text)})
	}
	return s
}

// arInvoiceLines are the form's lines, each with its errors and what the
// API said of it; a line left empty is not sent.
func arInvoiceLines(f ArInvoiceForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range arInvoiceLineFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.label), Numeric: fd.name == FieldLineAmount})
	}
	lines := ds.EditLines{ID: "arinvoice-lines", Title: ds.M(i18n.EntryLinesTitle), Help: ds.M(i18n.ArInvoiceLinesHint), Columns: cols,
		Error: keyMsg(f.LinesError)}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, arInvoiceLine(f, l))
	}
	return lines
}

// arInvoiceLinePick is the pick list of a line's field that holds value:
// the company's accounts searched, its output tax codes and the regions
// they name listed; none for a field that is typed (a text, an amount).
func arInvoiceLinePick(f ArInvoiceForm, name, value string) *ds.Pick {
	search, choose := arInvoiceCompany(f)
	switch name {
	case FieldLineAccount:
		return f.Picks.Accounts.Search(search)
	case FieldLineTaxCode:
		return f.Picks.TaxCodes.Choose(value, true, choose)
	case FieldLineTaxArea:
		return f.Picks.Regions.Choose(value, true, choose)
	}
	return nil
}

// arInvoiceLine is one line of the form. Its account offers the chart's
// suggestions only where it is no search of the accounts' list.
func arInvoiceLine(f ArInvoiceForm, l ArInvoiceLine) ds.EditLine {
	values := map[string]string{FieldLineText: l.Description, FieldLineAccount: l.Account, FieldLineAmount: l.Amount, FieldLineTaxCode: l.TaxCode,
		FieldLineTaxArea: l.Jurisdiction}
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for _, fd := range arInvoiceLineFields {
		attrs, pick := templ.Attributes{"translate": "no", "autocomplete": "off"}, arInvoiceLinePick(f, fd.name, values[fd.name])
		switch {
		case fd.name == FieldLineAccount && (pick == nil || pick.Unread):
			attrs["list"] = "arinvoice-accounts"
		case fd.name == FieldLineAmount:
			attrs["inputmode"] = "decimal"
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: "arinvoice-line-" + strconv.Itoa(l.No) + "-" + fd.name, Name: fd.name, Value: values[fd.name],
			Error: keyMsg(l.Errors[fd.name]), Numeric: fd.name == FieldLineAmount, Code: fd.name != FieldLineText && fd.name != FieldLineAmount,
			Attrs: attrs, Pick: pick})
	}
	for _, r := range l.Refused {
		line.Notes = append(line.Notes, ds.M(i18n.EntryLineRefused, r))
	}
	return line
}
