package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The ids of the batch form's suggestions: the company's accounts by
// number and its cost centers by code.
const (
	costPlanAccounts = "costplan-accounts"
	costPlanCenters  = "costplan-centers"
)

// CostPlanBatchPage is the form that plans lines by batch (applyPlanBatch,
// SAP KP06): a version, a company's fiscal year, and lines of a cost
// center, a profit center or neither, an account, a period and an amount
// in the company's currency, costs positive and revenue negative. The
// batch replaces the version's plan of the year on every center it names.
// A person who may not plan gets the page saying so in place of the form.
func CostPlanBatchPage(s Shell, f CostPlanBatchForm) templ.Component {
	return Screen(s, costPlanBatchPage(f))
}

// costPlanBatchPage fills the page for the state the form is in, under
// the plan lines in the breadcrumb.
func costPlanBatchPage(f CostPlanBatchForm) templ.Component {
	header := ds.PageHeader{Title: ds.M(i18n.CostPlanBatchTitle), Sub: ds.M(i18n.CostPlanBatchLead),
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.CostPlanLinesTitle), Href: PlanLinesPath}, {Label: ds.M(i18n.CostPlanBatchTitle)}}}
	notice := orderEntryNotice(false, f.Refusal)
	switch {
	case f.Barred:
		return barredPage(header, i18n.CostPlanLinesBarredTitle, i18n.CostPlanLinesBarred)
	case f.NoCompany:
		return ds.DocumentPage{Header: header, Notice: notice, Body: ds.Empty{Icon: "building", Title: ds.M(i18n.CostPlanNoCompany),
			Body: ds.M(i18n.CostPlanNoCompanyHint)}}
	case f.Company == "":
		return ds.FormPage{Header: header, Notice: notice, Form: costPlanCompanyChoice(f)}
	}
	header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.FilterCompany), Value: ds.Data(f.CompanyName)},
		{Label: ds.M(i18n.CostPlanCurrency), Value: code(f.Currency)}}}
	return ds.FormPage{Header: header, Notice: notice, Form: costPlanBatchForm(f)}
}

// costPlanCompanyChoice asks for the company first: a plain GET form, so
// the chosen company is an address; the version chosen goes with it.
func costPlanCompanyChoice(f CostPlanBatchForm) ds.Form {
	var hidden []ds.Hidden
	for _, v := range f.Versions {
		if v.Selected {
			hidden = append(hidden, ds.Hidden{Name: FieldPlanVersion, Value: v.Value})
		}
	}
	return ds.Form{ID: "costplan-company", Action: NewPlanLinesPath, Get: true, Hidden: hidden,
		Sections: []ds.Section{{Help: ds.M(i18n.CostPlanChooseHelp), Fields: []ds.Field{{Kind: ds.SelectField, ID: "costplan-company-choice",
			Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true, Options: options(f.Companies)}}}},
		Actions: ds.Button{Label: ds.M(i18n.CostPlanChooseSubmit), Kind: ds.Primary, Submit: true}}
}

// costPlanBatchForm is the form itself: a real form posting the CSRF
// token, its own idempotency key, the company and the batch's key; the
// send is its first button, so it is the one Enter presses in a field,
// and the line's add a submit too, the form drawn again with one more.
func costPlanBatchForm(f CostPlanBatchForm) ds.Form {
	fields := saidFields(map[string]string{FieldYear: f.Year}, f.Errors, []ds.Field{
		{Kind: ds.SelectField, ID: "costplan-batch-version", Name: FieldPlanVersion, Label: ds.M(i18n.CostPlanVersion), Required: true,
			Options: options(f.Versions)},
		f.Picks.Period.year(ds.Field{ID: "costplan-batch-year", Name: FieldYear, Label: ds.M(i18n.CostPlanYear), Required: true, Code: true,
			Attrs: templ.Attributes{"inputmode": "numeric", "autocomplete": "off"}}, f.Year, ""),
	})
	actions := []templ.Component{ds.Button{Label: ds.M(i18n.CostPlanBatchButton), Kind: ds.Primary, Submit: true, Name: FieldOp, Value: "send",
		Attrs: templ.Attributes{"id": "costplan-batch-save"}}}
	if f.CanAdd {
		actions = append(actions, addLineButton("costplan-batch-add"))
	}
	actions = append(actions, ds.Button{Label: ds.M(i18n.CostPlanOtherCompany), Kind: ds.Subtle, Href: NewPlanLinesPath})
	form := ds.Form{ID: "costplan-batch-form", Action: NewPlanLinesPath, CSRF: f.CSRF,
		Hidden:   []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}, {Name: FieldCompany, Value: f.Company}, {Name: FieldCostPlanBatchKey, Value: f.BatchKey}},
		Sections: []ds.Section{{Help: ds.M(i18n.CostPlanBatchHelp, f.Currency), Fields: fields}},
		Body: ds.Group(allocSuggestions(costPlanAccounts, f.Accounts, f.Picks.Accounts), allocSuggestions(costPlanCenters, f.Centers, f.Picks.Centers),
			costPlanBatchLines(f)),
		Actions:  ds.Group(actions...)}
	form.Errors = costPlanErrors("costplan-batch-errors", fields, f.Errors)
	return form
}

