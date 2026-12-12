package ui

import (
	"context"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// POFormPage is the purchase order's form as a page: a new order's, or a
// draft's change (ADR-0085). A person who may not create orders, a draft
// longer than the form and a person with no company to order in get the
// page saying so in place of the form.
func POFormPage(s Shell, f POForm) templ.Component { return Screen(s, poFormPage(f)) }

// poFormPage fills the page: under the purchase orders in the breadcrumb,
// a change under its order too, whose total as last saved is a fact of
// the header.
func poFormPage(f POForm) templ.Component {
	title := i18n.POFormNew
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.PONav), Href: PurchaseOrdersPath}}
	header := ds.PageHeader{Sub: ds.M(i18n.POFormLead)}
	if f.Edit {
		title = i18n.POFormEdit
	}
	if f.Number != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: f.Back})
		header.Code = f.Number
	}
	if f.Total != nil {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.POFormTotalSaved), Value: money(*f.Total)}}}
	}
	crumbs = append(crumbs, ds.Crumb{Label: ds.M(title)})
	header.Title, header.Breadcrumb = ds.M(title), crumbs
	switch {
	case f.Barred:
		return barredPage(header, i18n.POFormBarredTitle, i18n.POFormBarred)
	case f.TooLong:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.POFormTooLongTitle),
			Body: ds.M(i18n.POFormTooLong, MaxFormLines)}}
	case !f.Edit && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: poFormNotice(f), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.POFormNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: poFormNotice(f), Form: poFormOf(f)}
}

// poFormNotice is what the page says above the form: that the draft was
// saved, and the API's refusal.
func poFormNotice(f POForm) templ.Component {
	var notes []templ.Component
	if f.Done {
		notes = append(notes, ds.Message{Tone: ds.Success, ID: "poform-done", Title: ds.M(i18n.InvoiceDoneTitle), Body: ds.M(i18n.POFormSaved)})
	}
	if f.Refusal != nil {
		notes = append(notes, RefusalMessage(*f.Refusal))
	}
	return ds.Group(notes...)
}

// POFormView is the form alone, which htmx swaps in when a new order's
// company is chosen.
func POFormView(f POForm) templ.Component { return poFormOf(f) }

// poFormOf is the form: a real form posting the CSRF token, its own
// idempotency key and, for a change, the order's ETag as If-Match; its
// header, the defaults of its lines, then its lines. What each line keeps
// of its item goes with the form's hidden fields, in the lines' order.
// The save is the form's first button, so it is the one Enter presses in
// a field.
func poFormOf(f POForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	} else {
		hidden = append(hidden, ds.Hidden{Name: FieldFilledFor, Value: f.FilledFor}, ds.Hidden{Name: FieldFilledOn, Value: f.FilledOn},
			ds.Hidden{Name: FieldPORequisition, Value: f.Requisition})
	}
	for _, l := range f.Lines {
		hidden = append(hidden, ds.Hidden{Name: FieldPOLineKept, Value: l.Kept})
	}
	var body []templ.Component
	if f.Changed {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "poform-changed", Title: ds.M(i18n.EntryCompanyChangedTitle), Body: ds.M(i18n.POFormCompanyChanged)})
	}
	if f.Requisition != "" {
		body = append(body, ds.Message{ID: "poform-requisition", Body: ds.M(i18n.POFormFromRequisition),
			Items: []ds.Link{{Label: ds.M(i18n.POFormRequisitionLink), Href: RequisitionPath(f.Requisition)}}})
	}
	body = append(body, formSuggestions(poAccounts, f.Accounts))
	if f.Suggest != "" {
		body = append(body, ds.Live{Get: f.Suggest})
	}
	body = append(body, poFormLines(f))
	return ds.Form{ID: "poform", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.POFormHeaderTitle), Fields: poHeaderFields(f)},
			{Title: ds.M(i18n.POFormDefaultsTitle), Help: ds.M(i18n.POFormDefaultsHint), Fields: poDefaultFields(f)}},
		Body: ds.Group(body...), Actions: poFormButtons(f)}
}

