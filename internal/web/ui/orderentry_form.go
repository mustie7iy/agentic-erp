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
	if f.Picks.Units.searched() {
		body = append(body, f.Picks.Units.SharedList(oeUnitList))
	}
	if f.Picks.TaxCodes.searched() {
		body = append(body, f.Picks.TaxCodes.SharedList(oeTaxList))
	}
	if f.Suggest != "" && f.Picks.typed() {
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
// first tab stop). No code is typed from memory (ADR-0087): the
// customers are searched within the company, the currency, the payment
// terms, the delivery block and the company's plant chosen from their
// lists, which are the company's the form was drawn for (choosing
// another draws the form again). What the person typed is data, never
// translated.
func orderEntryHeader(f OrderEntryForm) []ds.Field {
	v := f.Values
	requested := orderEntryField(f, ds.Field{Kind: ds.DateField, ID: "orderentry-requested", Name: FieldOrderEntryRequested,
		Label: ds.M(i18n.OrderEntryRequested), Optional: true})
	term := hinted(orderEntryField(f, ds.Field{ID: "orderentry-term", Name: FieldOrderEntryTerm, Label: ds.M(i18n.OrderEntryTerm),
		Help: ds.M(i18n.OrderEntryTermHint), Code: true, Optional: true}), f.Picks.Terms.Choose(v[FieldOrderEntryTerm], true, ""))
	block := hinted(orderEntryField(f, ds.Field{ID: "orderentry-block", Name: FieldOrderEntryBlock, Label: ds.M(i18n.SalesOrderDeliveryBlock),
		Help: ds.M(i18n.OrderEntryBlockHint), Code: true, Optional: true}), f.Picks.Blocks.Choose(v[FieldOrderEntryBlock], true, ""))
	if f.Edit {
		block.Help = ds.M(i18n.OrderEntryBlockChangeHint)
		return []ds.Field{requested, term, block, orderEntryField(f, ds.Field{ID: "orderentry-reason", Name: FieldOrderEntryReason, Label: ds.M(i18n.OrderEntryReason),
			Help: ds.M(i18n.OrderEntryReasonHint), Optional: true, Wide: true})}
	}
	currency := offered(orderEntryField(f, ds.Field{ID: "orderentry-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency),
		Help: ds.M(i18n.OrderEntryCurrencyHint), Code: true}), f.Picks.Currencies.Choose(v[FieldCurrency], false, ""))
	if f.Local != "" {
		currency.Help = ds.M(i18n.OrderEntryCurrencyOf, f.Local)
	}
	return []ds.Field{
		orderEntryField(f, ds.Field{Kind: ds.SelectField, ID: "orderentry-company", Name: FieldCompany, Label: ds.M(i18n.ProposeCompany),
			Options: options(f.Companies), Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)), "hx-trigger": "change",
				"hx-target": "#orderentry", "hx-swap": "outerHTML", "hx-vals": `{"` + FieldOp + `":"` + OpCompany + `"}`}}),
		offered(orderEntryField(f, ds.Field{ID: "orderentry-customer", Name: FieldOrderEntryCustomer, Label: ds.M(i18n.OrderEntryCustomer),
			Help: ds.M(i18n.OrderEntryCustomerHint), Code: true, Attrs: templ.Attributes{"list": oeCustomers, "autocomplete": "off"}}),
			f.Picks.Customers.Search(orderEntryCompany)),
		orderEntryParty(f, "orderentry-bill-to", FieldOrderEntryBillTo, i18n.SalesOrderBillTo, i18n.OrderEntryBillToHint),
		orderEntryParty(f, "orderentry-payer", FieldOrderEntryPayer, i18n.SalesOrderPayer, i18n.OrderEntryPayerHint),
		requested,
		currency,
		term,
		hinted(orderEntryField(f, ds.Field{ID: "orderentry-plant", Name: FieldOrderEntryPlant, Label: ds.M(i18n.OrderEntryPlant), Help: ds.M(i18n.OrderEntryPlantHint),
			Code: true, Optional: true, Attrs: templ.Attributes{"list": oePlants, "autocomplete": "off"}}), f.Picks.Plants.Choose(v[FieldOrderEntryPlant], true, "")),
		block,
	}
}

