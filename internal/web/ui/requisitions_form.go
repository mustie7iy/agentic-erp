package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// RequisitionFormPage is the form of a new requisition or of a draft's
// change (createRequisition, updateRequisition) on the form template
// (ADR-0085), its lines a table of inputs as the entry form's. A line is
// added by the form's button and left out by its box, each a plain send
// that draws the form again; nothing is summed here: the requisition's
// page shows the API's total once it is saved.
func RequisitionFormPage(s Shell, f RequisitionForm) templ.Component {
	return Screen(s, requisitionFormPage(f))
}

// requisitionFormPage fills the page for the state the form is in: no
// form for a person who may not request, for a draft longer than the
// form takes, or without a company to request in.
func requisitionFormPage(f RequisitionForm) templ.Component {
	title := i18n.RequisitionNewTitle
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.RequisitionTitle), Href: RequisitionsPath}}
	if f.Edit {
		title = i18n.RequisitionEditTitle
		crumbs = append(crumbs, ds.Crumb{Label: ds.M(i18n.RequisitionDocTitle), Href: f.Back})
	}
	header := ds.PageHeader{Breadcrumb: append(crumbs, ds.Crumb{Label: ds.M(title)}), Title: ds.M(title), Sub: ds.M(i18n.RequisitionFormLead)}
	if f.Edit && !f.Barred {
		header.Code = f.Number
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.InvoiceCompany), Value: ds.Data(f.Company)}}}
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	switch {
	case f.Barred:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "requisition-barred", Title: ds.M(i18n.RequisitionBarredTitle),
			Body: ds.M(i18n.RequisitionBarred)}}
	case f.TooLong:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "requisition-too-long", Title: ds.M(i18n.RequisitionTooLongTitle),
			Body: ds.M(i18n.RequisitionTooLong, MaxFormLines)}}
	case !f.Edit && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.RequisitionNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: notice, Form: requisitionForm(f)}
}

// requisitionForm is the form: a real form posting the CSRF token, its
// own idempotency key and, for a change, the requisition's ETag as
// If-Match; its header, then its lines. The save is the form's first
// button, so it is the one Enter presses in a field.
func requisitionForm(f RequisitionForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = sentHidden(f.ETag, f.Key)
	}
	// A line's catalog item and material, which the form does not change,
	// in the lines' order.
	for _, l := range f.Lines {
		hidden = append(hidden, ds.Hidden{Name: FieldRequisitionKept, Value: l.Kept})
	}
	save := i18n.RequisitionCreateButton
	if f.Edit {
		save = i18n.RequisitionSaveButton
	}
	buttons := []templ.Component{ds.Button{Label: ds.M(save), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "requisition-send-button"}}}
	if f.CanAdd() {
		buttons = append(buttons, ds.Button{Label: ds.M(i18n.EntryAddLine), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd,
			Attrs: templ.Attributes{"id": "requisition-add-button"}})
	}
	buttons = append(buttons, ds.Button{Label: ds.M(i18n.RequisitionFormBack), Href: f.Back})
	return ds.Form{ID: "requisition-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.RequisitionHeaderTitle), Fields: requisitionHeaderFields(f)}},
		Body:     ds.Group(requisitionAccounts(f.Accounts), requisitionLines(f)), Actions: ds.Group(buttons...)}
}

// requisitionHeaderFields are the requisition's header: a new one's
// company, its currency, when it is needed and the supplier it suggests.
// What the person typed is data, never translated.
func requisitionHeaderFields(f RequisitionForm) []ds.Field {
	var fields []ds.Field
	if !f.Edit {
		fields = append(fields, ds.Field{Kind: ds.SelectField, ID: "requisition-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany),
			Options: options(f.Companies), Required: true})
	}
	fields = append(fields,
		ds.Field{ID: "requisition-currency", Name: FieldCurrency, Label: ds.M(i18n.RequisitionCurrency), Help: ds.M(i18n.RequisitionCurrencyHint),
			Value: f.Currency, Code: true, Required: true},
		ds.Field{Kind: ds.DateField, ID: "requisition-needed-by", Name: FieldRequisitionNeededBy, Label: ds.M(i18n.RequisitionNeededBy),
			Help: ds.M(i18n.FilterDateHint), Value: f.NeededBy, Optional: true},
		ds.Field{ID: "requisition-supplier", Name: FieldRequisitionSupplier, Label: ds.M(i18n.RequisitionSupplier), Help: ds.M(i18n.RequisitionSupplierHint),
			Value: f.Supplier, Code: true, Optional: true})
	for i := range fields {
		fields[i] = msgError(fields[i], f.Errors[fields[i].Name])
		if fields[i].Kind != ds.SelectField {
			fields[i].Attrs = templ.Attributes{"translate": "no", "autocomplete": "off"}
		}
	}
	return fields
}

// requisitionAccounts are the company's accounts, suggested by number on
// a line's account.
func requisitionAccounts(accounts []Option) ds.Suggestions {
	s := ds.Suggestions{ID: "requisition-accounts"}
	for _, o := range accounts {
		s.Options = append(s.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text)})
	}
	return s
}

// requisitionNumeric reports whether a line's field is a quantity, a
// price or the quantity a price is for.
func requisitionNumeric(name string) bool {
	return name == FieldRequisitionQuantity || name == FieldRequisitionPrice || name == FieldRequisitionPriceUnit
}

// requisitionLines are the form's lines: a table of inputs, a line a
// row, each with its errors, what the API refused of it, and its box to
// leave it out.
func requisitionLines(f RequisitionForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range requisitionFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.Label), Numeric: requisitionNumeric(fd.Name)})
	}
	lines := ds.EditLines{ID: "requisition-lines", Title: ds.M(i18n.RequisitionItemsTitle), Help: ds.M(i18n.RequisitionLinesHint),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	if f.LinesError != "" {
		lines.Error = ds.M(f.LinesError)
	}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, requisitionLine(l))
	}
	return lines
}

// requisitionLineID is the id of a line's input, by the line's number and
// the field's name.
func requisitionLineID(no int, name string) string {
	return "requisition-" + strconv.Itoa(no) + "-" + name
}

// requisitionLine is one line of the form.
func requisitionLine(l RequisitionLine) ds.EditLine {
	line := ds.EditLine{Head: ds.M(i18n.RequisitionLineHeading, l.No)}
	for _, fd := range requisitionFields {
		numeric := requisitionNumeric(fd.Name)
		cell := ds.EditCell{ID: requisitionLineID(l.No, fd.Name), Name: fd.Name, Value: l.Values[fd.Name], Numeric: numeric,
			Code: !numeric && fd.Name != FieldRequisitionText, Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}
		switch {
		case numeric:
			cell.Attrs["inputmode"] = "decimal"
		case fd.Name == FieldRequisitionAccount:
			cell.Attrs["list"] = "requisition-accounts"
		case fd.Name == FieldRequisitionText && l.Focus:
			cell.Attrs["autofocus"] = true
		}
		if err := l.Errors[fd.Name]; err != "" {
			cell.Error = ds.M(err)
		}
		line.Cells = append(line.Cells, cell)
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: requisitionLineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true})
	for _, rf := range l.Refused {
		if rf.Field != "" {
			line.Notes = append(line.Notes, refusedText(rf))
			continue
		}
		line.Notes = append(line.Notes, ds.M(i18n.EntryLineRefused, rf.Reason))
	}
	return line
}
