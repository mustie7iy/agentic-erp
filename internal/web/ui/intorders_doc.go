package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// IntOrder is one internal order on the document template: its release
// or close first for a person who may take them, its facts, its budget
// against its actual costs with the forms that change it, its settlement
// rule with the way to settle it, its actual costs by account and period
// in a fiscal year, and its budget's changes.
func IntOrder(s Shell, op IntOrderPage) templ.Component {
	return Screen(s, intOrderDocument(op))
}

// intOrderDocument fills the document.
func intOrderDocument(op IntOrderPage) ds.DocumentPage {
	var body []templ.Component
	var decisions []ds.ActionForm
	if op.Release != nil {
		decisions = append(decisions, intOrderReleaseForm(*op.Release))
	}
	if op.Close != nil {
		decisions = append(decisions, intOrderCloseForm(*op.Close))
	}
	body = append(body, ds.Decisions{Label: ds.M(i18n.IntOrderDecisions), Forms: decisions},
		ds.Card{Title: ds.M(i18n.IntOrderFactsTitle), Body: ds.Facts{Rows: true, Items: intOrderFacts(op)}},
		ds.Card{Title: ds.M(i18n.IntOrderBudgetTitle), Body: intOrderBudget(op)},
		ds.Card{Title: ds.M(i18n.IntOrderRuleTitle), Body: intOrderRule(op)},
		ds.Card{Title: ds.M(i18n.IntOrderActualTitle), Body: intOrderActual(op)},
		ds.Card{Title: ds.M(i18n.IntOrderChangesTitle), Body: intOrderChanges(op)})
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.IntOrderTitle), Href: InternalOrdersPath}, {Label: ds.Raw(op.Code)}},
			Title:      ds.M(i18n.IntOrderDocTitle), Code: op.Code, Status: intOrderStatus(op.Status, op.State),
			Facts: ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.IntOrderName), Value: ds.Data(op.Name)}}},
		},
		Notice: journalNotice("intorder-done", op.Done, op.Refusal),
		Body:   ds.Group(body...),
	}
}

// intOrderFacts are the order's facts: its responsible cost center
// (linked to its page for a person who may open it), its type (if it has
// one) and when it was created.
func intOrderFacts(op IntOrderPage) []ds.Fact {
	return []ds.Fact{{Label: ds.M(i18n.IntOrderCenter), Value: codeLink(op.Center, op.CenterPath)},
		{Label: ds.M(i18n.IntOrderType), Value: codeOrNone(op.Type)}, {Label: ds.M(i18n.IntOrderCreated), Value: ds.Date(op.Created.UTC())}}
}

// intOrderReleaseForm releases the order for posting: a button, its
// consequence said.
func intOrderReleaseForm(a IntOrderAction) ds.ActionForm {
	return ds.ActionForm{ID: "intorder-release", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.IntOrderReleaseHint),
		Submit: ds.Button{Label: ds.M(i18n.IntOrderReleaseButton), Kind: ds.Primary}}
}

// intOrderCloseForm closes the order for good: the dangerous kind, what
// follows said before the button.
func intOrderCloseForm(a IntOrderAction) ds.ActionForm {
	return ds.ActionForm{ID: "intorder-close", Action: a.Action, CSRF: a.CSRF, Hidden: sentHidden(a.ETag, a.Key), Help: ds.M(i18n.IntOrderCloseHint),
		Submit: ds.Button{Label: ds.M(i18n.IntOrderCloseButton), Kind: ds.DangerKind, Attrs: templ.Attributes{"id": "intorder-close-button"}}}
}

// intOrderLinks are the links that have a path, as a card's list.
func intOrderLinks(links ...journalLink) templ.Component {
	return ds.Group(journalLinks(links...)...)
}

