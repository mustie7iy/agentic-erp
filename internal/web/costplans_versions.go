package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The plan versions' list, the form of a new one, and a version's page
// with its lock and unlock (ADR-0050 §8): locking keeps the version's
// plan from moving after the budget's approval, so batches for it are
// refused until a person unlocks it. Each action is a real form with the
// version's ETag as If-Match and its own idempotency key, so a double
// click or a resubmit replays the first answer; done, the page says so;
// refused, it is read again and rendered with the refusal. The page reads
// the version, the companies, the company's year today and the first page
// of the version's lines in a company's year: with getCurrentPrincipal
// five calls.

// costPlanCode is a version's code as the API takes one; costPlanMaxName
// the API's longest name.
var costPlanCode = regexp.MustCompile(`^[0-9A-Z_]{1,10}$`)

const costPlanMaxName = 100

// costPlanList is the versions' list, by code: one code's when typed.
func (s *Server) costPlanList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.CostPlanList{Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldCostPlanCode)))}
	if m.may(permCostPlanWrite) {
		l.New = ui.NewPlanCategoryPath
	}
	params := gen.ListPlanCategoriesParams{PageSize: gen.NewOptInt32(costPlanPageSize), OrderBy: gen.NewOptString("code")}
	setString(&params.Code, l.Code)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	if l.Code != "" && !costPlanCode.MatchString(l.Code) {
		l.CodeError, status = i18n.CostPlanCodeInvalid, http.StatusBadRequest
	} else {
		res, err := s.API.ListPlanCategories(r.Context(), params)
		if page, ok := res.(*gen.PlanCategoryPage); ok {
			l.Rows, l.More = costPlanRows(page.Items), nextList(ui.PlanCategoriesFor, q, page.NextPageToken)
		} else {
			prob, show := s.refusal(w, r, p, "listPlanCategories", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.CostPlanProblems, i18n.CostPlanRefused, prob, m), int(prob.Status)
		}
	}
	s.render(w, r, status, ui.CostPlans(s.page(i18n.CostPlanTitle, ui.PlanCategoriesPath, p, m), l))
}

// costPlanRows are a page of versions as the list shows them.
func costPlanRows(items []gen.PlanCategory) []ui.CostPlanRow {
	out := make([]ui.CostPlanRow, 0, len(items))
	for _, v := range items {
		out = append(out, ui.CostPlanRow{Path: ui.PlanCategoryPath(v.ID.String()), Code: v.Code, Name: v.Name, Locked: v.Locked, Updated: v.UpdatedAt})
	}
	return out
}

// costPlanMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not create versions,
// the page that says so with 403 and no form.
func (s *Server) costPlanMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permCostPlanWrite) {
		s.render(w, r, http.StatusForbidden, ui.CostPlanFormPage(s.page(i18n.CostPlanNewTitle, ui.PlanCategoriesPath, p, m), ui.CostPlanForm{Barred: true}))
		return m, false
	}
	return m, ok
}

// costPlanNew is the form of a new version.
func (s *Server) costPlanNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.costPlanMay(w, r, p)
	if !ok {
		return
	}
	s.render(w, r, http.StatusOK, ui.CostPlanFormPage(s.page(i18n.CostPlanNewTitle, ui.PlanCategoriesPath, p, m),
		ui.CostPlanForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}}))
}

