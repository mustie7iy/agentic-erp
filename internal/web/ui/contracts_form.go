package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The selector of the form's company, which the suppliers' and the
// accounts' searches are asked with, and the id of the units the items'
// column offers.
const (
	contractCompany = "#contract-company"
	contractUnits   = "contract-units"
)

// NewContract is the form of a new contract or scheduling agreement
// (createContract) on the form template (ADR-0085): its header, then its
// items as a table of inputs, as the journal entry's form has its lines.
// A person who may not manage contracts gets the notice and no form.
func NewContract(s Shell, f ContractForm) templ.Component {
	return Screen(s, contractFormPage(f))
}

// contractFormPage fills the page for the state the form is in: a new
// contract's, or with Edit a draft's change, whose kind, company,
// supplier and currency are facts beside the form.
func contractFormPage(f ContractForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ContractTitle), Href: ContractsPath}, {Label: ds.M(i18n.ContractNewTitle)}},
		Title:      ds.M(i18n.ContractNewTitle), Sub: ds.M(i18n.ContractNewLead),
	}
	if e := f.Edit; e != nil {
		header = ds.PageHeader{Title: ds.M(i18n.ContractEditTitle), Sub: ds.M(i18n.ContractEditLead), Code: e.Number,
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.ContractTitle), Href: ContractsPath}, {Label: ds.M(i18n.ContractDocTitle), Href: e.Back},
				{Label: ds.M(i18n.ContractEditTitle)}}}
	}
	if f.Barred {
		return barredPage(header, i18n.ContractBarredTitle, i18n.ContractBarred)
	}
	if e := f.Edit; e != nil {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ContractKind), Value: labelMsg(e.Kind)},
			{Label: ds.M(i18n.InvoiceCompany), Value: party(e.Company)}, {Label: ds.M(i18n.ContractSupplier), Value: party(e.Supplier)},
			{Label: ds.M(i18n.EntryCurrency), Value: ds.Code(e.Currency)}}}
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
	field := func(fd ds.Field, pick *ds.Pick) ds.Field {
		fd.Value, fd.Attrs = f.Values[fd.Name], typed("")
		return msgError(picked(fd, pick), f.Errors[fd.Name])
	}
	validity := []ds.Field{
		field(ds.Field{Kind: ds.DateField, ID: "contract-valid-from", Name: FieldValidFrom, Label: ds.M(i18n.ContractValidFrom),
			Required: true}, nil),
		field(ds.Field{Kind: ds.DateField, ID: "contract-valid-to", Name: FieldValidTo, Label: ds.M(i18n.ContractValidTo),
			Required: true}, nil),
		field(ds.Field{Kind: ds.AmountField, ID: "contract-target", Name: FieldTargetValue, Label: ds.M(i18n.ContractTarget), Help: ds.M(i18n.ContractTargetHint),
			Required: true}, nil),
	}
	fields := append([]ds.Field{
		{Kind: ds.SelectField, ID: "contract-kind", Name: FieldContractKind, Label: ds.M(i18n.ContractKind), Help: ds.M(i18n.ContractKindHint),
			Options: labelOptions("", f.Kinds)[1:]},
		msgError(ds.Field{Kind: ds.SelectField, ID: "contract-company", Name: FieldCompany, Label: ds.M(i18n.InvoiceCompany), Options: options(f.Companies)},
			f.Errors[FieldCompany]),
		field(ds.Field{ID: "contract-supplier", Name: FieldSupplier, Label: ds.M(i18n.ContractSupplier), Help: ds.M(i18n.ContractSupplierHint), Code: true,
			Required: true}, f.Picks.Supplier.Search(contractCompany)),
		field(ds.Field{ID: "contract-currency", Name: FieldCurrency, Label: ds.M(i18n.EntryCurrency), Help: ds.M(i18n.ContractCurrencyHint), Code: true,
			Required: true}, f.Picks.Currency.Choose(f.Values[FieldCurrency], false, "")),
	}, validity...)
	form := ds.Form{ID: "contract-form", Action: NewContractPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}}}
	send := i18n.ContractCreateButton
	if e := f.Edit; e != nil {
		// A draft's change: the validity, the target in the draft's
		// currency and the items, at the draft's version.
		validity[2].Unit = e.Currency
		fields, send = validity, i18n.ContractEditButton
		form.Action, form.Hidden = e.Action, sentHidden(e.ETag, f.Key)
	}
	actions := []templ.Component{ds.Button{Label: ds.M(send), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "contract-send-button"}}}
	if f.CanAdd {
		actions = append(actions, addLineButton("contract-add-button"))
	}
	if e := f.Edit; e != nil {
		actions = append(actions, ds.Button{Label: ds.M(i18n.ContractBack), Href: e.Back})
	}
	form.Sections = []ds.Section{{Title: ds.M(i18n.ContractHeaderTitle), Fields: fields}}
	form.Body = contractLines(f)
	if f.Picks.Units.searched() {
		form.Body = ds.Group(f.Picks.Units.SharedList(contractUnits), contractLines(f))
	}
	form.Actions = ds.Group(actions...)
	return form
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
		lines.Lines = append(lines.Lines, contractLine(f.Picks, l))
	}
	return lines
}

// contractLine is one item of the form. The price is typed as an amount,
// the unit picked from the column's list and the account searched among
// the company's.
func contractLine(p ContractPicks, l ContractLine) ds.EditLine {
	no := strconv.Itoa(l.No)
	line := ds.EditLine{Head: ds.M(i18n.ContractItemHeading, l.No)}
	for _, name := range ContractItemFields {
		cell := ds.EditCell{ID: "contract-item-" + no + "-" + name, Name: name, Value: l.Values[name], Numeric: contractNumeric(name),
			Code: name == FieldItemKey || name == FieldItemUnit || name == FieldItemAccount, Error: keyMsg(l.Errors[name]), Attrs: typed("")}
		switch name {
		case FieldItemAccount:
			cell.Pick = companySearch(p.Accounts, contractCompany, p.Company)
		case FieldItemKey:
			cell.Pick = companySearch(p.Keys, contractCompany, p.Company)
		case FieldItemUnit:
			cell.Pick = p.Units.Shared(contractUnits)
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
