package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The form of a change to a released purchase order (batch 118, lane
// orderchanges): a new change's, or a draft's. It gives the order as it
// is to read, as createPurchaseOrderChange takes it: the reason, the
// order date and payment terms, the items the order has, each by its
// number with what a released item may change, and items to add. The API
// numbers items by their place, so only the last are taken out.

// The form's fields: the header's, an item's (one of each for every item
// the order or the draft has, in their order) and an added item's.
const (
	FieldPOChangeReason      = "reason"
	FieldPOChangeOrderDate   = "order_date"
	FieldPOChangeTerm        = "payment_term_code"
	FieldPOChangeDescription = "item_description"
	FieldPOChangeQuantity    = "item_quantity"
	FieldPOChangePrice       = "item_unit_price"
	FieldPOChangePer         = "item_price_unit"
	FieldPOChangeTaxCode     = "item_tax_code"
	FieldPOChangeDelivery    = "item_delivery_date"
	FieldPOChangeRemove      = "item_remove"
	FieldPOChangeUnit        = "new_unit"
	FieldPOChangeAccount     = "new_account"
	FieldPOChangeCostCenter  = "new_cost_center"
	// POChangeAdded begins the name of an added item's field that an
	// item has too (its description, quantity, price, …).
	POChangeAdded = "new_"
)

// POChangeItemFields are an item's fields in the form's order;
// POChangeAddFields an added item's, by their names in the form.
var (
	POChangeItemFields = []string{FieldPOChangeDescription, FieldPOChangeQuantity, FieldPOChangePrice, FieldPOChangePer, FieldPOChangeTaxCode,
		FieldPOChangeDelivery}
	POChangeAddFields = []string{POChangeAdded + FieldPOChangeDescription, POChangeAdded + FieldPOChangeQuantity, FieldPOChangeUnit,
		POChangeAdded + FieldPOChangePrice, POChangeAdded + FieldPOChangePer, POChangeAdded + FieldPOChangeTaxCode, POChangeAdded + FieldPOChangeDelivery,
		FieldPOChangeAccount, FieldPOChangeCostCenter}
)

// poChangeLabels are the columns' labels by an item's field; an added
// item's field that an item has too reads as the item's.
var poChangeLabels = map[string]i18n.Key{
	FieldPOChangeDescription: i18n.POChangeDescription, FieldPOChangeQuantity: i18n.POChangeQuantity, FieldPOChangePrice: i18n.POChangePrice,
	FieldPOChangePer: i18n.POChangePer, FieldPOChangeTaxCode: i18n.POChangeTaxCode, FieldPOChangeDelivery: i18n.POChangeDelivery,
	FieldPOChangeUnit: i18n.POChangeUnit, FieldPOChangeAccount: i18n.POChangeAccount, FieldPOChangeCostCenter: i18n.POChangeCostCenter,
}

// POChangeRefused is what the API refused of an item: its field, "" for
// the item as a whole, and the reason's code.
type POChangeRefused struct{ Field, Reason string }

// POChangeLine is one line of the form: an item by its number with its
// unit, or an added item by its place; its values and what is wrong with
// each by its field's name, whether it is taken out, and what the API
// refused of it.
type POChangeLine struct {
	No      int
	Unit    string
	Values  map[string]string
	Errors  map[string]i18n.Key
	Remove  bool
	Refused []POChangeRefused
}

// POChangeForm is the form. Barred is a person who may not write
// changes, Closed why there is nothing to edit (an order not released, a
// change no longer a draft): neither has a form.
type POChangeForm struct {
	Order                   POChangeOrder
	Edit                    bool
	Back                    string // the page the form leads back to
	Barred                  bool
	Closed                  i18n.Key
	Action, CSRF, Key, ETag string
	Currency                string
	Reason, OrderDate, Term string
	Errors                  map[string]i18n.Key
	Items, Added            []POChangeLine
	ItemsError              i18n.Key
	Picks                   POChangePicks
	Refusal                 *Refusal
}

// POChangePicks are the form's pick lists (lookups.go, ADR-0087), all of
// the order's company (Company, its id): the payment terms listed, the
// company's tax codes of purchases and the units lists the lines'
// columns share, its accounts and cost centers searched.
type POChangePicks struct {
	Company                                   string
	Terms, TaxCodes, Units, Accounts, Centers Lookup
}

// The ids of the lists the lines' columns share, each drawn once.
const (
	poChangeTaxCodes = "pochange-tax-codes"
	poChangeUnits    = "pochange-units"
)

// lists are the lists the lines' columns share, for a person who reads
// them.
func (p POChangePicks) lists() []templ.Component {
	var out []templ.Component
	if p.TaxCodes.searched() {
		out = append(out, p.TaxCodes.SharedList(poChangeTaxCodes))
	}
	if p.Units.searched() {
		out = append(out, p.Units.SharedList(poChangeUnits))
	}
	return out
}

// pick is the pick list of a line's field: an item's and an added
// item's tax code and an added item's unit from the column's list, an
// added item's account and cost center searched among the company's;
// none for a text, a quantity, a price or a date.
func (p POChangePicks) pick(name string) *ds.Pick {
	switch name {
	case FieldPOChangeTaxCode, POChangeAdded + FieldPOChangeTaxCode:
		return p.TaxCodes.Shared(poChangeTaxCodes)
	case FieldPOChangeUnit:
		return p.Units.Shared(poChangeUnits)
	case FieldPOChangeAccount:
		return searchIn(p.Accounts, p.Company)
	case FieldPOChangeCostCenter:
		return searchIn(p.Centers, p.Company)
	}
	return nil
}

// backText names the page the form leads back to: a draft's page, or
// the order's changes.
func (f POChangeForm) backText() i18n.Key {
	if f.Edit {
		return i18n.POChangeBackOne
	}
	return i18n.POChangeBack
}

// POChangeFormPage is the form's page on the form template, under its
// order's changes; without a form, a document page that says why.
func POChangeFormPage(s Shell, f POChangeForm) templ.Component {
	title := i18n.POChangeNewTitle
	if f.Edit {
		title = i18n.POChangeEditTitle
	}
	back := ds.Button{Label: ds.M(f.backText()), Kind: ds.Subtle, Href: f.Back}
	header := ds.PageHeader{
		Breadcrumb: poChangeCrumbs(f.Order, ds.Crumb{Label: ds.M(i18n.POChangeNav), Href: PurchaseOrderChangesPath(f.Order.ID)}, ds.Crumb{Label: ds.M(title)}),
		Title:      ds.M(title), Code: f.Order.Number, Sub: ds.M(i18n.POChangeFormLead)}
	switch {
	case f.Barred:
		return Screen(s, barredPage(ds.PageHeader{Title: ds.M(title)}, i18n.POChangeBarredTitle, i18n.POChangeBarred))
	case f.Closed != "":
		return Screen(s, ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, ID: "pochange-closed", Title: ds.M(i18n.POChangeClosedTitle),
			Body: ds.M(f.Closed), Items: []ds.Link{{Label: back.Label, Href: f.Back}}}})
	}
	return Screen(s, ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: poChangeForm(f, back)})
}

