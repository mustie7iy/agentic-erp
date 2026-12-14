package web

import (
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Segregation-of-duties rules (ADR-0010): pairs of permissions no
// principal may hold both of, which the API checks whenever a grant or
// an assignment would join them. Their list (listSodRules: those in force
// today, or all), a new rule (createSodRule: two codes typed with the
// grants' suggestions, why they conflict, its validity), a rule's page
// (getSodRule, with who made and who ended it by name) and its end
// (endSodRule at the rule's ETag) as the page's one decision, the
// dangerous kind: nothing is deleted. The API refuses a pair of one code,
// a code every person holds or it does not hold, a rule that overlaps
// another of the pair, and an end in the past: each in its words.

// The rules' tabs: those in force today first, then all, ended ones too.
var sodRuleTabs = []accessRoleTab{{"", i18n.SodRuleInForce}, {ui.AccessRoleAll, i18n.SodRuleAllTab}}

// sodRuleFields are a new rule's fields, with the API's name of each.
var sodRuleFields = []supplierField{
	{name: ui.FieldSodRuleA, api: "permission_a", required: true, max: 200, shape: accessRolePermForm},
	{name: ui.FieldSodRuleB, api: "permission_b", required: true, max: 200, shape: accessRolePermForm},
	{name: ui.FieldAccessRoleText, api: "description", required: true, max: 2000},
	{name: ui.FieldValidFrom, api: "valid_from", date: true},
	{name: ui.FieldValidTo, api: "valid_to", date: true},
}

// sodRuleDone are the notices of what was just done to a rule.
var sodRuleDone = map[string]i18n.Key{"created": i18n.SodRuleDoneCreated, "ended": i18n.SodRuleDoneEnded}

// sodRuleList is the rules' list, the earliest made first: those in force
// today unless all are asked for.
func (s *Server) sodRuleList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.SodRuleList{Tabs: accessRoleStatusTabs(ui.SodRulesFor, q, sodRuleTabs)}
	if m.may(permManageAccess) {
		l.New = ui.NewSodRulePath
	}
	params := gen.ListSodRulesParams{PageSize: gen.NewOptInt32(accessRolePageSize), OrderBy: gen.NewOptString("created_at")}
	if q.Get(ui.FieldStatus) != ui.AccessRoleAll {
		params.ValidOn = gen.NewOptDate(s.accessRoleToday())
	}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	res, err := s.API.ListSodRules(r.Context(), params)
	page, ok := res.(*gen.SodRulePage)
	if !ok {
		prob, show := s.refusal(w, r, p, "listSodRules", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.AccessRoleProblems, i18n.SodRuleRefused, prob, m), int(prob.Status)
	} else {
		for _, rule := range page.Items {
			l.Rows = append(l.Rows, ui.SodRuleRow{Path: ui.SodRulePath(rule.ID.String()), A: rule.PermissionA, B: rule.PermissionB,
				Description: rule.Description, From: rule.ValidFrom, To: rule.ValidTo.Or(time.Time{})})
		}
		l.More = nextList(ui.SodRulesFor, q, page.NextPageToken)
	}
	s.render(w, r, status, ui.SodRules(s.page(i18n.SodRuleTitle, ui.SodRulesPath, p, m), l))
}

// sodRuleMay is accessRoleMay for a new rule's form.
func (s *Server) sodRuleMay(w http.ResponseWriter, r *http.Request, p *person) (me, bool) {
	return s.accessRoleMay(w, r, p, ui.SodRulesPath, func(sh ui.Shell) templ.Component {
		return ui.SodRuleFormPage(sh, ui.SodRuleForm{Barred: true})
	})
}

// sodRuleNew is a new rule's form.
func (s *Server) sodRuleNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.sodRuleMay(w, r, p)
	if !ok {
		return
	}
	s.showSodRuleForm(w, r, p, m, http.StatusOK, uuid.NewString(), supplierDraft{values: map[string]string{}})
}

// showSodRuleForm renders a new rule's form with status, holding what was
// typed and the key it is sent with.
func (s *Server) showSodRuleForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, key string, d supplierDraft) {
	f := ui.SodRuleForm{CSRF: p.CSRF, Key: key, Suggested: accessRoleCatalog(), Values: d.values, Errors: d.errs, Refusal: d.refusal}
	s.render(w, r, status, ui.SodRuleFormPage(s.page(i18n.SodRuleNewTitle, ui.SodRulesPath, p, m), f))
}

