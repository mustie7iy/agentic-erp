package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A material plan's change (updateMaterialPlan): the form shows the plan
// as it is, its quantities in the person's locale; sent, only the fields
// that differ from the plan are patched (a quantity, lead time or
// push-out tolerance left empty is removed, null), at the ETag the form
// was opened with. The
// plant and the material do not change. A form that changes nothing is
// said so on the form, and nothing is sent.

// mrpOptText is an optional quantity as a person of the locale types it,
// "" for none.
func mrpOptText(q gen.OptQuantity, loc i18n.Locale) string {
	if v, ok := q.Get(); ok {
		return loc.AmountInput(v.Value)
	}
	return ""
}

// mrpTypedOf is the change's form as the plan is at the version tag.
func mrpTypedOf(plan gen.MaterialPlan, tag string, loc i18n.Locale) mrpTyped {
	t := mrpTyped{ifMatch: tag, values: map[string]string{ui.FieldMrpType: plan.MrpType, ui.FieldMrpReorder: loc.AmountInput(plan.ReorderPoint.Value),
		ui.FieldMrpLotSize: plan.LotSize, ui.FieldMrpLotDate: plan.PeriodLotDate, ui.FieldMrpAccount: plan.AccountNumber,
		ui.FieldMrpFixedLot: mrpOptText(plan.FixedLotSize, loc), ui.FieldMrpMaxStock: mrpOptText(plan.MaximumStockLevel, loc),
		ui.FieldMrpMinLot: mrpOptText(plan.MinimumLotSize, loc), ui.FieldMrpMaxLot: mrpOptText(plan.MaximumLotSize, loc),
		ui.FieldMrpRounding: mrpOptText(plan.RoundingValue, loc), ui.FieldMrpLeadTime: mrpDaysText(plan.ReplenishmentLeadTimeDays),
		ui.FieldMrpPushOut: mrpDaysText(plan.PushOutToleranceDays)}}
	return t
}

// mrpPlanEdit is the form of a plan's change, as the plan is.
func (s *Server) mrpPlanEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpPlanBarred(w, r, p, m, i18n.MrpPlanEditTitle) {
		return
	}
	plan, tag, ok := s.readMrpPlan(w, r, p, m, id)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	s.showMrpPlanEdit(w, r, p, m, plan, http.StatusOK, mrpTypedOf(plan, tag, loc))
}

// showMrpPlanEdit renders the change's form with status, the accounts
// suggested those of the plan's company.
func (s *Server) showMrpPlanEdit(w http.ResponseWriter, r *http.Request, p *person, m me, plan gen.MaterialPlan, status int, t mrpTyped) {
	f := ui.MrpPlanForm{Edit: true, Action: ui.MaterialPlanEditPath(plan.ID.String()), Back: mrpPlanPath(plan.ID), CSRF: p.CSRF, Key: uuid.NewString(),
		ETag: t.ifMatch, Material: plan.MaterialNumber, Plant: plan.PlantCode + " " + plan.PlantName, Values: t.values, Errors: t.errs,
		Refusal: t.refusal, Unchanged: t.unchanged, AccountList: s.lookupOf(m, ui.LookupAccount), Company: plan.LegalEntityID.String()}
	if !searches(f.AccountList) && m.may(permReadAccounts) {
		f.Accounts = s.chartOf(r.Context(), m, plan.LegalEntityID).options()
	}
	s.render(w, r, status, ui.MrpPlanFormPage(s.page(i18n.MrpPlanEditTitle, ui.MaterialPlansPath, p, m), f))
}

// mrpPlanSave sends the plan's change (updateMaterialPlan): done, the
// person goes to its page, which says so; refused by the checks or by
// the API (a change meanwhile, quantities the procedure does not take),
// the form says why as typed, at the version it was opened with.
func (s *Server) mrpPlanSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	_, key, ok := s.formFields(w, r, mrpPlanPath(id), i18n.MrpPlansTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpPlanBarred(w, r, p, m, i18n.MrpPlanEditTitle) {
		return
	}
	plan, _, ok := s.readMrpPlan(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t := readMrpForm(r)
	c := t.check(loc)
	account := s.mrpAccount(ctx, m, &t, plan.LegalEntityID, plan.AccountNumber, plan.AccountID)
	if len(t.errs) > 0 {
		s.showMrpPlanEdit(w, r, p, m, plan, http.StatusUnprocessableEntity, t)
		return
	}
	patch, changed := mrpPatch(plan, t, c, account)
	if !changed {
		t.unchanged = true
		s.showMrpPlanEdit(w, r, p, m, plan, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.UpdateMaterialPlan(ctx, patch, gen.UpdateMaterialPlanParams{ID: id, IfMatch: t.ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.GetMaterialPlanOKHeaders); ok {
		http.Redirect(w, r, mrpPlanPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateMaterialPlan", res, err); show {
		t.refusal = explainIn(i18n.MrpProblems, i18n.MrpPlanFormRefusedTitle, prob, m)
		mrpPushOutRefused(&t, prob)
		s.showMrpPlanEdit(w, r, p, m, plan, int(prob.Status), t)
	}
}

// mrpPatch is the change as a merge patch of the fields that differ from
// the plan, and whether there is any.
func mrpPatch(plan gen.MaterialPlan, t mrpTyped, c mrpChecked, account uuid.UUID) (*gen.MaterialPlanUpdate, bool) {
	patch, changed := &gen.MaterialPlanUpdate{}, false
	text := func(now, typed string, set *gen.OptString) {
		if typed != now {
			*set, changed = gen.NewOptString(typed), true
		}
	}
	text(plan.MrpType, t.values[ui.FieldMrpType], &patch.MrpType)
	text(plan.ReorderPoint.Value, c.reorder, &patch.ReorderPoint)
	text(plan.LotSize, t.values[ui.FieldMrpLotSize], &patch.LotSize)
	text(plan.PeriodLotDate, t.values[ui.FieldMrpLotDate], &patch.PeriodLotDate)
	if account != plan.AccountID {
		patch.AccountID, changed = gen.NewOptUUID(account), true
	}
	for field, q := range map[string]struct {
		now gen.OptQuantity
		set *gen.OptNilString
	}{ui.FieldMrpFixedLot: {plan.FixedLotSize, &patch.FixedLotSize}, ui.FieldMrpMaxStock: {plan.MaximumStockLevel, &patch.MaximumStockLevel},
		ui.FieldMrpMinLot: {plan.MinimumLotSize, &patch.MinimumLotSize}, ui.FieldMrpMaxLot: {plan.MaximumLotSize, &patch.MaximumLotSize},
		ui.FieldMrpRounding: {plan.RoundingValue, &patch.RoundingValue}} {
		now, typed := q.now.Value.Value, c.quantities[field] // an absent quantity's value is ""
		switch typed {
		case now:
		case "":
			*q.set, changed = gen.OptNilString{Set: true, Null: true}, true
		default:
			*q.set, changed = gen.NewOptNilString(typed), true
		}
	}
	if days, is := mrpDaysPatch(plan.ReplenishmentLeadTimeDays, c.lead); is {
		patch.ReplenishmentLeadTimeDays, changed = days, true
	}
	if days, is := mrpDaysPatch(plan.PushOutToleranceDays, c.pushOut); is {
		patch.PushOutToleranceDays, changed = days, true
	}
	return patch, changed
}