// costPlanCreate creates the version (createPlanCategory): done, its page
// says so; refused, the form says why and keeps what was typed. The code
// is taken in capitals, as the API keeps it.
func (s *Server) costPlanCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewPlanCategoryPath, i18n.CostPlanBack)
	if !ok {
		return
	}
	m, ok := s.costPlanMay(w, r, p)
	if !ok {
		return
	}
	f := ui.CostPlanForm{CSRF: p.CSRF, Key: key, Errors: map[string]ui.FormSaid{}, Values: map[string]string{
		ui.FieldCostPlanCode: strings.ToUpper(strings.TrimSpace(r.PostForm.Get(ui.FieldCostPlanCode))),
		ui.FieldCostPlanName: strings.TrimSpace(r.PostForm.Get(ui.FieldCostPlanName))}}
	if !costPlanCode.MatchString(f.Values[ui.FieldCostPlanCode]) {
		f.Errors[ui.FieldCostPlanCode] = ui.FormSaid{Key: i18n.CostPlanCodeInvalid}
	}
	if n := utf8.RuneCountInString(f.Values[ui.FieldCostPlanName]); n == 0 || n > costPlanMaxName {
		f.Errors[ui.FieldCostPlanName] = ui.FormSaid{Key: i18n.CostPlanNameNeeded}
	}
	shell := s.page(i18n.CostPlanNewTitle, ui.PlanCategoriesPath, p, m)
	if len(f.Errors) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.CostPlanFormPage(shell, f))
		return
	}
	res, err := s.API.CreatePlanCategory(r.Context(), &gen.PlanCategoryCreate{Code: f.Values[ui.FieldCostPlanCode], Name: f.Values[ui.FieldCostPlanName]},
		gen.CreatePlanCategoryParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PlanCategoryHeaders); ok {
		http.Redirect(w, r, costPlanPath(got.Response.ID, "created"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPlanCategory", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.CostPlanProblems, i18n.CostPlanCreateRefused, prob, m), uuid.NewString()
		if prob.Code == "controlling.plan_category_exists" {
			f.Errors[ui.FieldCostPlanCode] = ui.FormSaid{Key: i18n.CostPlanProblemExists}
		}
		s.render(w, r, int(prob.Status), ui.CostPlanFormPage(shell, f))
	}
}

// costPlanPath is a version's page with the notice of what was just done.
func costPlanPath(id uuid.UUID, done string) string {
	return ui.PlanCategoryPath(id.String()) + "?" + url.Values{"done": {done}}.Encode()
}

// costPlanDocument is a version's page.
func (s *Server) costPlanDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCostPlan(w, r, p, m, id, http.StatusOK, nil)
}

// readCostPlan reads the version and its ETag. ok is false when the
// answer is already written: not found, or the refusal on a page of its
// own.
func (s *Server) readCostPlan(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.PlanCategory, string, bool) {
	res, err := s.API.GetPlanCategory(r.Context(), gen.GetPlanCategoryParams{ID: id})
	if got, ok := res.(*gen.GetPlanCategoryOKHeaders); ok {
		return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
	}
	s.costPlanUnread(w, r, p, m, res, err)
	return gen.PlanCategory{}, "", false
}

// costPlanUnread answers a version the API did not give: not found, or
// its refusal on a page of its own (the API down is already answered).
func (s *Server) costPlanUnread(w http.ResponseWriter, r *http.Request, p *person, m me, res any, err error) {
	prob, show := s.refusal(w, r, p, "getPlanCategory", res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	why := explainIn(i18n.CostPlanProblems, i18n.CostPlanDocRefused, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.CostPlanOne, ui.PlanCategoriesPath, p, m), i18n.CostPlanDocRefused,
		ui.PlanCategoriesPath, i18n.CostPlanBack, *why))
}

// showCostPlan reads the version and renders its page with status: its
// action fresh (its current ETag, a new idempotency key), the first page
// of its lines in the company and year the address names, and the API's
// refusal of what was asked.
func (s *Server) showCostPlan(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	v, tag, ok := s.readCostPlan(w, r, p, m, id)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	cp := ui.CostPlanPage{ID: v.ID.String(), Code: v.Code, Name: v.Name, Locked: v.Locked, Updated: v.UpdatedAt, Done: costPlanDone[q.Get("done")],
		Refusal: refused}
	costPlanForms(&cp, v, p, m, tag)
	sc := s.costPlanScope(ctx, m, q, recentCompany(r))
	cp.Filters, cp.Links = sc.filters, costPlanPageLinks(v, m, sc.company, sc.filters.Year)
	switch {
	case sc.company == "":
		cp.NoCompany = true
	case len(cp.Filters.Errors) == 0 && !s.costPlanFirstLines(w, r, p, m, v, sc, &cp):
		return
	}
	s.render(w, r, status, ui.CostPlanDocument(s.page(i18n.CostPlanOne, ui.PlanCategoriesPath, p, m), cp))
}