// poChangeForm is the form: a real form posting the CSRF token, its own
// idempotency key and, for a draft, the change's ETag as If-Match; the
// header, then the items and those to add, and beside its send the way
// back. What a person typed is data.
func poChangeForm(f POChangeForm, back ds.Button) ds.Form {
	hidden, send := []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}, i18n.POChangeCreate
	if f.Edit {
		hidden, send = sentHidden(f.ETag, f.Key), i18n.POChangeSave
	}
	field := func(fd ds.Field) ds.Field {
		fd.Attrs = templ.Attributes{"translate": "no"}
		return msgError(fd, f.Errors[fd.Name])
	}
	return ds.Form{ID: "pochange-form", Action: f.Action, CSRF: f.CSRF, Hidden: hidden, Attrs: templ.Attributes{"autocomplete": "off"},
		Sections: []ds.Section{{Title: ds.M(i18n.POChangeHeaderTitle), Fields: []ds.Field{
			field(ds.Field{Kind: ds.TextAreaField, ID: "pochange-reason", Name: FieldPOChangeReason, Label: ds.M(i18n.POChangeColReason),
				Help: ds.M(i18n.POChangeReasonHint), Value: f.Reason, Required: true, Wide: true}),
			field(ds.Field{Kind: ds.DateField, ID: "pochange-order-date", Name: FieldPOChangeOrderDate, Label: ds.M(i18n.POChangeOrderDate),
				Help: ds.M(i18n.POChangeOrderDateHint), Value: f.OrderDate, Optional: true}),
			picked(field(ds.Field{ID: "pochange-term", Name: FieldPOChangeTerm, Label: ds.M(i18n.POChangeTerm), Help: ds.M(i18n.POChangeTermHint), Value: f.Term,
				Code: true, Optional: true}), f.Picks.Terms.Choose(f.Term, true, "")),
		}}},
		Body: ds.Group(append(f.Picks.lists(), poChangeLines(f), poChangeAdded(f))...),
		Actions: ds.Group(ds.Button{Label: ds.M(send), Kind: ds.Primary, Submit: true, Attrs: templ.Attributes{"id": "pochange-send"}},
			back)}
}

