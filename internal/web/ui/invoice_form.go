package ui

import (
	"context"
	"net/url"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The ids of the change form's parts htmx replaces, and of its buttons.
const (
	invoiceItemsID   = "invoice-items"
	invoiceButtonsID = "invoice-buttons"
)

// InvoiceLists are the pick lists of a line's fields (lookups.go,
// ADR-0087), all of the invoice's company (Company, its id): the units
// and its input tax codes listed, its accounts, cost centers and profit
// centers searched.
type InvoiceLists struct {
	Company                                    string
	Units, TaxCodes, Accounts, Centers, Profit Lookup
}

// searchIn is the search picker of a company's list on a form no field
// of which names the company (a document's change: the document's own).
// The lookup is asked with the company in its address.
func searchIn(l Lookup, company string) *ds.Pick {
	pick := l.Search("")
	if pick != nil && pick.Search != "" {
		pick.Search += "?" + url.Values{FieldCompany: {company}}.Encode()
	}
	return pick
}

// pick is the pick list of a line's field that holds value: a drop-down
// of the units or of the company's input tax codes, a search of its
// accounts, cost centers or profit centers; none for a field that is
// typed (a text, a quantity, an amount, the order's item number).
func (l InvoiceLists) pick(name, value string) *ds.Pick {
	switch name {
	case FieldItemUnit:
		return l.Units.Choose(value, false, "")
	case FieldItemTaxCode:
		return l.TaxCodes.Choose(value, true, "")
	case FieldItemAccount:
		return searchIn(l.Accounts, l.Company)
	case FieldItemCostCenter:
		return searchIn(l.Centers, l.Company)
	case FieldItemProfit:
		return searchIn(l.Profit, l.Company)
	}
	return nil
}

// InvoiceEdit is a parked invoice's change (T73e2): its header and lines
// as the document should read, sent as a merge patch of what changed. It
// is a form of the design system (ds.FormPage, ADR-0085).
func InvoiceEdit(s Shell, f InvoiceForm) templ.Component {
	return Screen(s, invoiceEditPage(f))
}

// invoiceEditPage fills the form: the header's fields as its section,
// then the lines, and the buttons in the bar that stays in view.
func invoiceEditPage(f InvoiceForm) ds.FormPage {
	p := ds.FormPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvoicesTitle), Href: InvoicesPath}, {Label: ds.M(i18n.InvoiceTitle), Href: f.Back}, {Label: ds.M(i18n.InvoiceEditTitle)}},
			Title:      ds.M(i18n.InvoiceEditTitle), Code: f.Number, Sub: ds.M(i18n.InvoiceEditLead),
			Actions: ds.Button{Label: ds.M(i18n.OrderBack), Href: f.Back, Icon: "arrow-left"},
		},
		Form: ds.Form{Action: f.Action, CSRF: f.CSRF, Hidden: invoiceOpened(f),
			Sections: []ds.Section{{Title: ds.M(i18n.InvoiceEditHeader), Fields: invoiceHeaderFields(f)}},
			Body:     invoiceItems(f),
			Actions:  ds.Region{ID: invoiceButtonsID, Row: true, Body: invoiceButtons(f)}},
	}
	if f.Refusal != nil {
		p.Notice = invoiceRefusal(*f.Refusal)
	}
	return p
}

// invoiceOpened are the form's hidden fields: the invoice's ETag and the
// form's idempotency key, then the header's and each line's values the
// form was opened with, sent beside what the person typed so the change
// is what the person changed.
func invoiceOpened(f InvoiceForm) []ds.Hidden {
	out := sentHidden(f.ETag, f.Key)
	for _, name := range headerFields {
		out = append(out, ds.Hidden{Name: FieldWas + name, Value: f.Was[name]})
	}
	for _, opened := range f.Opened {
		for _, name := range OpenedFieldNames() {
			out = append(out, ds.Hidden{Name: FieldWas + name, Value: opened[name]})
		}
	}
	return out
}

// invoiceHeaderFields are the header's fields, each with its hint and
// what is wrong with it; an amount beside the invoice's currency.
func invoiceHeaderFields(f InvoiceForm) []ds.Field {
	text := func(kind, id, name string, label, hint i18n.Key, value string) ds.Field {
		return ds.Field{Kind: kind, ID: id, Name: name, Label: ds.M(label), Help: keyMsg(hint), Value: value, Error: keyMsg(f.Errors[name]), Attrs: invoiceTyped()}
	}
	amount := func(id, name string, label i18n.Key, value string) ds.Field {
		return ds.Field{Kind: ds.AmountField, ID: id, Name: name, Label: ds.M(label), Help: ds.M(i18n.InvoiceEditAmountHint, f.Currency), Value: value,
			Unit: f.Currency, Error: keyMsg(f.Errors[name]), Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}}
	}
	return []ds.Field{
		text(ds.TextField, "invoice-reference", FieldSupplierReference, i18n.InvoiceReference, i18n.InvoiceEditReferenceHint, f.Reference),
		text(ds.DateField, "invoice-date", FieldInvoiceDate, i18n.InvoiceDate, "", f.InvoiceDate),
		text(ds.DateField, "invoice-posting", FieldPostingDate, i18n.InvoicePosting, i18n.InvoiceEditPostingHint, f.PostingDate),
		text(ds.DateField, "invoice-taxdate", FieldTaxDate, i18n.InvoiceTaxDate, i18n.InvoiceEditTaxDateHint, f.TaxDate),
		amount("invoice-gross", FieldGross, i18n.InvoiceGross, f.Gross),
		amount("invoice-tax", FieldTax, i18n.InvoiceTax, f.Tax),
	}
}

