package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// OrderEntryPage is the sales order's form as a page: a new order's, or
// an order's change (ADR-0085). A person who may not write orders, an
// order longer than the form and a person with no company to sell in get
// the page saying so in place of the form.
func OrderEntryPage(s Shell, f OrderEntryForm) templ.Component { return Screen(s, orderEntryPage(f)) }

// orderEntryPage fills the page: under the sales orders in the
// breadcrumb, a change under its order too, whose customer and net value
// as last saved are facts of the header.
func orderEntryPage(f OrderEntryForm) templ.Component {
	title := i18n.OrderEntryNew
	crumbs := ds.Breadcrumb{{Label: ds.M(i18n.SalesOrderNav), Href: SalesOrdersPath}}
	header := ds.PageHeader{Sub: ds.M(i18n.OrderEntryLead)}
	if f.Edit {
		title = i18n.OrderEntryEdit
	}
	if f.Number != "" {
		crumbs = append(crumbs, ds.Crumb{Label: ds.Raw(f.Number), Href: f.Back})
		header.Code = f.Number
	}
	if f.Net != nil {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.OrderEntryCustomer), Value: ds.Data(f.Customer)},
			{Label: ds.M(i18n.SalesOrderBillTo), Value: party(f.BillTo)}, {Label: ds.M(i18n.SalesOrderPayer), Value: party(f.Payer)},
			{Label: ds.M(i18n.OrderEntryNetSaved), Value: money(*f.Net)}}}
	}
	crumbs = append(crumbs, ds.Crumb{Label: ds.M(title)})
	header.Title, header.Breadcrumb = ds.M(title), crumbs
	switch {
	case f.Barred:
		return barredPage(header, i18n.OrderEntryBarredTitle, i18n.OrderEntryBarred)
	case f.TooLong:
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.OrderEntryTooLongTitle),
			Body: ds.M(i18n.OrderEntryTooLong, MaxFormLines)}}
	case !f.Edit && len(f.Companies) == 0:
		return ds.DocumentPage{Header: header, Notice: orderEntryNotice(f.Done, f.Refusal), Body: ds.Empty{Icon: "building", Title: ds.M(i18n.OrderEntryNoCompany)}}
	}
	return ds.FormPage{Header: header, Notice: orderEntryNotice(f.Done, f.Refusal), Form: orderEntryForm(f)}
}

// orderEntryNotice is what a page says above its form: that the order was
// saved, and the API's refusal.
func orderEntryNotice(done bool, refusal *Refusal) templ.Component {
	var notes []templ.Component
	if done {
		notes = append(notes, ds.Message{Tone: ds.Success, ID: "orderentry-done", Title: ds.M(i18n.OrderEntryDoneTitle), Body: ds.M(i18n.OrderEntryDone)})
	}
	if refusal != nil {
		notes = append(notes, RefusalMessage(*refusal))
	}
	return ds.Group(notes...)
}

// OrderEntryView is the form alone, which htmx swaps in when a new
// order's company is chosen.
func OrderEntryView(f OrderEntryForm) templ.Component { return orderEntryForm(f) }

// orderEntryForm is the form: a real form posting the CSRF token, its own
// idempotency key and, for a change, the order's ETag as If-Match; its
// header, the defaults of its lines, then its lines, each with the
// order's item it is. The save is the form's first button, so it is the
// one Enter presses in a field.
func orderEntryForm(f OrderEntryForm) ds.Form {
	hidden := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}
	if f.Edit {
		hidden = append(hidden, ds.Hidden{Name: FieldIfMatch, Value: f.ETag})
	} else {
		hidden = append(hidden, ds.Hidden{Name: FieldFilledFor, Value: f.FilledFor})
	}
	for _, l := range f.Lines {
		hidden = append(hidden, ds.Hidden{Name: FieldOrderEntryItemNo, Value: l.ItemNo})
	}
	var body []templ.Component
	if f.Changed {
		body = append(body, ds.Message{Tone: ds.Warning, ID: "orderentry-changed", Title: ds.M(i18n.EntryCompanyChangedTitle),
			Body: ds.M(i18n.OrderEntryCompanyChanged)})
	}
	body = append(body, formSuggestions(oeAccounts, f.Accounts))
	if f.Suggest != "" {
		body = append(body, ds.Live{Get: f.Suggest})
	}
	body = append(body, orderEntryLines(f))
	return ds.Form{ID: "orderentry", Action: f.Action, CSRF: f.CSRF, Hidden: hidden,
		Sections: []ds.Section{{Title: ds.M(i18n.OrderEntryHeaderTitle), Fields: orderEntryHeader(f)},
			{Title: ds.M(i18n.OrderEntryDefaultsTitle), Help: ds.M(i18n.OrderEntryDefaultsHint), Fields: orderEntryDefaults(f)}},
		Body: ds.Group(body...), Actions: orderEntryButtons(f)}
}

