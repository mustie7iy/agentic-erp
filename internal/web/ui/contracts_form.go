package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The ids of the form's suggestions: the suppliers by number and the
// company's accounts by number.
const (
	contractSuppliers = "contract-suppliers"
	contractAccounts  = "contract-accounts"
)

// NewContract is the form of a new contract or scheduling agreement
// (createContract) on the form template (ADR-0085): its header, then its
// items as a table of inputs, as the journal entry's form has its lines.
// A person who may not manage contracts gets the notice and no form.
func NewContract(s Shell, f ContractForm) templ.Component {
	return Screen(s, contractFormPage(f))
}

// contractFormPage fills the page for the state the form is in.
func contractFormPage(f ContractForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ContractTitle), Href: ContractsPath}, {Label: ds.M(i18n.ContractNewTitle)}},
		Title:      ds.M(i18n.ContractNewTitle), Sub: ds.M(i18n.ContractNewLead),
	}
	if f.Barred {
		return ds.DocumentPage{Header: header, Notice: ds.Message{Tone: ds.Warning, Title: ds.M(i18n.ContractBarredTitle), Body: ds.M(i18n.ContractBarred)}}
	}
	return ds.FormPage{Header: header, Notice: journalNotice("", "", f.Refusal), Form: contractForm(f)}
}

// typed are the attributes of an input whose value is what a person
// typed: data, never translated or completed by the browser; with the
// suggestions it takes, when list names them.
func typed(list string) templ.Attributes {
	a := templ.Attributes{"translate": "no", "autocomplete": "off"}
	if list != "" {
		a["list"] = list
	}
	return a
}

// contractForm is the form: a real form posting the CSRF token and its
// own idempotency key. The send is its first button, so it is the one
// Enter presses in a field; the item's add is a submit too, and the
// server draws the form again with one more item.
func contractForm(f ContractForm) ds.Form {
	field := func(fd ds.Field, list string) ds.Field {
		fd.Value, fd.Attrs = f.Values[fd.Name], typed(list)
		return msgError(fd, f.Errors[fd.Name])
	}
	fields := []ds.Field{
		{Kind: ds.SelectField, ID: "contract-kind", Name: FieldContractKind, Label: ds.M(i18n.ContractKind), Help: ds.M(i18n.ContractKindHint),
			Options: labelOptions("", f.Kinds)[1:]},
		msgError(ds.Field{Kind: ds.SelectField, ID: "contract-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Options: options(f.Companies)},
			f.Errors[FieldCompany]),
		field(ds.Field{ID: "contract-supplier", Name: FieldSupplier, Label: ds.M(i18n.ContractSupplier), Help: ds.M(i18n.ContractSupplierHint), Code: true,
			Required: true}, contractSuppliers),
		field(ds.Field{ID: "contract-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: ds.M(i18n.ContractCurrencyHint), Code: true,
			Required: true}, ""),
		field(ds.Field{Kind: ds.DateField, ID: "contract-valid-from", Name: FieldValidFrom, Label: ds.M(i18n.ContractValidFrom), Help: ds.M(i18n.FilterDateHint),
			Required: true}, ""),
		field(ds.Field{Kind: ds.DateField, ID: "contract-valid-to", Name: FieldValidTo, Label: ds.M(i18n.ContractValidTo), Help: ds.M(i18n.FilterDateHint),
			Required: true}, ""),
		field(ds.Field{Kind: ds.AmountField, ID: "contract-target", Name: FieldTargetValue, Label: ds.M(i18n.ContractTarget), Help: ds.M(i18n.ContractTargetHint),
			Required: true}, ""),
	}
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.ContractCreateButton), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "contract-send-button"}}}
	if f.CanAdd {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ContractAddItem), Kind: ds.Subtle, Icon: "add", Submit: true, Name: FieldOp, Value: OpAdd,
			Attrs: templ.Attributes{"id": "contract-add-button"}})
	}
	return ds.Form{ID: "contract-form", Action: NewContractPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.ContractHeaderTitle), Fields: fields}},
		Body: ds.Group(ds.Suggestions{ID: contractSuppliers, Options: options(f.Suppliers)}, ds.Suggestions{ID: contractAccounts, Options: options(f.Accounts)},
			contractLines(f)),
		Actions: ds.Group(actions...)}
}

// contractItemLabels are the labels of an item's columns in the form, by
// its fields' names.
var contractItemLabels = map[string]i18n.Key{FieldItemKey: i18n.ContractItemKey, FieldItemDescription: i18n.ContractItemDescription,
	FieldItemPrice: i18n.ContractItemPrice, FieldItemPer: i18n.ContractItemPer, FieldItemUnit: i18n.ContractItemUnit, FieldItemAccount: i18n.ContractItemAccount}

// contractNumeric reports whether an item's field is a price or a count.
func contractNumeric(name string) bool { return name == FieldItemPrice || name == FieldItemPer }

// contractLines are the form's items: a table of inputs, an item a row,
// each field with its error, and its box to leave the item out.
func contractLines(f ContractForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.ContractItemNo)}}
	for _, name := range ContractItemFields {
		cols = append(cols, ds.Column{Label: ds.M(contractItemLabels[name]), Numeric: contractNumeric(name)})
	}
	lines := ds.EditLines{ID: "contract-items", Title: ds.M(i18n.ContractItemsTitle), Help: ds.M(i18n.ContractItemsHint), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.ContractItemRemove)})}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, contractLine(l))
	}
	return lines
}

// contractLine is one item of the form. The price is typed as an amount,
// the account by its number with the company's accounts suggested.
func contractLine(l ContractLine) ds.EditLine {
	no := strconv.Itoa(l.No)
	line := ds.EditLine{Head: ds.M(i18n.ContractItemHeading, l.No)}
	for _, name := range ContractItemFields {
		cell := ds.EditCell{ID: "contract-item-" + no + "-" + name, Name: name, Value: l.Values[name], Numeric: contractNumeric(name),
			Code: name == FieldItemKey || name == FieldItemUnit || name == FieldItemAccount, Error: keyMsg(l.Errors[name]), Attrs: typed("")}
		switch name {
		case FieldItemAccount:
			cell.Attrs = typed(contractAccounts)
		case FieldItemPrice:
			cell.Attrs["inputmode"] = "decimal"
		case FieldItemPer:
			cell.Attrs["inputmode"] = "numeric"
		}
		line.Cells = append(line.Cells, cell)
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: "contract-item-" + no + "-remove", Name: FieldItemRemove, Value: no, Check: true})
	return line
}