// poHeaderFields are the order's header: a new order's company, its
// supplier, date, currency, payment terms, purchasing organization and
// contract. What the person typed is data, never translated.
func poHeaderFields(f POForm) []ds.Field {
	var fields []ds.Field
	if !f.Edit {
		fields = append(fields, poField(f, ds.Field{Kind: ds.SelectField, ID: "poform-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
			Options: options(f.Companies), Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)), "hx-trigger": "change",
				"hx-target": "#poform", "hx-swap": "outerHTML", "hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}))
	}
	currencyHelp := ds.M(i18n.POFormCurrencyHint)
	if f.Local != "" {
		currencyHelp = ds.M(i18n.POFormCurrencyOf, f.Local)
	}
	supplier := templ.Attributes{"list": poSuppliers, "autocomplete": "off"}
	return append(fields,
		poField(f, ds.Field{ID: "poform-supplier", Name: FieldSupplier, Label: ds.M(i18n.POFormSupplier), Help: ds.M(i18n.POFormSupplierHint), Code: true,
			Attrs: supplier}),
		poField(f, ds.Field{Kind: ds.DateField, ID: "poform-date", Name: FieldPOOrderDate, Label: ds.M(i18n.POFormOrderDate), Help: ds.M(i18n.FilterDateHint)}),
		poField(f, ds.Field{ID: "poform-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: currencyHelp, Code: true}),
		poField(f, ds.Field{ID: "poform-term", Name: FieldPOPaymentTerm, Label: ds.M(i18n.POFormPaymentTerm), Help: ds.M(i18n.POFormPaymentTermHint),
			Code: true, Optional: true}),
		poField(f, ds.Field{ID: "poform-org", Name: FieldPOPurchasingOrg, Label: ds.M(i18n.POFormPurchasingOrg), Code: true, Optional: true,
			Attrs: templ.Attributes{"list": poOrgs, "autocomplete": "off"}}),
		poField(f, ds.Field{ID: "poform-contract", Name: FieldPOContract, Label: ds.M(i18n.POFormContract), Help: ds.M(i18n.POFormContractHint),
			Code: true, Optional: true, Attrs: templ.Attributes{"autocomplete": "off"}}))
}

// poDefaultFields are the defaults of the lines: each of a line's fields
// the header holds a default for, taken by a line that leaves it empty.
func poDefaultFields(f POForm) []ds.Field {
	var fields []ds.Field
	for _, fd := range POFormLineFields {
		if !fd.Default {
			continue
		}
		field := ds.Field{ID: "poform-" + FieldPODefault + fd.Name, Name: FieldPODefault + fd.Name, Label: ds.M(fd.Label), Code: !fd.Date, Optional: true,
			Attrs: templ.Attributes{"autocomplete": "off"}}
		if fd.Date {
			field.Kind = ds.DateField
		}
		if fd.List != "" {
			field.Attrs["list"] = fd.List
		}
		fields = append(fields, poField(f, field))
	}
	return fields
}

// poField is a header's field with its value and its error, by its name,
// its value kept from translation.
func poField(f POForm, field ds.Field) ds.Field { return saidField(f.Values, f.Errors, field) }

// saidField is a form's field with its value and what the form says of
// it, by its name, its value kept from translation.
func saidField(values map[string]string, errs map[string]FormSaid, field ds.Field) ds.Field {
	field.Value = values[field.Name]
	if said, wrong := errs[field.Name]; wrong {
		field.Error = formSaid(said)
	}
	if field.Attrs == nil {
		field.Attrs = templ.Attributes{}
	}
	field.Attrs["translate"] = "no"
	return field
}

// formSaid is what an order form says of a field, in the catalog's
// words or with the API's code.
func formSaid(s FormSaid) ds.Msg {
	if s.Key == "" {
		return ds.M(i18n.POFormFieldRefused, s.Code)
	}
	return ds.M(s.Key)
}

// formSuggestions is a list of suggestions by its id: each value with its
// name beside it.
func formSuggestions(id string, list []Option) ds.Suggestions {
	s := ds.Suggestions{ID: id}
	for _, o := range list {
		s.Options = append(s.Options, ds.Option{Value: o.Value, Label: ds.Raw(o.Text)})
	}
	return s
}

// POFormSuggestions are the suggestions a company's lists give, as their
// own address answers them: the lists alone, which take the asking
// part's place.
func POFormSuggestions(l POFormLists) templ.Component {
	return ds.Group(formSuggestions(poSuppliers, l.Suppliers), formSuggestions(poMaterials, l.Materials), formSuggestions(poCenters, l.Centers),
		formSuggestions(poUnits, l.Units), formSuggestions(poPlants, l.Plants), formSuggestions(poLocations, l.Locations), formSuggestions(poOrgs, l.Orgs))
}

// poFormLines are the form's lines: a table of inputs, a line a row,
// each with its errors, what the API refused of it, and its box to leave
// it out when the form is next sent.
func poFormLines(f POForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range POFormLineFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.Label), Numeric: fd.Numeric})
	}
	lines := ds.EditLines{ID: "poform-lines", Title: ds.M(i18n.EntryLinesTitle), Help: ds.M(i18n.POFormLinesHint), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, poFormLine(l))
	}
	return lines
}

