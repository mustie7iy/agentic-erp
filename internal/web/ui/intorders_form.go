package ui

import (
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The forms of the internal orders (ADR-0064; ADR-0085's form template):
// a new order, and an order's budget, a supplement or return of it, a
// transfer of some of it to another order, and its settlement rule. Each
// is a real form posting the CSRF token and its own idempotency key; an
// order's forms post the ETag they were opened at as If-Match, so a
// change made meanwhile is refused (412) rather than overwritten unseen.
// Amounts are typed in the person's locale in the order's company's
// currency and sent as the API's decimal strings: the forms compute
// nothing, and every rule is the API's.

// NewIntOrder is the form of a new internal order.
func NewIntOrder(s Shell, f IntOrderNew) templ.Component {
	return Screen(s, newIntOrderPage(f))
}

// newIntOrderPage fills the page: no form for a person who may not
// create orders.
func newIntOrderPage(f IntOrderNew) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.IntOrderTitle), Href: InternalOrdersPath}, {Label: ds.M(i18n.IntOrderNew)}},
		Title:      ds.M(i18n.IntOrderNew), Sub: ds.M(i18n.IntOrderNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.IntOrderBarredTitle, i18n.IntOrderBarred)
	}
	fields := []ds.Field{{Kind: ds.SelectField, ID: "intorder-new-company", Name: FieldCompany, Label: ds.M(i18n.FilterCompany), Required: true,
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.IntOrderCompanyChoose)}}, options(f.Companies)...)},
		{ID: "intorder-new-name", Name: FieldIntOrderName, Label: ds.M(i18n.IntOrderName), Required: true, Wide: true,
			Attrs: templ.Attributes{"maxlength": "100"}},
		searchedIn(ds.Field{ID: "intorder-new-center", Name: FieldIntOrderCenter, Label: ds.M(i18n.IntOrderCenter), Help: ds.M(i18n.IntOrderCenterHint),
			Required: true, Code: true, Attrs: templ.Attributes{"translate": "no"}}, f.Picks.Centers, "#intorder-new-company", ""),
		listedField(ds.Field{ID: "intorder-new-type", Name: FieldIntOrderType, Label: ds.M(i18n.IntOrderType), Help: ds.M(i18n.IntOrderTypeHint),
			Optional: true, Code: true, Attrs: templ.Attributes{"translate": "no"}},
			f.Picks.Types.Choose(f.Values[FieldIntOrderType], true, "#intorder-new-company")),
		{ID: "intorder-new-code", Name: FieldIntOrderCode, Label: ds.M(i18n.IntOrderCode), Help: ds.M(i18n.IntOrderCodeHint), Optional: true,
			Code: true, Attrs: templ.Attributes{"translate": "no"}}}
	form := ds.Form{ID: "intorder-new", Action: NewInternalOrderPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.IntOrderCreate), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.IntOrderBack), Href: InternalOrdersPath})}
	fields, form.Errors = intOrderTyped(fields, f.Values, f.Errors)
	form.Sections = []ds.Section{{Title: ds.M(i18n.IntOrderWhat), Fields: fields}}
	return ds.FormPage{Header: header, Notice: intOrderRefusal(f.Refusal), Form: form}
}

// intOrderTyped are the fields holding what was typed, each with what is
// wrong with it, and the summary of what is wrong linking to each (nil
// when nothing is).
func intOrderTyped(fields []ds.Field, values map[string]string, errs map[string]i18n.Key) ([]ds.Field, *ds.Message) {
	var wrong []ds.Link
	for i := range fields {
		fd := &fields[i]
		if fd.Kind != ds.SelectField { // a pick list's drop-down holds its value already, and takes it as well
			fd.Value = values[fd.Name]
		}
		*fd = msgError(*fd, errs[fd.Name])
		if errs[fd.Name] != "" {
			wrong = append(wrong, ds.Link{Label: fd.Label, Href: "#" + fd.ID})
		}
	}
	if len(wrong) == 0 {
		return fields, nil
	}
	return fields, &ds.Message{ID: "intorder-errors", Title: ds.M(i18n.IntOrderFormErrors), Items: wrong}
}

// intOrderRefusal is the API's refusal as the page's notice, none without
// one.
func intOrderRefusal(r *Refusal) templ.Component {
	if r == nil {
		return nil
	}
	return RefusalMessage(*r)
}

// intOrderFormSpec is what tells one of an order's forms from another:
// its title and lead, its fields and what it asks for besides, its
// button, and what a person without its permission is told.
type intOrderFormSpec struct {
	title, lead, submit, barred i18n.Key
	fields                      []ds.Field
	body                        templ.Component
}

