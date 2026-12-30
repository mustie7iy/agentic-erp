package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The repeating fields (lane lrep: product owner 2026-12-29, "for the 30
// remaining fix it and create list"; ADR-0087). A field that held
// several codes at once (the serial numbers of an item a posting moves,
// an allocation cycle's basis accounts) is a line a code, each a search
// picker of the kind's list, in the lines the design system has for a
// document's lines (ds.EditLines). The lines always end with an empty
// one, a button beside the form's own asks for more (a submit that
// sends nothing to the API; the form's own button stays its first, the
// one Enter presses), and a line left empty names nothing. What is sent is the list of
// codes the API took before.

// LookupSerialNumber is the serial numbers whose last movement was in a
// company the person may act in, by number (the API's serial_number).
const LookupSerialNumber = "serial-number"

// OpAddBasis is what an allocation cycle's form asks with its button
// for another basis account: the form again, nothing sent.
const OpAddBasis = "add-basis"

// moreSerials is how many empty lines an item that names a serial number
// already gets when the person asks for more: such an item's material
// has serial numbers, one a unit.
const moreSerials = 5

// Picked is one value of a repeating field as sent, and what is wrong
// with it.
type Picked struct {
	Value string
	Error i18n.Key
}

// SerialItem is an item of a posting's form with the serial numbers it
// names: its number, what it is (a material, a description) and a
// number a line.
type SerialItem struct {
	No      int32
	Name    string
	Serials []Picked
}

// SerialPicks is the serial numbers' pick list of a posting's form: the
// list, the company it is searched in (its id; "" for every company the
// person may act in) and whether the person asked for more lines. Open
// is a form whose fields take a number the list does not hold and say
// so: a returns receipt's, where a unit the company never recorded (sold
// before it kept its stock here) still comes back; the list is what the
// field suggests (ADR-0087 As built, batch 155).
type SerialPicks struct {
	List    Lookup
	Company string
	More    bool
	Open    bool
}

// SerialField is the name of an item's serial number fields: the
// item's own, so that each item's numbers are read by its number.
func SerialField(item int32) string {
	return FieldStockOrderSerials + "_" + strconv.FormatInt(int64(item), 10)
}

// serialLines are a posting's serial numbers, a line a number under its
// item: those sent, then an empty line (moreSerials of them for an item
// that names one when more were asked for); more is the button that
// asks for more, which stands beside the form's own. Nothing for a form
// without items.
func serialLines(id string, items []SerialItem, p SerialPicks) (lines, more templ.Component) {
	if len(items) == 0 {
		return templ.NopComponent, templ.NopComponent
	}
	pick := p.List.Search("")
	if p.Company != "" {
		pick = searchIn(p.List, p.Company)
	}
	hint := i18n.SerialsHint
	if p.Open {
		hint = i18n.SerialsHintOpen
	}
	rows := ds.EditLines{ID: id, Title: ds.M(i18n.SerialsTitle), Help: ds.M(hint), Columns: columns([]i18n.Key{i18n.SerialsItem, i18n.SerialsNumber})}
	for _, it := range items {
		empty := 1
		if p.More && len(it.Serials) > 0 {
			empty = moreSerials
		}
		no := strconv.FormatInt(int64(it.No), 10)
		for k, v := range append(it.Serials[:len(it.Serials):len(it.Serials)], make([]Picked, empty)...) {
			rows.Lines = append(rows.Lines, ds.EditLine{Head: ds.M(i18n.SerialsLine, it.No, it.Name, k+1), Cells: []ds.EditCell{{
				ID: id + "-" + no + "-" + strconv.Itoa(k+1), Name: SerialField(it.No), Value: v.Value, Error: keyMsg(v.Error), Code: true, Pick: pick,
				Attrs: typed("")}}})
		}
	}
	return rows, ds.Button{Label: ds.M(i18n.SerialsMore), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd,
		Attrs: templ.Attributes{"id": id + "-more"}}
}

// allocBasisLines are a cycle's basis accounts, a line an account
// searched in the company's accounts (typed, with the form's
// suggestions, by a person who may not read that list): those sent,
// then an empty line, and what the API said of them as a whole.
func allocBasisLines(f AllocCycleForm) ds.EditLines {
	lines := ds.EditLines{ID: "alloc-basis-accounts", Title: ds.M(i18n.AllocBasisAccounts), Help: ds.M(i18n.AllocBasisAccountsHint),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.AllocBasisAccount})}
	if said, refused := f.Errors[FieldAllocBasisAccounts]; refused {
		lines.Error = formSaid(said)
	}
	for k, v := range append(f.Basis[:len(f.Basis):len(f.Basis)], Picked{}) {
		attrs, pick := typed(""), searchIn(f.Picks.Accounts, f.Picks.Company)
		if !f.Picks.Accounts.searched() {
			attrs, pick = typed(allocAccountsList), f.Picks.Accounts.Search("")
		}
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.EntryLineHeading, k+1), Cells: []ds.EditCell{{
			ID: "alloc-cycle-basis-accounts-" + strconv.Itoa(k+1), Name: FieldAllocBasisAccounts, Value: v.Value, Error: keyMsg(v.Error), Code: true,
			Pick: pick, Attrs: attrs}}})
	}
	return lines
}

// basisWrong reports whether something is said of the basis accounts.
func (f AllocCycleForm) basisWrong() bool {
	if _, refused := f.Errors[FieldAllocBasisAccounts]; refused {
		return true
	}
	for _, v := range f.Basis {
		if v.Error != "" {
			return true
		}
	}
	return false
}