// orderEntryHeader are the order's header: a new order's company,
// customer, bill-to party, payer, currency and plant, which a change keeps, and its requested
// delivery date and payment terms, which a change may change with its
// reason. The customer follows the company, the first field by keyboard
// after the skip link and the menu (no autofocus: the skip link stays the
// first tab stop). What the person
// typed is data, never translated.
func orderEntryHeader(f OrderEntryForm) []ds.Field {
	requested := orderEntryField(f, ds.Field{Kind: ds.DateField, ID: "orderentry-requested", Name: FieldOrderEntryRequested,
		Label: ds.M(i18n.OrderEntryRequested), Optional: true})
	term := orderEntryField(f, ds.Field{ID: "orderentry-term", Name: FieldOrderEntryTerm, Label: ds.M(i18n.OrderEntryTerm),
		Help: ds.M(i18n.OrderEntryTermHint), Code: true, Optional: true})
	block := orderEntryField(f, ds.Field{ID: "orderentry-block", Name: FieldOrderEntryBlock, Label: ds.M(i18n.SalesOrderDeliveryBlock),
		Help: ds.M(i18n.OrderEntryBlockHint), Code: true, Optional: true})
	if f.Edit {
		block.Help = ds.M(i18n.OrderEntryBlockChangeHint)
		return []ds.Field{requested, term, block, orderEntryField(f, ds.Field{ID: "orderentry-reason", Name: FieldOrderEntryReason, Label: ds.M(i18n.OrderEntryReason),
			Help: ds.M(i18n.OrderEntryReasonHint), Optional: true, Wide: true})}
	}
	currencyHelp := ds.M(i18n.OrderEntryCurrencyHint)
	if f.Local != "" {
		currencyHelp = ds.M(i18n.OrderEntryCurrencyOf, f.Local)
	}
	return []ds.Field{
		orderEntryField(f, ds.Field{Kind: ds.SelectField, ID: "orderentry-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
			Options: options(f.Companies), Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)), "hx-trigger": "change",
				"hx-target": "#orderentry", "hx-swap": "outerHTML", "hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}),
		orderEntryField(f, ds.Field{ID: "orderentry-customer", Name: FieldOrderEntryCustomer, Label: ds.M(i18n.OrderEntryCustomer),
			Help: ds.M(i18n.OrderEntryCustomerHint), Code: true, Attrs: templ.Attributes{"list": oeCustomers, "autocomplete": "off"}}),
		orderEntryParty(f, "orderentry-bill-to", FieldOrderEntryBillTo, i18n.SalesOrderBillTo, i18n.OrderEntryBillToHint),
		orderEntryParty(f, "orderentry-payer", FieldOrderEntryPayer, i18n.SalesOrderPayer, i18n.OrderEntryPayerHint),
		requested,
		orderEntryField(f, ds.Field{ID: "orderentry-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: currencyHelp, Code: true}),
		term,
		orderEntryField(f, ds.Field{ID: "orderentry-plant", Name: FieldOrderEntryPlant, Label: ds.M(i18n.OrderEntryPlant), Help: ds.M(i18n.OrderEntryPlantHint),
			Code: true, Optional: true, Attrs: templ.Attributes{"list": oePlants, "autocomplete": "off"}}),
		block,
	}
}

// orderEntryParty is a new order's bill-to party or payer (V251): a
// customer typed as the order's customer is, with the same suggestions;
// left empty, the API names the party (the customer's own in the company,
// else the customer), and the form sends none.
func orderEntryParty(f OrderEntryForm, id, name string, label, help i18n.Key) ds.Field {
	return orderEntryField(f, ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(help), Code: true, Optional: true,
		Attrs: templ.Attributes{"list": oeCustomers, "autocomplete": "off"}})
}

// orderEntryDefaults are the defaults of the lines: each of a line's
// fields the header holds a default for, taken by a new line that leaves
// it empty.
func orderEntryDefaults(f OrderEntryForm) []ds.Field {
	var fields []ds.Field
	for _, fd := range OrderEntryLineFields {
		if !fd.Default {
			continue
		}
		field := ds.Field{ID: "orderentry-" + FieldOrderEntryDefault + fd.Name, Name: FieldOrderEntryDefault + fd.Name, Label: ds.M(fd.Label), Code: true,
			Optional: true, Attrs: templ.Attributes{"autocomplete": "off"}}
		if fd.List != "" {
			field.Attrs["list"] = fd.List
		}
		fields = append(fields, orderEntryField(f, field))
	}
	return fields
}

// orderEntryField is a header's field with its value and its error, by
// its name, its value kept from translation.
func orderEntryField(f OrderEntryForm, field ds.Field) ds.Field {
	return saidField(f.Values, f.Errors, field)
}

// OrderEntrySuggestions are the suggestions a company's lists give, as
// their own address answers them: the lists alone, which take the asking
// part's place.
func OrderEntrySuggestions(l OrderEntryLists) templ.Component {
	return ds.Group(formSuggestions(oeCustomers, l.Customers), formSuggestions(oeMaterials, l.Materials),
		formSuggestions(oeUnits, l.Units), formSuggestions(oePlants, l.Plants))
}

// orderEntryLines are the form's lines: a table of inputs, a line a row,
// each with its errors, what the API refused of it, its net value as last
// saved, and its box to leave it out (a new line) or remove it (an item
// the order has) when the form is next sent.
func orderEntryLines(f OrderEntryForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.LineNo)}}
	for _, fd := range OrderEntryLineFields {
		cols = append(cols, ds.Column{Label: ds.M(fd.Label), Numeric: fd.Numeric})
	}
	help := i18n.OrderEntryLinesHint
	if f.Edit {
		help = i18n.OrderEntryLinesEditHint
	}
	lines := ds.EditLines{ID: "orderentry-lines", Title: ds.M(i18n.EntryLinesTitle), Help: ds.M(help), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.EntryLineRemove)})}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, orderEntryLine(l))
	}
	return lines
}