// costPlanForms are the version's lock or unlock, or why there is none.
func costPlanForms(cp *ui.CostPlanPage, v gen.PlanCategory, p *person, m me, tag string) {
	if !m.may(permCostPlanLock) {
		cp.Why = i18n.CostPlanNotYours
		return
	}
	verb := ui.CostPlanLock
	if v.Locked {
		verb = ui.CostPlanUnlock
	}
	a := &ui.CostPlanAction{Action: ui.PlanCategoryPath(v.ID.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	if v.Locked {
		cp.Unlock = a
	} else {
		cp.Lock = a
	}
}

// costPlanPageLinks are the pages a version leads to: its lines in the
// full list, and for a person who may plan, the two ways of planning
// lines in it while it is open, and the copy of its plan.
func costPlanPageLinks(v gen.PlanCategory, m me, company, year string) ui.CostPlanLinks {
	id := v.ID.String()
	l := ui.CostPlanLinks{Audit: auditLink(m, v.ID), Lines: ui.PlanLinesFor(url.Values{ui.FieldCompany: {company}, ui.FieldYear: {year},
		ui.FieldPlanVersion: {id}})}
	if m.may(permCostPlanWrite) {
		l.Copy = ui.CostPlanCopyPath(id)
		if !v.Locked {
			l.New, l.Upload = ui.NewPlanLinesFor(costPlanLinks(id, company)), ui.UploadPlanLinesFor(costPlanLinks(id, company))
		}
	}
	return l
}

// costPlanFirstLines reads the first page of the version's lines in the
// company's year. ok is false when the answer is already written; a
// refusal is shown in their place.
func (s *Server) costPlanFirstLines(w http.ResponseWriter, r *http.Request, p *person, m me, v gen.PlanCategory, sc costPlanScope,
	cp *ui.CostPlanPage) bool {
	res, err := s.API.ListPlanLines(r.Context(), gen.ListPlanLinesParams{LegalEntityID: sc.id, FiscalYear: sc.year,
		PlanCategoryID: gen.NewOptUUID(v.ID), PageSize: gen.NewOptInt32(costPlanPageSize), OrderBy: gen.NewOptString("fiscal_period")})
	page, ok := res.(*gen.PlanLinePage)
	if !ok {
		cp.LinesError, ok = s.inPlace(w, r, p, m, i18n.CostPlanProblems, "listPlanLines", res, err, i18n.CostPlanLinesRefused, "lines-refusal")
		return ok
	}
	cp.Lines = costPlanLineRows(page.Items, map[uuid.UUID]string{v.ID: v.Code})
	if next := page.NextPageToken.Or(""); next != "" {
		cp.LinesMore = ui.PlanLinesFor(url.Values{ui.FieldCompany: {sc.company}, ui.FieldYear: {cp.Filters.Year}, ui.FieldPlanVersion: {v.ID.String()},
			ui.FieldPage: {next}})
	}
	return true
}

// costPlanAct locks or unlocks the version (verb): done, its page says
// so; refused, it is rendered again with the refusal.
func (s *Server) costPlanAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.PlanCategoryPath(id.String()), i18n.CostPlanBackOne)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		var res any
		if verb == ui.CostPlanLock {
			res, err = s.API.LockPlanCategory(r.Context(), gen.LockPlanCategoryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		} else {
			res, err = s.API.UnlockPlanCategory(r.Context(), gen.UnlockPlanCategoryParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		}
		if _, ok := res.(*gen.LockPlanCategoryOKHeaders); ok {
			http.Redirect(w, r, costPlanPath(id, verb), http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, opCostPlanActions[verb].ID, res, err); show {
			s.showCostPlan(w, r, p, m, id, int(prob.Status), explainIn(i18n.CostPlanProblems, i18n.CostPlanActionRefused, prob, m))
		}
	}
}
