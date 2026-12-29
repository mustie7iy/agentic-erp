package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The copy of a version's plan (copyPlanCategory, ADR-0050 §8 As built
// T93a, SAP KP97): the current lines of a company's year go into another
// version as a new batch, each amount scaled by the percentage and
// rounded by the API; the version copied is not changed. A target that
// already has a plan of the company and year is refused
// (controlling.plan_copy_target_planned) until the person asks to replace
// it all, on a page of its own with the dangerous button: the copy is
// then sent again as typed, with replace. The form sends the copied
// version's ETag as If-Match and its own idempotency key; a repeat with
// the same key answers the same batch.

// costPlanPercentage is a percentage as the API takes one: up to four
// digits and four decimals.
var costPlanPercentage = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4})?$`)

// costPlanCopyFields are the copy's fields by the API's names (a
// FieldError names them so).
var costPlanCopyFields = map[string]string{"target_plan_category_id": ui.FieldCostPlanTarget, "legal_entity_id": ui.FieldCompany,
	"fiscal_year": ui.FieldYear, "percentage": ui.FieldCostPlanPercentage}

// costPlanCopyTyped is the copy as the person typed it, what is wrong
// with it, whether it asks to replace the target's plan, the API's
// refusal, and the key the form keeps when the screen's checks refused it
// (keptOrNew).
type costPlanCopyTyped struct {
	values  map[string]string
	errs    map[string]ui.FormSaid
	replace bool
	refusal *ui.Refusal
	key     string
}

// costPlanCopyMay reads the signed-in person; ok is false when the answer
// is written: the API's own, or, for a person who may not copy plans,
// the page that says so with 403 and no form.
func (s *Server) costPlanCopyMay(w http.ResponseWriter, r *http.Request, p *person, id uuid.UUID) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCostPlanWrite) {
		s.render(w, r, http.StatusForbidden, ui.CostPlanCopyPage(s.page(i18n.CostPlanCopyTitle, ui.PlanCategoriesPath, p, m),
			ui.CostPlanCopyForm{ID: id.String(), Barred: true}))
		return m, false
	}
	return m, ok
}

// costPlanCopyForm is the form, of the company the address names (else
// the first) in its year today, at 100 percent.
func (s *Server) costPlanCopyForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.costPlanCopyMay(w, r, p, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	t := costPlanCopyTyped{values: map[string]string{ui.FieldCompany: q.Get(ui.FieldCompany), ui.FieldYear: strings.TrimSpace(q.Get(ui.FieldYear)),
		ui.FieldCostPlanPercentage: "100"}}
	s.showCostPlanCopy(w, r, p, m, id, http.StatusOK, t)
}

// showCostPlanCopy reads the version and renders the form with status:
// at the version's current ETag, with its key (keptOrNew), holding what
// was typed, or the question whether to replace the target's plan.
func (s *Server) showCostPlanCopy(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t costPlanCopyTyped) {
	v, tag, ok := s.readCostPlan(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.CostPlanCopyForm{ID: id.String(), Code: v.Code, Name: v.Name, CSRF: p.CSRF, Key: keptOrNew(t.key), ETag: tag, Values: t.values,
		Errors: t.errs, Refusal: t.refusal, Replace: t.replace,
		Targets: costPlanOptions(s.costPlanVersions(ctx, m), t.values[ui.FieldCostPlanTarget], id.String())}
	f.Companies = companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany])
	t.values[ui.FieldCompany] = defaultCompany(t.values[ui.FieldCompany], recentCompany(r), f.Companies)
	if t.values[ui.FieldYear] == "" && t.values[ui.FieldCompany] != "" {
		t.values[ui.FieldYear] = s.year(ctx, m, t.values[ui.FieldCompany])
	}
	f.Years = s.fiscalYears(ctx, m, t.values[ui.FieldCompany], nil)
	f.NoTarget = len(f.Targets) == 0
	s.render(w, r, status, ui.CostPlanCopyPage(s.page(i18n.CostPlanCopyTitle, ui.PlanCategoriesPath, p, m), f))
}

// check checks the copy's shapes before the API is called, in the
// person's locale, and answers the copy as the API takes it.
func (t *costPlanCopyTyped) check(loc i18n.Locale) *gen.PlanCategoryCopy {
	body := &gen.PlanCategoryCopy{Replace: gen.NewOptBool(t.replace)}
	fail := func(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }
	var err error
	if body.TargetPlanCategoryID, err = uuid.Parse(t.values[ui.FieldCostPlanTarget]); err != nil {
		fail(ui.FieldCostPlanTarget, i18n.CostPlanTargetNeeded)
	}
	if body.LegalEntityID, err = uuid.Parse(t.values[ui.FieldCompany]); err != nil {
		fail(ui.FieldCompany, i18n.CostPlanCompanyInvalid)
	}
	var why i18n.Key
	if body.FiscalYear, why = fiscalYear(t.values[ui.FieldYear]); why != "" || body.FiscalYear == 0 {
		fail(ui.FieldYear, i18n.ConsolYearInvalid)
	}
	pct, ok := loc.Quantity(t.values[ui.FieldCostPlanPercentage])
	if body.Percentage = pct; !ok || !costPlanPercentage.MatchString(pct) {
		fail(ui.FieldCostPlanPercentage, i18n.CostPlanPercentageInvalid)
	}
	return body
}

// refuse records the API's refusal: said above the form by its code, and
// beside each field its FieldErrors name, in the code's words where the
// form has them.
func (t *costPlanCopyTyped) refuse(prob gen.Problem, m me) {
	t.refusal = explainIn(i18n.CostPlanProblems, i18n.CostPlanCopyRefused, prob, m)
	why := ui.FormSaid{Key: i18n.CostPlanProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := costPlanCopyFields[fe.Field]; ok {
			t.errs[name] = why
		}
	}
}

// costPlanCopy copies the version's plan: done, the target's lines the
// copy wrote are listed and say so; refused, the form says why and keeps
// what was typed, or, the target being planned, asks whether to replace
// its plan.
func (s *Server) costPlanCopy(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.CostPlanCopyPath(id.String()), i18n.CostPlanBackOne)
	if !ok {
		return
	}
	m, ok := s.costPlanCopyMay(w, r, p, id)
	if !ok {
		return
	}
	t := costPlanCopyTyped{values: map[string]string{}, errs: map[string]ui.FormSaid{}, replace: r.PostForm.Get(ui.FieldCostPlanReplace) == "true"}
	for _, name := range []string{ui.FieldCostPlanTarget, ui.FieldCompany, ui.FieldYear, ui.FieldCostPlanPercentage} {
		t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	body := t.check(loc)
	if len(t.errs) > 0 {
		t.replace, t.key = false, key
		s.showCostPlanCopy(w, r, p, m, id, http.StatusUnprocessableEntity, t)
		return
	}
	res, err := s.API.CopyPlanCategory(ctx, body, gen.CopyPlanCategoryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.PlanBatchHeaders); ok {
		http.Redirect(w, r, costPlanBatchPath(got.Response, "copied"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "copyPlanCategory", res, err); show {
		t.refuse(prob, m)
		t.replace = prob.Code == "controlling.plan_copy_target_planned" && !t.replace
		s.showCostPlanCopy(w, r, p, m, id, int(prob.Status), t)
	}
}

// costPlanBatchPath is the lines a batch wrote, in its version, company
// and year, with the notice of what was done.
func costPlanBatchPath(b gen.PlanBatch, done string) string {
	return ui.PlanLinesFor(url.Values{ui.FieldCompany: {b.LegalEntityID.String()}, ui.FieldYear: {strconv.FormatInt(int64(b.FiscalYear), 10)},
		ui.FieldPlanVersion: {b.PlanCategoryID.String()}, ui.FieldCostPlanBatch: {b.ID.String()}, "done": {done}})
}
