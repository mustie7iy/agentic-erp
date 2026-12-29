package web

import (
	"cmp"
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The material plan's form (lane mrp; ADR-0084 §4): a new plan's
// (createMaterialPlan) and a plan's change (updateMaterialPlan, a merge
// patch of the fields changed at the ETag the form was opened with),
// each with a fresh idempotency key. The plant is chosen from those
// listed, the material typed by its number and the account by its
// number, which become the API's ids before the call: the material
// found by its number, the account in the chart of the plant's company.
// Quantities are typed in the person's locale and sent as the API's
// decimal strings. What is wrong is said on its field before the API is
// called; which quantities a lot sizing procedure takes is the API's to
// say (mrp.invalid_lot_size).

// mrpQuantityFields are the plan's optional quantities, by their fields.
var mrpQuantityFields = []string{ui.FieldMrpFixedLot, ui.FieldMrpMaxStock, ui.FieldMrpMinLot, ui.FieldMrpMaxLot, ui.FieldMrpRounding}

// mrpFormNames are the form's fields, in the order they are read.
var mrpFormNames = append([]string{ui.FieldPlant, ui.FieldMaterial, ui.FieldMrpType, ui.FieldMrpReorder, ui.FieldMrpLotSize, ui.FieldMrpLotDate,
	ui.FieldMrpAccount, ui.FieldMrpLeadTime, ui.FieldMrpPushOut}, mrpQuantityFields...)

// mrpTyped is what the person typed in the plan form, by field, what is
// wrong with each, the ETag a change was opened at, and the API's
// refusal of it; unchanged, a change that changes nothing.
type mrpTyped struct {
	values    map[string]string
	errs      map[string]i18n.Key
	ifMatch   string
	refusal   *ui.Refusal
	unchanged bool
	company   string // the company of the new plan's plant, once read: its accounts are the form's pick list
}

// fail records what is wrong with a field.
func (t *mrpTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// readMrpForm reads the posted form, each field without the space around
// it.
func readMrpForm(r *http.Request) mrpTyped {
	t := mrpTyped{values: map[string]string{}, ifMatch: r.PostForm.Get(ui.FieldIfMatch)}
	for _, name := range mrpFormNames {
		t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	return t
}

// mrpChecked are the plan's values as the API takes them: its reorder
// point, its optional quantities by field ("" for none), its lead time
// and its push-out tolerance in days (nil for none).
type mrpChecked struct {
	reorder    string
	quantities map[string]string
	lead       *int32
	pushOut    *int32
}

// check checks the plan's own fields, read in the locale: a choice for
// each select, a reorder point and an account, quantities of zero or
// more, a lead time and a push-out tolerance of 1 to 999 days.
func (t *mrpTyped) check(loc i18n.Locale) mrpChecked {
	c := mrpChecked{quantities: map[string]string{}}
	for field, k := range map[string]i18n.Key{ui.FieldMrpType: i18n.MrpChoiceNeeded, ui.FieldMrpLotSize: i18n.MrpChoiceNeeded,
		ui.FieldMrpLotDate: i18n.MrpChoiceNeeded, ui.FieldMrpAccount: i18n.MrpAccountNeeded, ui.FieldMrpReorder: i18n.MrpQuantityNeeded} {
		if t.values[field] == "" {
			t.fail(field, k)
		}
	}
	quantity := func(field string) string {
		typed := t.values[field]
		q, ok := loc.Quantity(typed)
		if typed != "" && (!ok || strings.HasPrefix(q, "-")) {
			t.fail(field, i18n.MrpQuantityInvalid)
		}
		return q
	}
	c.reorder = quantity(ui.FieldMrpReorder)
	for _, field := range mrpQuantityFields {
		c.quantities[field] = quantity(field)
	}
	c.lead = t.days(ui.FieldMrpLeadTime, i18n.MrpLeadTimeInvalid)
	c.pushOut = t.days(ui.FieldMrpPushOut, i18n.MrpPushOutInvalid)
	return c
}

// mrpPlanBarred answers a person who may not plan with no form, and says
// so; it reports whether it did. Nothing but the person is read.
func (s *Server) mrpPlanBarred(w http.ResponseWriter, r *http.Request, p *person, m me, title i18n.Key) bool {
	if m.may(permMrpPlanWrite) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.MrpPlanFormPage(s.page(title, ui.MaterialPlansPath, p, m), ui.MrpPlanForm{Barred: true, Back: ui.MaterialPlansPath}))
	return true
}

// mrpPlanNew is the form of a new plan: planned by reorder point, lot for
// lot, at the plant the address names, if any.
func (s *Server) mrpPlanNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpPlanBarred(w, r, p, m, i18n.MrpPlanNewTitle) {
		return
	}
	t := mrpTyped{values: map[string]string{ui.FieldPlant: r.URL.Query().Get(ui.FieldPlant), ui.FieldMrpType: "reorder_point",
		ui.FieldMrpLotSize: "lot_for_lot", ui.FieldMrpLotDate: "first_requirement"}}
	s.showMrpPlanNew(w, r, p, m, http.StatusOK, t)
}

// showMrpPlanNew renders the new plan's form with status: the plants
// listed, the materials suggested.
func (s *Server) showMrpPlanNew(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t mrpTyped) {
	ctx := r.Context()
	plants := s.plantsOf(ctx, m)
	f := ui.MrpPlanForm{Action: ui.NewMaterialPlanPath, Back: ui.MaterialPlansPath, CSRF: p.CSRF, Key: uuid.NewString(), Values: t.values, Errors: t.errs,
		Plants: unitOptions(plants, t.values[ui.FieldPlant]), Refusal: t.refusal, MaterialList: s.lookupOf(m, ui.LookupMaterial),
		AccountList: s.lookupOf(m, ui.LookupAccount), Company: cmp.Or(t.company, mrpCompanyOf(plants, t.values[ui.FieldPlant]))}
	if !searches(f.MaterialList) {
		f.Materials = mrpMaterialOptions(s.materials(ctx, m))
	}
	s.render(w, r, status, ui.MrpPlanFormPage(s.page(i18n.MrpPlanNewTitle, ui.MaterialPlansPath, p, m), f))
}

// mrpCompanyOf is the company whose accounts a new plan's form offers
// before its plant was read with a send: the chosen plant's, else the
// one every plant offered belongs to; "" while the plants are several
// companies' and none is chosen, and the account's list then waits for
// the plant.
func mrpCompanyOf(plants []gen.OrgUnit, chosen string) string {
	companies := map[uuid.UUID]bool{}
	for _, u := range plants {
		if u.ID.String() == chosen {
			return u.LegalEntityID.String()
		}
		companies[u.LegalEntityID] = true
	}
	if len(companies) != 1 {
		return ""
	}
	return plants[0].LegalEntityID.String()
}

// mrpPlanCreate creates the plan (createMaterialPlan): done, the person
// goes to its page, which says so; refused by the checks or by the API,
// the form says why with what was typed.
func (s *Server) mrpPlanCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewMaterialPlanPath, i18n.MrpPlansTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.mrpPlanBarred(w, r, p, m, i18n.MrpPlanNewTitle) {
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	t := readMrpForm(r)
	c := t.check(loc)
	body := &gen.MaterialPlanCreate{MrpType: t.values[ui.FieldMrpType], ReorderPoint: c.reorder, LotSize: gen.NewOptString(t.values[ui.FieldMrpLotSize]),
		PeriodLotDate: gen.NewOptString(t.values[ui.FieldMrpLotDate])}
	body.PlantID, body.MaterialID, body.AccountID = s.mrpResolve(ctx, m, &t)
	if len(t.errs) > 0 {
		s.showMrpPlanNew(w, r, p, m, http.StatusUnprocessableEntity, t)
		return
	}
	for field, set := range map[string]*gen.OptString{ui.FieldMrpFixedLot: &body.FixedLotSize, ui.FieldMrpMaxStock: &body.MaximumStockLevel,
		ui.FieldMrpMinLot: &body.MinimumLotSize, ui.FieldMrpMaxLot: &body.MaximumLotSize, ui.FieldMrpRounding: &body.RoundingValue} {
		if v := c.quantities[field]; v != "" {
			*set = gen.NewOptString(v)
		}
	}
	if c.lead != nil {
		body.ReplenishmentLeadTimeDays = gen.NewOptInt32(*c.lead)
	}
	if c.pushOut != nil {
		body.PushOutToleranceDays = gen.NewOptInt32(*c.pushOut)
	}
	res, err := s.API.CreateMaterialPlan(ctx, body, gen.CreateMaterialPlanParams{IdempotencyKey: key})
	if got, ok := res.(*gen.MaterialPlanHeaders); ok {
		http.Redirect(w, r, mrpPlanPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createMaterialPlan", res, err); show {
		t.refusal = explainIn(i18n.MrpProblems, i18n.MrpPlanFormRefusedTitle, prob, m)
		mrpPushOutRefused(&t, prob)
		s.showMrpPlanNew(w, r, p, m, int(prob.Status), t)
	}
}

// mrpResolve turns the new plan's codes into the API's ids: the plant
// chosen, its company (getOrgUnit), the material by its number and the
// account by its number in that company's chart. What is not known is
// said on its field.
func (s *Server) mrpResolve(ctx context.Context, m me, t *mrpTyped) (plant, material, account uuid.UUID) {
	plant, err := uuid.Parse(t.values[ui.FieldPlant])
	if err != nil {
		t.fail(ui.FieldPlant, i18n.MrpPlantNeeded)
	}
	number := t.values[ui.FieldMaterial]
	if number == "" {
		t.fail(ui.FieldMaterial, i18n.MrpMaterialNeeded)
	} else {
		var why i18n.Key
		if material, why = s.mrpMaterial(ctx, m, nil, number, false); why != "" {
			t.fail(ui.FieldMaterial, why)
		}
	}
	if err != nil {
		return plant, material, account
	}
	res, gerr := s.API.GetOrgUnit(ctx, gen.GetOrgUnitParams{ID: plant})
	unit, ok := res.(*gen.GetOrgUnitOKHeaders)
	if !ok {
		why := i18n.MrpPlantNeeded
		if prob, _ := problemOf(res); prob.Status != http.StatusNotFound { // an answer that is no problem has no status
			why = s.lookupUnread(ctx, "getOrgUnit", res, gerr)
		}
		t.fail(ui.FieldPlant, why)
		return plant, material, account
	}
	t.company = unit.Response.LegalEntityID.String()
	return plant, material, s.mrpAccount(ctx, m, t, unit.Response.LegalEntityID, "", uuid.Nil)
}

// mrpAccount is the account typed, by its number in the company's chart:
// the plan's own (kept, its id known) when the number is its number;
// else what is wrong on the field.
func (s *Server) mrpAccount(ctx context.Context, m me, t *mrpTyped, company uuid.UUID, kept string, keptID uuid.UUID) uuid.UUID {
	number := t.values[ui.FieldMrpAccount]
	find, picks := s.pickedFinder(ctx, m, ui.LookupAccount, company)
	switch {
	case number == kept:
		return keptID
	case picks:
		id, _, why := find(number)
		if why != "" {
			t.fail(ui.FieldMrpAccount, why)
		}
		return id
	case !m.may(permReadAccounts):
		t.fail(ui.FieldMrpAccount, i18n.EntryLookupRefused)
		return uuid.Nil
	}
	if id, ok := s.chartOf(ctx, m, company).byNumber[number]; ok {
		return id
	}
	t.fail(ui.FieldMrpAccount, i18n.MrpAccountUnknown)
	return uuid.Nil
}