// costPlanLineLabels are the labels of a line's columns, by its fields'
// names.
var costPlanLineLabels = map[string]i18n.Key{FieldCostPlanLineCost: i18n.CostPlanCostCenter, FieldCostPlanLineProfit: i18n.CostPlanProfitCenter,
	FieldCostPlanLineAccount: i18n.CostPlanAccount, FieldCostPlanLinePeriod: i18n.CostPlanPeriod, FieldCostPlanLineAmount: i18n.CostPlanAmount}

// costPlanBatchLines are the form's lines: a table of inputs, a line a
// row, each field with what is wrong with it, and its box to leave the
// line out.
func costPlanBatchLines(f CostPlanBatchForm) ds.EditLines {
	cols := []ds.Column{{Label: ds.M(i18n.CostPlanLineNo)}}
	for _, name := range CostPlanLineFields {
		cols = append(cols, ds.Column{Label: ds.M(costPlanLineLabels[name]), Numeric: name == FieldCostPlanLineAmount || name == FieldCostPlanLinePeriod})
	}
	lines := ds.EditLines{ID: "costplan-batch-lines", Title: ds.M(i18n.CostPlanLinesTitle), Help: ds.M(i18n.CostPlanLinesHint), Error: keyMsg(f.LinesError),
		Columns: append(cols, ds.Column{Label: ds.M(i18n.CostPlanLineRemove)})}
	for _, l := range f.Lines {
		lines.Lines = append(lines.Lines, costPlanBatchLine(l, f.Picks))
	}
	return lines
}

// costPlanBatchLine is one line of the form: the centers and the account
// searched in the company's pick lists and the period chosen from its
// periods' numbers (typed, the centers by code and the account by number
// with the company's suggested, by a person who may not read a list),
// and the amount typed in the person's locale.
func costPlanBatchLine(l CostPlanBatchLine, picks CostPlanPicks) ds.EditLine {
	no := strconv.Itoa(l.No)
	line := ds.EditLine{Head: ds.M(i18n.CostPlanLineHeading, l.No)}
	for _, name := range CostPlanLineFields {
		cell := ds.EditCell{ID: "costplan-line-" + no + "-" + name, Name: name, Value: l.Values[name], Attrs: typed(""),
			Numeric: name == FieldCostPlanLineAmount || name == FieldCostPlanLinePeriod, Code: name != FieldCostPlanLineAmount}
		if said, bad := l.Errors[name]; bad {
			cell.Error = formSaid(said)
		}
		switch name {
		case FieldCostPlanLineCost:
			cell.Attrs, cell.Pick = costPlanCell(costPlanCenters, picks.Centers, picks.Company)
		case FieldCostPlanLineProfit:
			cell.Attrs, cell.Pick = costPlanCell("", picks.Profits, picks.Company)
		case FieldCostPlanLineAccount:
			cell.Attrs, cell.Pick = costPlanCell(costPlanAccounts, picks.Accounts, picks.Company)
		case FieldCostPlanLinePeriod:
			if cell.Pick = picks.Period.Periods.Choose(l.Values[name], false, ""); cell.Pick == nil || cell.Pick.Unread {
				cell.Attrs["inputmode"] = "numeric"
			}
		case FieldCostPlanLineAmount:
			cell.Attrs["inputmode"] = "decimal"
		}
		line.Cells = append(line.Cells, cell)
	}
	line.Cells = append(line.Cells, ds.EditCell{ID: "costplan-line-" + no + "-remove", Name: FieldCostPlanLineRemove, Value: no, Check: true})
	return line
}

// costPlanCell is a line's code field: the search picker of the company's
// list for a person who reads it, else the typed field with the form's
// own suggestions (list) as before, which says so when the list is one
// the person may not read.
func costPlanCell(list string, l Lookup, company string) (templ.Attributes, *ds.Pick) {
	if l.searched() {
		return typed(""), searchIn(l, company)
	}
	return typed(list), l.Search("")
}