// orderEntryParty is a new order's bill-to party or payer (V251): a
// customer searched as the order's customer is, or typed with the same
// suggestions by a person who may not read the customers' list; left
// empty, the API names the party (the customer's own in the company,
// else the customer), and the form sends none.
func orderEntryParty(f OrderEntryForm, id, name string, label, help i18n.Key) ds.Field {
	return offered(orderEntryField(f, ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(help), Code: true, Optional: true,
		Attrs: templ.Attributes{"list": oeCustomers, "autocomplete": "off"}}), f.Picks.Customers.Search(orderEntryCompany))
}

// orderEntryPick is the pick list of a line's field (line), or of its
// default in the header, that holds value (ADR-0087): the materials and
// the company's accounts searched; the units and, on a line, the
// company's tax codes of sales offered from the lists drawn once with
// the form (a form takes a hundred lines: a drop-down a line would
// outweigh the page), the default's tax code a drop-down; none for a
// field that is typed (the item key, a text, a quantity, a price). A new order's searches follow its company's
// field; a change's company is its order's, named in the lookup's
// address.
func orderEntryPick(f OrderEntryForm, name, value string, line bool) *ds.Pick {
	switch name {
	case FieldOrderEntryMaterial:
		return f.Picks.Materials.Search("")
	case FieldOrderEntryUnit:
		return f.Picks.Units.Shared(oeUnitList)
	case FieldOrderEntryAccount:
		if f.Edit {
			return searchIn(f.Picks.Accounts, f.Company)
		}
		return f.Picks.Accounts.Search(orderEntryCompany)
	case FieldOrderEntryKey:
		if f.Edit {
			return searchIn(f.Picks.Keys, f.Company)
		}
		return f.Picks.Keys.Search(orderEntryCompany)
	case FieldOrderEntryTaxCode:
		if line {
			return f.Picks.TaxCodes.Shared(oeTaxList)
		}
		return f.Picks.TaxCodes.Choose(value, true, "")
	}
	return nil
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
		fields = append(fields, hinted(orderEntryField(f, field), orderEntryPick(f, fd.Name, f.Values[field.Name], false)))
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
		lines.Lines = append(lines.Lines, orderEntryLine(f, l))
	}
	return lines
}

// orderEntryLine is one line of the form: of an item the order has, the
// fields a change does not change are shown read-only; every other field
// that names a code takes its pick list, and the suggestions it took
// while typed only where the person may not read that list.
func orderEntryLine(f OrderEntryForm, l OrderEntryLine) ds.EditLine {
	head := ds.M(i18n.EntryLineHeading, l.No)
	if l.ItemNo != "" {
		head = ds.M(i18n.OrderEntryItemHeading, l.ItemNo)
	}
	line := ds.EditLine{Head: head}
	for i, fd := range OrderEntryLineFields {
		attrs, pick := templ.Attributes{"translate": "no", "autocomplete": "off"}, (*ds.Pick)(nil)
		switch kept := l.ItemNo != "" && !fd.Changes; {
		case kept:
			attrs["readonly"] = true
		case fd.Numeric:
			attrs["inputmode"] = "decimal"
		default:
			if pick = orderEntryPick(f, fd.Name, l.Values[fd.Name], true); fd.List != "" && (pick == nil || pick.Unread) {
				attrs["list"] = fd.List
			}
		}
		if l.Focus && i == 0 {
			attrs["autofocus"] = true
		}
		line.Cells = append(line.Cells, ds.EditCell{ID: lineID(l.No, fd.Name), Name: fd.Name, Value: l.Values[fd.Name], Numeric: fd.Numeric,
			Code: !fd.Numeric && !fd.Text, Error: keyMsg(l.Errors[fd.Name]), Attrs: attrs, Pick: pick})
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