// intOrderFormPage is one of an order's forms on the form template, under
// the order's breadcrumb: no form for a person who may not use it.
func intOrderFormPage(f IntOrderForm, spec intOrderFormSpec) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.IntOrderTitle), Href: InternalOrdersPath}, {Label: ds.Raw(f.Code), Href: f.Order},
			{Label: ds.M(spec.title)}},
		Title: ds.M(spec.title), Code: f.Code, Sub: ds.M(spec.lead),
	}
	if f.Name != "" {
		header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.IntOrderName), Value: ds.Data(f.Name)}}}
	}
	if f.Barred {
		return barredPage(header, i18n.IntOrderBarredFormTitle, spec.barred)
	}
	form := ds.Form{ID: "intorder-form", Action: f.Action, CSRF: f.CSRF, Hidden: sentHidden(f.ETag, f.Key), Body: spec.body,
		Actions: ds.Group(ds.Button{Label: ds.M(spec.submit), Kind: ds.Primary, Submit: true}, ds.Button{Label: ds.M(i18n.IntOrderBackTo), Href: f.Order})}
	var fields []ds.Field
	fields, form.Errors = intOrderTyped(spec.fields, f.Values, f.Errors)
	if f.Errors[FieldIntOrderLineYear] != "" { // the annual budgets' lines, below the fields
		if form.Errors == nil {
			form.Errors = &ds.Message{ID: "intorder-errors", Title: ds.M(i18n.IntOrderFormErrors)}
		}
		form.Errors.Items = append(form.Errors.Items, ds.Link{Label: ds.M(i18n.IntOrderYearsTitle), Href: "#intorder-years"})
	}
	form.Sections = []ds.Section{{Fields: fields}}
	return ds.FormPage{Header: header, Notice: intOrderRefusal(f.Refusal), Form: form}
}

// intOrderAmount is the form's amount field, in the order's currency.
func intOrderAmount(f IntOrderForm, label, help i18n.Key) ds.Field {
	return ds.Field{Kind: ds.AmountField, ID: "intorder-amount", Name: FieldIntOrderAmount, Label: ds.M(label), Help: ds.M(help), Unit: f.Currency,
		Required: true}
}

// intOrderYearField is the fiscal year a change of a year's budget is
// in, one of the order's company's; its hint says what a year means
// here, and stays.
func intOrderYearField(f IntOrderForm, help i18n.Key) ds.Field {
	return listedField(ds.Field{ID: "intorder-budget-year", Name: FieldIntOrderYear, Label: ds.M(i18n.IntOrderYear), Help: ds.M(help), Optional: true,
		Code: true, Attrs: templ.Attributes{"inputmode": "numeric"}}, f.Picks.Years.Choose(f.Values[FieldIntOrderYear], true, ""))
}

// intOrderTextField is a change's text.
func intOrderTextField() ds.Field {
	return ds.Field{Kind: ds.TextAreaField, ID: "intorder-text", Name: FieldIntOrderText, Label: ds.M(i18n.IntOrderText), Optional: true, Wide: true,
		Attrs: templ.Attributes{"maxlength": "200"}}
}

// IntOrderSetBudget is the form that sets the order's budget
// (updateInternalOrderBudget): the overall amount, the availability
// control's limits, and the budgets of the fiscal years.
func IntOrderSetBudget(s Shell, f IntOrderForm) templ.Component {
	percent := func(id, name string, label, help i18n.Key) ds.Field {
		return ds.Field{ID: id, Name: name, Label: ds.M(label), Help: ds.M(help), Optional: true, Unit: "%", Attrs: templ.Attributes{"inputmode": "numeric"}}
	}
	return Screen(s, intOrderFormPage(f, intOrderFormSpec{title: i18n.IntOrderSetBudget, lead: i18n.IntOrderSetBudgetLead, submit: i18n.IntOrderSetBudgetButton,
		barred: i18n.IntOrderBarredBudget, body: intOrderYearLines(f),
		fields: []ds.Field{intOrderAmount(f, i18n.IntOrderBudgetAmount, i18n.IntOrderBudgetHint),
			percent("intorder-warn", FieldIntOrderWarn, i18n.IntOrderWarn, i18n.IntOrderWarnHint),
			percent("intorder-refuse", FieldIntOrderRefuse, i18n.IntOrderRefuse, i18n.IntOrderRefuseHint)}}))
}