// sodRuleCreate creates the rule: done, the person goes to its page; not
// valid or refused, the form says why and keeps what was typed.
func (s *Server) sodRuleCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSodRulePath, i18n.SodRuleBack)
	if !ok {
		return
	}
	m, ok := s.sodRuleMay(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, sodRuleFields)
	d.check()
	if !d.valid() {
		s.showSodRuleForm(w, r, p, m, http.StatusUnprocessableEntity, key, d)
		return
	}
	v := d.values
	res, err := s.API.CreateSodRule(r.Context(), &gen.SodRuleCreate{PermissionA: v[ui.FieldSodRuleA], PermissionB: v[ui.FieldSodRuleB],
		Description: v[ui.FieldAccessRoleText], ValidFrom: dayOf(v[ui.FieldValidFrom]), ValidTo: dayOf(v[ui.FieldValidTo])},
		gen.CreateSodRuleParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SodRuleHeaders); ok {
		http.Redirect(w, r, ui.SodRulePath(got.Response.ID.String())+"?"+ui.FieldAccessRoleDone+"=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSodRule", res, err); show {
		d.refused(prob)
		d.refusal = explainIn(i18n.AccessRoleProblems, i18n.SodRuleNewRefused, prob, m)
		s.showSodRuleForm(w, r, p, m, int(prob.Status), keptOrNew(""), d)
	}
}

// sodRuleDocument is a rule's page.
func (s *Server) sodRuleDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, _, ok := s.accessRoleIDs(w, r, false)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showSodRule(w, r, p, m, id, http.StatusOK, nil, nil)
}

// showSodRule renders the rule's page with status, fresh from the API:
// what was just done as the address says; or, end set, what is wrong
// with the day typed (kept with its key) or the API's refusal of the end.
func (s *Server) showSodRule(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, end *ui.SodRuleEnd,
	refusal *ui.Refusal) {
	res, err := s.API.GetSodRule(r.Context(), gen.GetSodRuleParams{ID: id})
	got, ok := res.(*gen.GetSodRuleOKHeaders)
	if !ok {
		s.sodRuleUnread(w, r, p, m, res, err)
		return
	}
	rule, today := got.Response, s.accessRoleToday()
	rp := ui.SodRulePage{ID: id.String(), A: rule.PermissionA, B: rule.PermissionB, Description: rule.Description, From: rule.ValidFrom,
		To: rule.ValidTo.Or(time.Time{}), Created: rule.CreatedAt, Ended: rule.EndedAt.Or(time.Time{}), Refusal: refusal, Audit: auditLink(m, id)}
	who := []uuid.UUID{rule.CreatedBy}
	if by, ok := rule.EndedBy.Get(); ok {
		who = append(who, by)
	}
	names := s.names(r.Context(), p, who)
	rp.CreatedBy = names[rule.CreatedBy]
	if by, ok := rule.EndedBy.Get(); ok {
		rp.EndedBy = names[by]
	}
	if end == nil {
		rp.Done = sodRuleDone[r.URL.Query().Get(ui.FieldAccessRoleDone)]
		end = &ui.SodRuleEnd{Key: uuid.NewString(), To: today.Format(time.DateOnly)}
	}
	if m.may(permManageAccess) && (rp.To.IsZero() || rp.To.After(today)) {
		end.Action, end.CSRF, end.ETag = ui.SodRuleEndPath(rp.ID), p.CSRF, got.ETag.Or("")
		rp.End = end
	}
	s.render(w, r, status, ui.SodRule(s.page(i18n.SodRuleOne, ui.SodRulesPath, p, m), rp))
}

// sodRuleUnread answers a rule the API did not give: not found, or its
// refusal on a page of its own.
func (s *Server) sodRuleUnread(w http.ResponseWriter, r *http.Request, p *person, m me, res gen.GetSodRuleRes, err error) {
	prob, show := s.refusal(w, r, p, "getSodRule", res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(i18n.SodRuleOne, ui.SodRulesPath, p, m), i18n.SodRuleDocRefused, ui.SodRulesPath,
		i18n.SodRuleBack, *explainIn(i18n.AccessRoleProblems, i18n.SodRuleDocRefused, prob, m)))
}

// sodRuleEndSend ends the rule on the day typed, at the ETag the page was
// drawn with: done, the page says so; the day not valid, or the end
// refused, the page is drawn again with why and the day typed.
func (s *Server) sodRuleEndSend(w http.ResponseWriter, r *http.Request, p *person) {
	id, _, ok := s.accessRoleIDs(w, r, false)
	if !ok {
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.SodRulePath(id.String()), i18n.SodRuleBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	d := readPartnerDraft(r.PostForm, accessRoleEndFields)
	d.check()
	day := d.values[ui.FieldValidTo]
	if !d.valid() {
		s.showSodRule(w, r, p, m, id, http.StatusUnprocessableEntity, &ui.SodRuleEnd{Key: key, To: day, Error: d.errs[ui.FieldValidTo]}, nil)
		return
	}
	res, err := s.API.EndSodRule(r.Context(), &gen.EndInput{ValidTo: dayOf(day).Value}, gen.EndSodRuleParams{ID: id, IfMatch: ifMatch,
		IdempotencyKey: key})
	if _, ok := res.(*gen.EndSodRuleOKHeaders); ok {
		http.Redirect(w, r, ui.SodRulePath(id.String())+"?"+ui.FieldAccessRoleDone+"=ended", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "endSodRule", res, err); show {
		s.showSodRule(w, r, p, m, id, int(prob.Status), &ui.SodRuleEnd{Key: keptOrNew(""), To: day},
			explainIn(i18n.AccessRoleProblems, i18n.SodRuleEndRefused, prob, m))
	}
}
