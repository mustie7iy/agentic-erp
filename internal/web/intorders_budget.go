package web

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The budget's form (updateInternalOrderBudget; batch 121, lane
// intorders; ADR-0064 §3, T60h, T60m; SAP KO22): the overall amount, the
// availability control's warning and refusal limits, and the budgets of
// the fiscal years as lines. It is a merge patch: the amount is always
// sent; the limits when one is typed, removed (null) when both are left
// empty on a budget that has them; the years' lines when one is typed,
// removed (an empty list) when every line is left empty on a budget that
// has them. The API checks the rest (the warning below the refusal, the
// years within the overall budget, each year once).

// intOrderMaxLines is the most annual budgets' lines the form reads: the
// API's twenty years and the two the form adds.
const intOrderMaxLines = 22

// intOrderBudgetFresh are the budget's own values, in the person's
// locale: its amount, its limits and its years.
func intOrderBudgetFresh(loc i18n.Locale, b intOrderBase) intOrderSent {
	t := intOrderSent{values: map[string]string{}}
	if m, ok := b.budget.Budget.Get(); ok {
		t.values[ui.FieldIntOrderAmount] = loc.AmountInput(m.Amount)
	}
	if c, ok := b.budget.AvailabilityControl.Get(); ok {
		t.values[ui.FieldIntOrderWarn], t.values[ui.FieldIntOrderRefuse] = percentText(c.WarnPercent), percentText(c.RefusePercent)
	}
	for _, y := range b.budget.AnnualBudgets {
		t.lines = append(t.lines, ui.IntOrderYearLine{Year: strconv.FormatInt(int64(y.FiscalYear), 10), Amount: loc.AmountInput(y.Budget.Amount)})
	}
	return t
}

// intOrderSendBudget sets the budget.
func (s *Server) intOrderSendBudget(r *http.Request, b intOrderBase, t *intOrderSent, id uuid.UUID, ifMatch, key string) (any, error, bool) {
	body := gen.InternalOrderBudgetUpdate{Budget: gen.NewOptMoney(t.amount(r, b))}
	warn, refuse := t.percent(r, ui.FieldIntOrderWarn), t.percent(r, ui.FieldIntOrderRefuse)
	switch {
	case warn.Set || refuse.Set:
		body.AvailabilityControl = gen.NewOptNilInternalOrderBudgetUpdateAvailabilityControl(
			gen.InternalOrderBudgetUpdateAvailabilityControl{WarnPercent: warn, RefusePercent: refuse})
	case b.budget.AvailabilityControl.Set:
		body.AvailabilityControl = gen.OptNilInternalOrderBudgetUpdateAvailabilityControl{Set: true, Null: true}
	}
	body.AnnualBudgets = t.years(r, b)
	if body.AnnualBudgets == nil && len(b.budget.AnnualBudgets) > 0 {
		body.AnnualBudgets = []gen.InternalOrderAnnualBudgetValue{}
	}
	if len(t.errs) > 0 {
		return nil, nil, false
	}
	res, err := s.API.UpdateInternalOrderBudget(r.Context(), &body, gen.UpdateInternalOrderBudgetParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	return res, err, true
}

// percent is a limit of the availability control, a whole percent from
// 1 to 999, unset when empty.
func (t *intOrderSent) percent(r *http.Request, name string) gen.OptInt32 {
	n, wrong := numberIn(t.typed(r, name), 1, 999, i18n.IntOrderPercentInvalid)
	if wrong != "" {
		t.errs[name] = wrong
	}
	if n == 0 {
		return gen.OptInt32{}
	}
	return gen.NewOptInt32(n)
}

// years are the annual budgets' lines typed, nil when none is; a line
// with a year and no amount, or the other way round, or a value that is
// none, is said on it.
func (t *intOrderSent) years(r *http.Request, b intOrderBase) []gen.InternalOrderAnnualBudgetValue {
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	var out []gen.InternalOrderAnnualBudgetValue
	for i := 1; i <= intOrderMaxLines; i++ {
		l := ui.IntOrderYearLine{Year: r.PostForm.Get(ui.IntOrderLineField(ui.FieldIntOrderLineYear, i)),
			Amount: r.PostForm.Get(ui.IntOrderLineField(ui.FieldIntOrderLineSum, i))}
		if l.Year == "" && l.Amount == "" {
			continue
		}
		year, wrong := numberIn(l.Year, 1900, 2999, i18n.IntOrderYearInvalid)
		if l.Year == "" {
			wrong = i18n.IntOrderYearNeeded
		}
		l.YearError = wrong
		amount, bad := amountBound(loc, l.Amount, b.digits)
		switch {
		case l.Amount == "":
			l.AmountError = i18n.IntOrderAmountNeeded
		case bad != "":
			l.AmountError = i18n.IntOrderAmountInvalid
		}
		if l.YearError != "" || l.AmountError != "" {
			t.errs[ui.FieldIntOrderLineYear] = i18n.IntOrderYearsWrong
		}
		t.lines = append(t.lines, l)
		out = append(out, gen.InternalOrderAnnualBudgetValue{FiscalYear: year, Budget: gen.Money{Amount: amount.Value, Currency: b.currency}})
	}
	return out
}