// poFormLine is one line of the form.
func poFormLine(l POFormLine) ds.EditLine {
	line := ds.EditLine{Head: ds.M(i18n.EntryLineHeading, l.No)}
	for i, fd := range POFormLineFields {
		attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
		switch {
		case fd.List != "":
			attrs["list"] = fd.List
		case fd.Numeric:
			attrs["inputmode"] = "decimal"
		case fd.Date:
			attrs["type"] = "date"
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, fd.Name), Name: fd.Name, Value: l.Values[fd.Name], Numeric: fd.Numeric,
			Code: !fd.Numeric && !fd.Text && !fd.Date, Error: keyMsg(l.Errors[fd.Name]), Attrs: attrs})
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true})
	for _, rf := range l.Refused {
		line.Notes = append(line.Notes, lineRefusedText(rf))
	}
	return line
}

// lineRefusedText says a line's field the API refused, by its label, and
// why; a refusal that names no field of the form is the line's.
func lineRefusedText(rf LineRefusal) templ.Component {
	return Text(func(ctx context.Context) string {
		why := formSaid(rf.Why).String(ctx)
		if rf.Field == "" {
			return i18n.T(ctx, i18n.POFormLineSaid, why)
		}
		return i18n.T(ctx, i18n.POFormFieldSaid, i18n.T(ctx, rf.Field), why)
	})
}

// poFormButtons are the form's buttons: the save, its one primary
// button, which leads to the order; the save that opens the form again
// with the API's total; the line's add while the form takes another; and
// the way back.
func poFormButtons(f POForm) templ.Component {
	return orderButtons("poform", formWords{save: i18n.POFormSave, stay: i18n.POFormSaveStay, cancel: i18n.POFormCancel}, f.CanAdd(), f.Back)
}

// formWords are an order form's buttons' words: the save, the save that
// stays on the form, and the way back.
type formWords struct{ save, stay, cancel i18n.Key }

// orderButtons are an order form's buttons (the purchase order's, the
// sales order's), their ids under prefix: the save, its one primary
// button; the save that opens the form again with what the API computed;
// the line's add while the form takes another (canAdd); and the way back.
func orderButtons(prefix string, w formWords, canAdd bool, back string) templ.Component {
	buttons := []templ.Component{
		ds.Button{Label: ds.M(w.save), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send", Attrs: templ.Attributes{"id": prefix + "-save"}},
		ds.Button{Label: ds.M(w.stay), Submit: true, Name: FieldOp, Value: OpStay, Attrs: templ.Attributes{"id": prefix + "-stay"}}}
	if canAdd {
		buttons = append(buttons, addLineButton(prefix+"-add"))
	}
	return ds.Region{Row: true, Body: ds.Group(append(buttons, ds.Button{Label: ds.M(w.cancel), Kind: ds.Subtle, Href: back})...)}
}