// invoiceButtons are the form's buttons, outside the section htmx swaps:
// the send first, so it is the button Enter presses in a field (HTML's
// implicit submission), and the line's add while the form takes another:
// a real submit without htmx, the lines' section alone swapped with it.
func invoiceButtons(f InvoiceForm) templ.Component {
	send := ds.Button{Label: ds.M(i18n.InvoiceEditSave), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "invoice-send-button"}}
	if !f.CanAdd() {
		return send
	}
	return ds.Group(send, ds.Button{Label: ds.M(i18n.EntryAddLine), Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd,
		Attrs: templ.Attributes{"id": "invoice-add-button", "hx-post": string(templ.URL(f.Action)), "hx-target": "#" + invoiceItemsID, "hx-swap": "outerHTML"}})
}

// InvoiceItemsSwap is what htmx swaps when the form's lines change: the
// lines' section, and the buttons out of band, the add offered while the
// form takes another line.
func InvoiceItemsSwap(f InvoiceForm) templ.Component {
	return ds.Group(invoiceItems(f), ds.Region{Swap: "innerHTML:#" + invoiceButtonsID, Body: invoiceButtons(f)})
}

// invoiceItems are the form's lines, the section htmx swaps when a line
// is added or left out.
func invoiceItems(f InvoiceForm) ds.Region {
	body := []templ.Component{ds.M(i18n.InvoiceEditItemsHint)}
	if f.LinesError != "" {
		body = append(body, ds.Message{Tone: ds.Danger, Body: ds.M(f.LinesError)})
	}
	for _, it := range f.Items {
		body = append(body, invoiceItem(f, it))
	}
	return ds.Region{ID: invoiceItemsID, Body: ds.Card{Title: ds.M(i18n.InvoiceEditItems), Body: ds.Group(body...)}}
}

// invoiceItem is one line of an invoice's change: the invoice's line it
// shows (empty for one added in the form), its fields, what the API
// refused of it, and its box to leave it out: on the next send without
// htmx, at once with it, which posts the form for its lines (ADR-0052
// §8).
func invoiceItem(f InvoiceForm, it ItemInput) ds.Fieldset {
	from := ""
	if it.From > 0 {
		from = strconv.Itoa(it.From)
	}
	group := ds.Fieldset{Legend: ds.M(i18n.InvoiceEditItem, it.No), Hidden: []ds.Hidden{{Name: FieldItemFrom, Value: from}}}
	for i, name := range shownFields(f.HasOrder) {
		group.Fields = append(group.Fields, invoiceItemField(f, it, name, i == 0))
	}
	var below []templ.Component
	if len(it.Refused) > 0 {
		below = append(below, ds.Message{Tone: ds.Danger, Body: invoiceItemRefused(it.Refused)})
	}
	group.Below = ds.Group(append(below, ds.Check{ID: itemID(it.No, FieldItemRemove), Name: FieldItemRemove, Value: strconv.Itoa(it.No),
		Label: ds.M(i18n.EntryLineRemove),
		Attrs: templ.Attributes{"hx-post": string(templ.URL(f.Action)), "hx-trigger": "change", "hx-target": "#" + invoiceItemsID, "hx-swap": "outerHTML"}})...)
	return group
}

// invoiceItemField is one field of a line: its label, hint and error, a
// number's input mode, the amount beside the invoice's currency, the pick
// list of a field that names a code, and the focus on the first field of
// a line just added.
func invoiceItemField(f InvoiceForm, it ItemInput, name string, first bool) ds.Field {
	fd := ds.Field{ID: itemID(it.No, name), Name: name, Label: ds.M(itemLabel(name)), Help: ds.M(itemHint(name)), Value: ItemValue(it, name),
		Error: keyMsg(it.Errors[name]), Attrs: templ.Attributes{"translate": "no", "autocomplete": "off"}, Pick: f.pick(name, ItemValue(it, name))}
	switch name {
	case FieldItemQuantity:
		fd.Attrs["inputmode"] = "decimal"
	case FieldItemAmount:
		fd.Kind, fd.Unit = ds.AmountField, f.Currency
	case FieldItemOrder:
		fd.Attrs["inputmode"] = "numeric"
	}
	if first && it.Focus {
		fd.Attrs["autofocus"] = true
	}
	return fd
}

// invoiceItemRefused is what the API refused of a line: each field by
// its label and why, or the line as a whole.
func invoiceItemRefused(refused []FieldRefusal) templ.Component {
	var out []templ.Component
	for i, rf := range refused {
		if i > 0 {
			out = append(out, ds.Value(" "))
		}
		if rf.Field == "" {
			out = append(out, ds.M(i18n.EntryLineRefused, rf.Reason))
			continue
		}
		out = append(out, ds.Text(func(ctx context.Context) string {
			return i18n.T(ctx, i18n.EntryFieldRefusedOn, i18n.T(ctx, rf.Field), rf.Reason)
		}))
	}
	return ds.Group(out...)
}
