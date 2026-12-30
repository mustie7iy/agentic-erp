package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A partner's tax numbers in a form (lane tns: product owner 2026-12-30,
// "Replace the typed tax number scheme field with a list, filtered by the
// country that issued the number"; ADR-0088): a line a number, in the
// lines the design system has for a document's (ds.EditLines, as the
// repeating fields of lane lrep). A line's country narrows its schemes,
// the country's default chosen; a line without a number names nothing. A
// number is never written back into the page (SupplierSecret): a form
// shown again asks for it again and says so.

// FieldSupplierTaxCountry is the country that issued a line's number.
const FieldSupplierTaxCountry = "tax_country"

// taxNumberLines is how many lines the form starts with, and taxMoreLines
// how many empty ones its button for more adds: more than one, since what
// was typed is asked for again.
const (
	taxNumberLines = 3
	taxMoreLines   = 3
)

// TaxNumberLine is a line as the person sent it: the country, the scheme
// and the list of that country's schemes, and what is wrong with the
// scheme and with the number.
type TaxNumberLine struct {
	Country, Scheme         string
	Schemes                 Lookup
	SchemeError, ValueError ds.Msg
}

// wrong reports whether something is said of the line.
func (l TaxNumberLine) wrong() bool { return !l.SchemeError.Empty() || !l.ValueError.Empty() }

// TaxNumbers are a partner's form's tax numbers: the lines sent, the line
// a further number starts from (the partner's own country), the countries
// that have schemes, whether the person asked for more lines, and the
// numbers the partner holds already (a change's form).
type TaxNumbers struct {
	Countries Lookup
	Lines     []TaxNumberLine
	Empty     TaxNumberLine
	More      bool
	Held      []SupplierTaxID
}

// taxLineID is the id of a cell of the i-th line.
func taxLineID(name string, i int) string { return supplierFieldID(name) + "-" + strconv.Itoa(i+1) }

// shown are the lines the form draws: those sent, then the empty ones.
func (t TaxNumbers) shown() []TaxNumberLine {
	n := max(taxNumberLines, len(t.Lines)+1)
	if t.More {
		n = len(t.Lines) + taxMoreLines
	}
	out := append([]TaxNumberLine{}, t.Lines...)
	for len(out) < n {
		out = append(out, t.Empty)
	}
	return out
}

// lines are the numbers as the form enters them.
func (t TaxNumbers) lines() ds.EditLines {
	out := ds.EditLines{ID: "partner-tax-numbers", Title: ds.M(i18n.SupplierTaxTitle), Help: ds.M(i18n.TaxNumbersHint),
		Columns: columns([]i18n.Key{i18n.LineNo, i18n.TaxNumberCountry, i18n.SupplierTaxScheme, i18n.TaxNumberValue})}
	for i, l := range t.shown() {
		country := taxLineID(FieldSupplierTaxCountry, i)
		out.Lines = append(out.Lines, ds.EditLine{Head: ds.M(i18n.EntryLineHeading, i+1), Cells: []ds.EditCell{
			{ID: country, Name: FieldSupplierTaxCountry, Value: l.Country, Pick: t.Countries.Choose(l.Country, true, "")},
			{ID: taxLineID(FieldSupplierTaxScheme, i), Name: FieldSupplierTaxScheme, Value: l.Scheme, Error: l.SchemeError, Code: true,
				Pick: l.Schemes.Choose(l.Scheme, true, "#"+country), Attrs: typed("")},
			{ID: taxLineID(FieldSupplierTaxValue, i), Name: FieldSupplierTaxValue, Error: l.ValueError, Code: true, Attrs: typed("")}}})
	}
	return out
}

// problems are the ways to the lines something is wrong with, for the
// form's summary.
func (t TaxNumbers) problems() []ds.Link {
	var out []ds.Link
	for i, l := range t.Lines {
		if l.wrong() {
			field := FieldSupplierTaxValue
			if !l.SchemeError.Empty() {
				field = FieldSupplierTaxScheme
			}
			out = append(out, ds.Link{Label: ds.M(i18n.TaxNumberLine, i+1), Href: "#" + taxLineID(field, i)})
		}
	}
	return out
}

// moreTaxNumbers is the button that asks for more lines: a submit naming
// OpAdd, which sends nothing to the API.
func moreTaxNumbers() ds.Button {
	b := addLineButton("partner-tax-more")
	b.Label = ds.M(i18n.TaxNumbersMore)
	return b
}

// heldTaxNumbers are the numbers a partner holds, above the lines that
// add to them or replace them; nothing for a new partner.
func heldTaxNumbers(held []SupplierTaxID) templ.Component {
	if len(held) == 0 {
		return templ.NopComponent
	}
	return ds.Card{Title: ds.M(i18n.TaxNumbersHeld), Body: supplierTaxTable(held, i18n.SupplierTaxNone)}
}

// supplierTaxTable are a partner's tax numbers by their last characters,
// a non-resident simplified registration marked; empty says it has none.
func supplierTaxTable(ids []SupplierTaxID, empty i18n.Key) ds.Table {
	t := ds.Table{
		Caption: ds.M(i18n.SupplierTaxTitle),
		Columns: columns([]i18n.Key{i18n.SupplierTaxScheme, i18n.SupplierTaxValue, i18n.TaxNumberRegistration}),
		Empty:   ds.Empty{Icon: "contact-card", Title: ds.M(empty)},
		Density: "compact",
	}
	for _, id := range ids {
		var mark templ.Component = none
		if id.NonResident {
			mark = ds.Tag{Label: ds.M(i18n.TaxNumberNonResident), Tone: ds.Warning}
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(id.Scheme), ds.Code(Masked(id.Last4)), mark}})
	}
	return t
}

// nonResidentNote says what follows from a non-resident simplified
// registration, under the partner's numbers; nothing without one.
func nonResidentNote(ids []SupplierTaxID) templ.Component {
	for _, id := range ids {
		if id.NonResident {
			return ds.Message{Tone: ds.Warning, ID: "tax-non-resident", Title: ds.M(i18n.TaxNumberNonResident), Body: ds.M(i18n.TaxNumberNonResidentBody)}
		}
	}
	return templ.NopComponent
}