// orderEntryLine is one line of the form: of an item the order has, the
// fields a change does not change are shown read-only.
func orderEntryLine(l OrderEntryLine) ds.EditLine {
	head := ds.M(i18n.EntryLineHeading, l.No)
	if l.ItemNo != "" {
		head = ds.M(i18n.OrderEntryItemHeading, l.ItemNo)
	}
	line := ds.EditLine{Head: head}
	for i, fd := range OrderEntryLineFields {
		attrs := templ.Attributes{"translate": "no", "autocomplete": "off"}
		switch {
		case l.ItemNo != "" && !fd.Changes:
			attrs["readonly"] = true
		case fd.List != "":
			attrs["list"] = fd.List
		case fd.Numeric:
			attrs["inputmode"] = "decimal"
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, fd.Name), Name: fd.Name, Value: l.Values[fd.Name], Numeric: fd.Numeric,
			Code: !fd.Numeric && !fd.Text, Error: keyMsg(l.Errors[fd.Name]), Attrs: attrs})
	}
	remove := ds.EditCell{ID: lineID(l.No, FieldLineRemove), Name: FieldLineRemove, Value: strconv.Itoa(l.No), Check: true}
	if l.Removed {
		remove.Attrs = templ.Attributes{"checked": true}
	}
	line.Cells = append(line.Cells, remove)
	if l.Net != nil {
		line.Notes = append(line.Notes, ds.Group(ds.M(i18n.OrderEntryLineNet), ds.Value(" "), money(*l.Net), ds.Value(" · "), labelMsg(l.Source)))
	}
	for _, rf := range l.Refused {
		line.Notes = append(line.Notes, lineRefusedText(rf))
	}
	return line
}

// orderEntryButtons are the form's buttons: the save, its one primary
// button, which leads to the order; the save that opens the change again
// with the API's prices; the line's add while the form takes another; and
// the way back.
func orderEntryButtons(f OrderEntryForm) templ.Component {
	return orderButtons("orderentry", formWords{save: i18n.OrderEntrySave, stay: i18n.OrderEntrySaveStay, cancel: i18n.OrderEntryCancel}, f.CanAdd(), f.Back)
}