// poChangeColumns are a table of lines' columns: the line's name, its
// fields, and for an item its box that takes it out.
func poChangeColumns(fields []string, remove bool) []ds.Column {
	cols := []ds.Column{{Label: ds.M(i18n.POChangeItem)}}
	for _, name := range fields {
		cols = append(cols, ds.Column{Label: ds.M(poChangeLabel(name)), Numeric: poChangeNumeric(name)})
	}
	if remove {
		cols = append(cols, ds.Column{Label: ds.M(i18n.POChangeRemove)})
	}
	return cols
}

// poChangeLabel is a field's label; poChangeBase the item's field an
// added item's is.
func poChangeLabel(name string) i18n.Key { return poChangeLabels[poChangeBase(name)] }

func poChangeBase(name string) string {
	if _, own := poChangeLabels[name]; own {
		return name
	}
	return name[len(POChangeAdded):]
}

// poChangeNumeric reports whether a field is a quantity, a price or the
// quantity a price is for.
func poChangeNumeric(name string) bool {
	switch poChangeBase(name) {
	case FieldPOChangeQuantity, FieldPOChangePrice, FieldPOChangePer:
		return true
	}
	return false
}

// poChangeCells are a line's inputs, each with its error. A cell's id is
// short, its line's number and its field's place (a form of an order's
// items is a page that grows with them, ADR-0052 §10): the form itself
// tells the browser to complete nothing, and an input's value is no
// text a browser translates. A field that names a code takes its pick
// list (POChangePicks).
func poChangeCells(p POChangePicks, table string, fields []string, l POChangeLine) []ds.EditCell {
	cells := make([]ds.EditCell, 0, len(fields)+1)
	for i, name := range fields {
		cell := ds.EditCell{ID: POChangeCellID(table, l.No, i), Name: name, Value: l.Values[name], Numeric: poChangeNumeric(name),
			Code: !poChangeNumeric(name) && poChangeBase(name) != FieldPOChangeDescription, Pick: p.pick(name)}
		if cell.Numeric {
			cell.Attrs = templ.Attributes{"inputmode": "decimal"}
		}
		if err := l.Errors[name]; err != "" {
			cell.Error = ds.M(err)
		}
		cells = append(cells, cell)
	}
	return cells
}

// POChangeItems and POChangeAdds are the ids of the form's two tables of
// lines, which begin their cells' ids.
const (
	POChangeItems = "poci"
	POChangeAdds  = "poca"
)

// POChangeCellID is the id of the input of the line's field at place i
// of its table's fields.
func POChangeCellID(table string, line, i int) string {
	return table + strconv.Itoa(line) + "-" + strconv.Itoa(i)
}

// poChangeNotes are what the API refused of a line, by its field's name
// in the API and the reason's code, both shown as they are.
func poChangeNotes(l POChangeLine) []templ.Component {
	var notes []templ.Component
	for _, rf := range l.Refused {
		if rf.Field == "" {
			notes = append(notes, ds.M(i18n.POChangeItemRefused, rf.Reason))
			continue
		}
		notes = append(notes, ds.M(i18n.POChangeLineRefused, rf.Field, rf.Reason))
	}
	return notes
}

// poChangeLines are the items the order or the draft has, each a row of
// inputs named by its number and unit, with its box that takes it out.
func poChangeLines(f POChangeForm) ds.EditLines {
	lines := ds.EditLines{ID: POChangeItems, Title: ds.M(i18n.POChangeItemsTitle), Help: ds.M(i18n.POChangeItemsHint, f.Currency),
		Columns: poChangeColumns(POChangeItemFields, true)}
	if f.ItemsError != "" {
		lines.Error = ds.M(f.ItemsError)
	}
	for _, l := range f.Items {
		cells := append(poChangeCells(f.Picks, POChangeItems, POChangeItemFields, l), ds.EditCell{ID: POChangeCellID(POChangeItems, l.No, len(POChangeItemFields)),
			Name: FieldPOChangeRemove, Value: strconv.Itoa(l.No), Check: true})
		if l.Remove {
			cells[len(cells)-1].Attrs = templ.Attributes{"checked": true}
		}
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.POChangeItemHead, l.No, l.Unit), Cells: cells, Notes: poChangeNotes(l)})
	}
	return lines
}

// poChangeAdded are the lines of items to add; one left empty is left
// out.
func poChangeAdded(f POChangeForm) ds.EditLines {
	lines := ds.EditLines{ID: POChangeAdds, Title: ds.M(i18n.POChangeAddTitle), Help: ds.M(i18n.POChangeAddHint, f.Currency),
		Columns: poChangeColumns(POChangeAddFields, false)}
	for _, l := range f.Added {
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.POChangeAddHead, l.No), Cells: poChangeCells(f.Picks, POChangeAdds, POChangeAddFields, l),
			Notes: poChangeNotes(l)})
	}
	return lines
}