// intOrderYearLines are the budgets of the fiscal years as lines of a
// year and an amount; a line left empty is no year's.
func intOrderYearLines(f IntOrderForm) ds.EditLines {
	lines := ds.EditLines{ID: "intorder-years", Title: ds.M(i18n.IntOrderYearsTitle), Help: ds.M(i18n.IntOrderYearsHint),
		Columns: []ds.Column{{Label: ds.M(i18n.IntOrderYear)}, {Label: ds.M(i18n.IntOrderBudgetAmount), Numeric: true}}}
	if k := f.Errors[FieldIntOrderLineYear]; k != "" {
		lines.Error = ds.M(k)
	}
	for i, l := range f.Lines {
		n := strconv.Itoa(i + 1)
		year := ds.EditCell{ID: "intorder-year-" + n, Name: IntOrderLineField(FieldIntOrderLineYear, i+1), Value: l.Year, Error: keyMsg(l.YearError),
			Code: true, Pick: f.Picks.Years.Choose(l.Year, true, "")}
		if year.Pick == nil || year.Pick.Unread {
			year.Attrs = templ.Attributes{"inputmode": "numeric"}
		}
		lines.Lines = append(lines.Lines, ds.EditLine{Head: ds.M(i18n.IntOrderYearLine, n), Cells: []ds.EditCell{year,
			{ID: "intorder-sum-" + n, Name: IntOrderLineField(FieldIntOrderLineSum, i+1), Value: l.Amount, Error: keyMsg(l.AmountError), Numeric: true,
				Attrs: templ.Attributes{"inputmode": "decimal"}}}})
	}
	return lines
}

// IntOrderChangeBudget is the form that supplements the order's budget
// or returns some of it (createInternalOrderBudgetChange), overall or in
// one fiscal year.
func IntOrderChangeBudget(s Shell, f IntOrderForm) templ.Component {
	kind := f.Values[FieldIntOrderKind]
	return Screen(s, intOrderFormPage(f, intOrderFormSpec{title: i18n.IntOrderChangeBudget, lead: i18n.IntOrderChangeBudgetLead,
		submit: i18n.IntOrderChangeBudgetButton, barred: i18n.IntOrderBarredBudget,
		fields: []ds.Field{{Kind: ds.SelectField, ID: "intorder-kind", Name: FieldIntOrderKind, Label: ds.M(i18n.IntOrderKind), Required: true,
			Options: []ds.Option{{Value: IntOrderSupplement, Label: ds.M(i18n.IntOrderKindSupplement), Selected: kind != IntOrderReturn},
				{Value: IntOrderReturn, Label: ds.M(i18n.IntOrderKindReturn), Selected: kind == IntOrderReturn}}},
			intOrderAmount(f, i18n.IntOrderChange, i18n.IntOrderChangeHint), intOrderYearField(f, i18n.IntOrderChangeYearHint), intOrderTextField()}}))
}

// IntOrderTransferBudget is the form that transfers some of the order's
// budget to another order of its company
// (createInternalOrderBudgetTransfer), named by its code.
func IntOrderTransferBudget(s Shell, f IntOrderForm) templ.Component {
	return Screen(s, intOrderFormPage(f, intOrderFormSpec{title: i18n.IntOrderTransferBudget, lead: i18n.IntOrderTransferLead,
		submit: i18n.IntOrderTransferButton, barred: i18n.IntOrderBarredBudget,
		fields: []ds.Field{soughtIn(ds.Field{ID: "intorder-target", Name: FieldIntOrderTarget, Label: ds.M(i18n.IntOrderTarget),
			Help: ds.M(i18n.IntOrderTargetHint), Required: true, Code: true, Attrs: templ.Attributes{"translate": "no"}}, f.Picks.Orders, f.Picks.Company),
			intOrderAmount(f, i18n.IntOrderChange, i18n.IntOrderTransferHint), intOrderYearField(f, i18n.IntOrderTransferYearHint), intOrderTextField()}}))
}

// IntOrderSetRule is the form that sets the order's settlement rule
// (updateInternalOrderSettlementRule): its one receiver, a cost center
// of the order's company typed by its code, which takes the whole of
// what the order is settled for.
func IntOrderSetRule(s Shell, f IntOrderForm) templ.Component {
	return Screen(s, intOrderFormPage(f, intOrderFormSpec{title: i18n.IntOrderSetRule, lead: i18n.IntOrderSetRuleLead, submit: i18n.IntOrderSetRuleButton,
		barred: i18n.IntOrderBarredRule,
		fields: []ds.Field{searchedIn(ds.Field{ID: "intorder-receiver", Name: FieldIntOrderCenter, Label: ds.M(i18n.IntOrderReceiver),
			Help: ds.M(i18n.IntOrderReceiverHint), Required: true, Code: true, Attrs: templ.Attributes{"translate": "no"}}, f.Picks.Centers, "",
			f.Picks.Company)}}))
}