// intOrderBudget is the budget's card: the figures, its annual budgets,
// and the forms that change it; the API's refusal in their place.
func intOrderBudget(op IntOrderPage) templ.Component {
	links := intOrderLinks(journalLink{op.SetBudget, i18n.IntOrderSetBudget}, journalLink{op.ChangeBudget, i18n.IntOrderChangeBudget},
		journalLink{op.Transfer, i18n.IntOrderTransferBudget})
	switch {
	case op.BudgetError != nil:
		return RefusalMessage(*op.BudgetError)
	case op.Budget == nil:
		return none
	case op.Budget.Budget == nil:
		return ds.Group(ds.Note{Body: ds.M(i18n.IntOrderBudgetNone), Muted: true}, ds.Facts{Rows: true,
			Items: []ds.Fact{{Label: ds.M(i18n.IntOrderActual), Value: money(op.Budget.Actual)}}}, links)
	}
	b := *op.Budget
	parts := []templ.Component{ds.Facts{Rows: true, Items: intOrderFigures(b)}}
	if len(b.Years) > 0 {
		parts = append(parts, intOrderYears(b.Years))
	}
	return ds.Group(append(parts, links)...)
}

// intOrderFigures are the budget's figures as the API gave them.
func intOrderFigures(b IntOrderFigures) []ds.Fact {
	facts := []ds.Fact{{Label: ds.M(i18n.IntOrderBudgetAmount), Value: optionalMoney(b.Budget)},
		{Label: ds.M(i18n.IntOrderOriginal), Value: optionalMoney(b.Original)}, {Label: ds.M(i18n.IntOrderSupplements), Value: optionalMoney(b.Supplements)},
		{Label: ds.M(i18n.IntOrderReturns), Value: optionalMoney(b.Returns)}, {Label: ds.M(i18n.IntOrderTransfersIn), Value: optionalMoney(b.TransfersIn)},
		{Label: ds.M(i18n.IntOrderTransfersOut), Value: optionalMoney(b.TransfersOut)}, {Label: ds.M(i18n.IntOrderActual), Value: money(b.Actual)},
		{Label: ds.M(i18n.IntOrderRemaining), Value: intOrderRemaining(b.Remaining, b.Exceeded)}}
	if b.Consumed != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.IntOrderConsumed), Value: ds.M(i18n.IntOrderPercent, b.Consumed)})
	}
	if b.Warn != "" || b.Refuse != "" {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.IntOrderControl), Value: ds.M(i18n.IntOrderControlLimits, intOrderLimit(b.Warn), intOrderLimit(b.Refuse))})
	}
	if b.Availability != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.IntOrderAvailability), Value: intOrderAvailability(*b.Availability, b.State)})
	}
	return facts
}

// intOrderLimit is a limit of the availability control, or the dash.
func intOrderLimit(percent string) string {
	if percent == "" {
		return "–"
	}
	return percent
}

// intOrderRemaining is what remains of a budget, marked when the actual
// exceeds it.
func intOrderRemaining(m *Money, exceeded bool) templ.Component {
	if !exceeded {
		return optionalMoney(m)
	}
	return ds.Group(optionalMoney(m), ds.Value(" "), ds.Tag{Label: ds.M(i18n.IntOrderExceeded), Tone: ds.Danger, Small: true})
}

// intOrderAvailability is where the actual stands against the
// availability control, toned by the API's value.
func intOrderAvailability(l Label, state string) ds.Tag {
	tone := map[string]string{"within": ds.Success, "above_warning": ds.Warning, "above_refusal": ds.Danger}[state]
	if tone == "" {
		tone = ds.Neutral
	}
	return labelTag(l, tone)
}

// intOrderYears are the budget's annual budgets.
func intOrderYears(years []IntOrderYear) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.IntOrderYearsTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.IntOrderYear, i18n.IntOrderBudgetAmount, i18n.IntOrderActual, i18n.IntOrderRemaining, i18n.IntOrderConsumed,
			i18n.IntOrderAvailability}, i18n.IntOrderBudgetAmount, i18n.IntOrderActual, i18n.IntOrderRemaining, i18n.IntOrderConsumed)}
	for _, y := range years {
		consumed, availability := templ.Component(none), templ.Component(none)
		if y.Consumed != "" {
			consumed = ds.M(i18n.IntOrderPercent, y.Consumed)
		}
		if y.Availability != nil {
			availability = intOrderAvailability(*y.Availability, y.State)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(y.Year), money(y.Budget), money(y.Actual),
			intOrderRemaining(&y.Remaining, y.Exceeded), consumed, availability}})
	}
	return t
}

// intOrderRule is the settlement rule's card: its receiver, or that it
// has none; the way to change it, to settle the order and to its
// settlements.
func intOrderRule(op IntOrderPage) templ.Component {
	links := intOrderLinks(journalLink{op.SetRule, i18n.IntOrderSetRule}, journalLink{op.Settle, i18n.IntOrderSettle},
		journalLink{op.Settlements, i18n.IntOrderSettlements})
	switch {
	case op.RuleError != nil:
		return ds.Group(RefusalMessage(*op.RuleError), links)
	case op.Receiver == "":
		return ds.Group(ds.Note{Body: ds.M(i18n.IntOrderRuleNone), Muted: true}, links)
	}
	return ds.Group(ds.Facts{Rows: true, Items: []ds.Fact{{Label: ds.M(i18n.IntOrderReceiver), Value: codeLink(op.Receiver, op.ReceiverPath)}}}, links)
}

// intOrderActual is the actual costs' card: the fiscal year to show (a
// plain GET form), and its costs by account and period with the year's
// totals; the API's refusal in their place.
func intOrderActual(op IntOrderPage) templ.Component {
	year := msgError(picked(ds.Field{ID: "intorder-year", Name: FieldYear, Label: ds.M(i18n.IntOrderYear), Value: op.Year, Code: true,
		Attrs: templ.Attributes{"inputmode": "numeric"}}, op.Years.Choose(op.Year, false, "")), op.YearError)
	form := ds.Form{ID: "intorder-year-form", Action: op.Path, Get: true, Sections: []ds.Section{{Fields: []ds.Field{year}}},
		Actions: ds.Button{Label: ds.M(i18n.IntOrderYearShow), Submit: true}}
	switch {
	case op.BalancesError != nil:
		return ds.Group(form, RefusalMessage(*op.BalancesError))
	case op.YearError != "":
		return form
	}
	t := ds.Table{Caption: ds.M(i18n.IntOrderActualTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.IntOrderAccount, i18n.IntOrderAccountName, i18n.IntOrderPeriod, i18n.IntOrderDebit, i18n.IntOrderCredit,
			i18n.IntOrderBalance}, i18n.IntOrderPeriod, i18n.IntOrderDebit, i18n.IntOrderCredit, i18n.IntOrderBalance),
		Empty:      ds.Empty{Icon: "money-calculator", Title: ds.M(i18n.IntOrderActualNone)},
		Pagination: ds.Pagination{Next: op.BalancesMore},
	}
	for _, b := range op.Balances {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(b.Account), ds.Data(b.Name), number(b.Period), money(b.Debit), money(b.Credit),
			money(b.Balance)}})
	}
	if len(op.Totals) == 3 && len(op.Balances) > 0 {
		t.Foot = []templ.Component{ds.M(i18n.IntOrderTotal), none, none, money(op.Totals[0]), money(op.Totals[1]), money(op.Totals[2])}
	}
	return ds.Group(form, t)
}

// intOrderChanges are the budget's changes, the latest first; the API's
// refusal in their place.
func intOrderChanges(op IntOrderPage) templ.Component {
	if op.ChangesError != nil {
		return RefusalMessage(*op.ChangesError)
	}
	t := ds.Table{Caption: ds.M(i18n.IntOrderChangesTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.IntOrderVersion, i18n.IntOrderKind, i18n.IntOrderYear, i18n.IntOrderChange, i18n.IntOrderBefore,
			i18n.IntOrderAfter, i18n.IntOrderCounterpart, i18n.IntOrderText, i18n.IntOrderAt},
			i18n.IntOrderVersion, i18n.IntOrderChange, i18n.IntOrderBefore, i18n.IntOrderAfter),
		Empty:      ds.Empty{Icon: "history", Title: ds.M(i18n.IntOrderChangesNone)},
		Pagination: ds.Pagination{Next: op.ChangesMore},
	}
	for _, c := range op.Changes {
		year, counterpart := templ.Component(none), templ.Component(none)
		if c.Year != 0 {
			year = number(c.Year)
		}
		if c.Counterpart != "" {
			counterpart = codeLink(c.Counterpart, c.CounterpartPath)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{number(c.Version), labelMsg(c.Kind), year, money(c.Change), optionalMoney(c.Before),
			money(c.Budget), counterpart, ds.Data(c.Text), ds.DateTime(c.At)}})
	}
	return t
}
