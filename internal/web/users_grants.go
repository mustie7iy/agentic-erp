package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A principal's grants: a role (createRoleAssignment) or a company
// (createCompanyAccess) for a period, from today or a later day, and the
// end of one (endRoleAssignment, endCompanyAccess) on a day, today or
// later, from which it no longer holds (the API's valid_to is the first
// day without it). The end is a page of its own: it reads the grant for
// its ETag and names what is ended and whose. The API refuses a grant
// that starts in the past, overlaps another of the same pair, or gives an
// agent a role with an approval's permission, and an end in the past or
// one that would leave the tenant without its last administrator: the
// form shows its code.

// userGrantKind is a role's grant or a company's.
type userGrantKind struct{ role bool }

var (
	userRoleGrant    = userGrantKind{role: true}
	userCompanyGrant = userGrantKind{}
)

// newPath is the form that grants the principal id one, endPath the form
// that ends the grant id.
func (g userGrantKind) newPath(id string) string {
	if g.role {
		return ui.UserRolesNewPath(id)
	}
	return ui.UserCompaniesNewPath(id)
}

func (g userGrantKind) endPath(id string) string {
	if g.role {
		return ui.RoleAssignmentEndPath(id)
	}
	return ui.CompanyAccessEndPath(id)
}

// draft is the grant's form as a draft keeps it across a step-up sign-in
// (keepDraft), endDraft the end's.
func (g userGrantKind) draft() string {
	if g.role {
		return draftUserRole
	}
	return draftUserCompany
}

func (g userGrantKind) endDraft() string {
	if g.role {
		return draftUserRoleEnd
	}
	return draftUserCompanyEnd
}

// endOp is the operation that ends the grant.
func (g userGrantKind) endOp() string {
	if g.role {
		return "endRoleAssignment"
	}
	return "endCompanyAccess"
}

// titles are the grant's form's title and the end's.
func (g userGrantKind) titles() (grant, end i18n.Key) {
	if g.role {
		return i18n.UserRoleNewTitle, i18n.UserRoleEndTitle
	}
	return i18n.UserCompanyNewTitle, i18n.UserCompanyEndTitle
}

// done are the notices of a grant made and of one ended.
func (g userGrantKind) done() (grant, end string) {
	if g.role {
		return "role", "role_ended"
	}
	return "company", "company_ended"
}

// userBarredGrant and userBarredEnd are the grant's and the end's pages
// for a person who may not manage access.
func (g userGrantKind) barredGrant(sh ui.Shell) templ.Component {
	return ui.UserGrantFormPage(sh, ui.UserGrantForm{Barred: true, Role: g.role})
}

func (g userGrantKind) barredEnd(sh ui.Shell) templ.Component {
	return ui.UserEndFormPage(sh, ui.UserEndForm{Barred: true, Role: g.role})
}

// userGrantNew is the form that grants the principal a role or a
// company, filled in as the person typed it before a step-up sign-in came
// between, if it did (keptDraft).
func (s *Server) userGrantNew(g userGrantKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		title, _ := g.titles()
		m, ok := s.userMay(w, r, p, title, g.barredGrant)
		if !ok {
			return
		}
		f := ui.UserGrantForm{Role: g.role, Action: g.newPath(id.String()), CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}}
		if d, ok := s.keptDraft(w, r, p); ok && d.Form == g.draft() {
			f.Values, f.Kept = d.Fields, true
		}
		s.showUserGrant(w, r, p, m, g, id, http.StatusOK, f)
	}
}

// showUserGrant reads the principal and the roles or companies to choose
// from and renders the grant's form with status.
func (s *Server) showUserGrant(w http.ResponseWriter, r *http.Request, p *person, m me, g userGrantKind, id uuid.UUID, status int,
	f ui.UserGrantForm) {
	ctx := r.Context()
	res, err := s.API.GetPrincipal(ctx, gen.GetPrincipalParams{ID: id})
	got, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getPrincipal", res, err)
		return
	}
	f.Person, f.Back = got.Response.DisplayName, ui.UserPath(id.String())
	chosen := f.Values[ui.FieldCompany]
	if g.role {
		chosen = f.Values[ui.FieldUserRole]
		if roles := s.roles(ctx, m, true); roles != nil {
			f.Options = []ui.Option{}
			for _, role := range roles {
				if role.Status == "active" {
					f.Options = append(f.Options, ui.Option{Value: role.ID.String(), Text: codeName(role.Code, role.Name),
						Selected: role.ID.String() == chosen})
				}
			}
			sortOptions(f.Options)
		}
	} else {
		f.Options = companyOptions(s.companies(ctx, m), chosen)
	}
	title, _ := g.titles()
	s.render(w, r, status, ui.UserGrantFormPage(s.page(title, ui.UsersPath, p, m), f))
}

// userGrantCreate grants the principal the role or company chosen for
// the period typed: done, the principal's page says so; refused, the form
// says why and keeps what was typed; a step-up asked keeps it across the
// sign-in, back on the form (formRefusal).
func (s *Server) userGrantCreate(g userGrantKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		key, ok := s.formKey(w, r, ui.UserPath(id.String()), i18n.UserBackOne)
		if !ok {
			return
		}
		title, _ := g.titles()
		m, ok := s.userMay(w, r, p, title, g.barredGrant)
		if !ok {
			return
		}
		f := ui.UserGrantForm{Role: g.role, Action: g.newPath(id.String()), CSRF: p.CSRF, Key: key}
		chosen, from, to := userGrantTyped(g, r.PostForm, &f)
		if len(f.Errors) > 0 {
			s.showUserGrant(w, r, p, m, g, id, http.StatusUnprocessableEntity, f)
			return
		}
		res, err := s.userGrantSend(r, g, id, chosen, from, to, key)
		if userGranted(res) {
			grant, _ := g.done()
			http.Redirect(w, r, userDonePath(id.String(), grant), http.StatusSeeOther)
			return
		}
		kept := formDraft{Path: g.newPath(id.String()), Form: g.draft(), Fields: f.Values}
		if prob, show := s.formRefusal(w, r, p, userGrantOp(g), res, err, kept); show {
			userGrantRefused(&f, prob, m)
			s.showUserGrant(w, r, p, m, g, id, int(prob.Status), f)
		}
	}
}

// userGrantTyped is what the grant's form sent: the role or company
// chosen and the period, each wrong put on the form.
func userGrantTyped(g userGrantKind, sent url.Values, f *ui.UserGrantForm) (chosen uuid.UUID, from, to gen.OptDate) {
	f.Values, f.Errors = map[string]string{}, map[string]ui.FormSaid{}
	field := ui.FieldCompany
	if g.role {
		field = ui.FieldUserRole
	}
	for _, name := range []string{field, ui.FieldUserFrom, ui.FieldUserTo} {
		f.Values[name] = strings.TrimSpace(sent.Get(name))
	}
	chosen, err := uuid.Parse(f.Values[field])
	if err != nil {
		f.Errors[field] = ui.FormSaid{Key: i18n.UserGrantChoose}
	}
	from, to = userPeriod(f.Values, f.Errors)
	return chosen, from, to
}

// userGrantRefused puts the API's refusal on the grant's form, beside the
// day it names, with a new key: the API keeps its refusal under the one
// sent.
func userGrantRefused(f *ui.UserGrantForm, prob gen.Problem, m me) {
	f.Refusal, f.Key = explainIn(i18n.UserProblems, i18n.UserGrantRefused, prob, m), uuid.NewString()
	for _, fe := range prob.Errors {
		if name, ok := userPeriodFields[fe.Field]; ok {
			f.Errors[name] = ui.FormSaid{Key: i18n.UserProblems[prob.Code], Code: prob.Code}
		}
	}
}

// userPeriodFields are the API's names of a period's days with the
// form's field each is typed in.
var userPeriodFields = map[string]string{"valid_from": ui.FieldUserFrom, "valid_to": ui.FieldUserTo}

// userGrantOp is the operation that makes the grant.
func userGrantOp(g userGrantKind) string {
	if g.role {
		return "createRoleAssignment"
	}
	return "createCompanyAccess"
}

// userGranted is whether the answer is the grant made.
func userGranted(res any) bool {
	switch res.(type) {
	case *gen.RoleAssignmentHeaders, *gen.CompanyAccessHeaders:
		return true
	}
	return false
}

// userGrantSend makes the grant of the role or company chosen to the
// principal.
func (s *Server) userGrantSend(r *http.Request, g userGrantKind, id, chosen uuid.UUID, from, to gen.OptDate, key string) (any, error) {
	if g.role {
		return s.API.CreateRoleAssignment(r.Context(), &gen.RoleAssignmentCreate{PrincipalID: id, RoleID: chosen, ValidFrom: from, ValidTo: to},
			gen.CreateRoleAssignmentParams{IdempotencyKey: key})
	}
	return s.API.CreateCompanyAccess(r.Context(), &gen.CompanyAccessCreate{PrincipalID: id, LegalEntityID: chosen, ValidFrom: from,
		ValidTo: to}, gen.CreateCompanyAccessParams{IdempotencyKey: key})
}

// userPeriod is the period typed: from (none: the API's today) and to
// (none: open), each wrong when it is no date.
func userPeriod(v map[string]string, errs map[string]ui.FormSaid) (from, to gen.OptDate) {
	from, fromErr := dateParam(v[ui.FieldUserFrom])
	if fromErr != "" {
		errs[ui.FieldUserFrom] = ui.FormSaid{Key: i18n.UserDateInvalid}
	}
	to, toErr := dateParam(v[ui.FieldUserTo])
	if toErr != "" {
		errs[ui.FieldUserTo] = ui.FormSaid{Key: i18n.UserDateInvalid}
	}
	return from, to
}

// userEndForm is the form that ends a grant, on the UTC day today until
// the person types another, or filled in as they typed it before a
// step-up sign-in came between, at the version they typed it at
// (keptDraft; showUserEnd checks it is still the grant's).
func (s *Server) userEndForm(g userGrantKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		_, title := g.titles()
		m, ok := s.userMay(w, r, p, title, g.barredEnd)
		if !ok {
			return
		}
		f := ui.UserEndForm{Role: g.role, Action: g.endPath(id.String()), CSRF: p.CSRF, Key: uuid.NewString(),
			Until: s.now().UTC().Format(time.DateOnly)}
		if d, ok := s.keptDraft(w, r, p); ok && d.Form == g.endDraft() {
			f.Until, f.Kept, f.ETag = d.Fields[ui.FieldUserTo], true, d.Version
		}
		s.showUserEnd(w, r, p, m, g, id, http.StatusOK, f)
	}
}

// userGrantRead is a grant as its end's form or a principal's page reads
// it: its id, whose, of what, its period and its ETag.
type userGrantRead struct {
	id, principal, what uuid.UUID
	from                time.Time
	to                  gen.OptDate
	tag                 string
}

// userGrantGet reads the grant; ok is false when the answer is already
// written.
func (s *Server) userGrantGet(w http.ResponseWriter, r *http.Request, p *person, m me, g userGrantKind, id uuid.UUID) (userGrantRead, bool) {
	if g.role {
		res, err := s.API.GetRoleAssignment(r.Context(), gen.GetRoleAssignmentParams{ID: id})
		got, ok := res.(*gen.GetRoleAssignmentOKHeaders)
		if !ok {
			s.userUnread(w, r, p, m, "getRoleAssignment", res, err)
			return userGrantRead{}, false
		}
		v := got.Response
		return userGrantRead{principal: v.PrincipalID, what: v.RoleID, from: v.ValidFrom, to: v.ValidTo, tag: got.ETag.Or("")}, true
	}
	res, err := s.API.GetCompanyAccess(r.Context(), gen.GetCompanyAccessParams{ID: id})
	got, ok := res.(*gen.GetCompanyAccessOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getCompanyAccess", res, err)
		return userGrantRead{}, false
	}
	v := got.Response
	return userGrantRead{principal: v.PrincipalID, what: v.LegalEntityID, from: v.ValidFrom, to: v.ValidTo, tag: got.ETag.Or("")}, true
}

// showUserEnd reads the grant, whose it is and what it grants, and
// renders the end's form with status; a grant that has ended has none. A
// form kept across a step-up sign-in (Kept) is drawn as typed only when
// the grant did not change meanwhile; otherwise as it is now, with the
// day the form starts with (keptAt).
func (s *Server) showUserEnd(w http.ResponseWriter, r *http.Request, p *person, m me, g userGrantKind, id uuid.UUID, status int,
	f ui.UserEndForm) {
	read, ok := s.userGrantGet(w, r, p, m, g, id)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetPrincipal(ctx, gen.GetPrincipalParams{ID: read.principal})
	who, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getPrincipal", res, err)
		return
	}
	f.Person, f.Back = who.Response.DisplayName, ui.UserPath(read.principal.String())
	if f.Kept && f.ETag != read.tag {
		f.Until, f.Kept, f.Refusal, f.ETag = s.now().UTC().Format(time.DateOnly), false, movedMeanwhile(i18n.UserEndRefused), ""
	}
	if f.ETag == "" {
		f.ETag = read.tag
	}
	name, code := s.userGrantName(r, m, g, read.what)
	f.Grant = userGrantOf(name, code, read.from, read.to, s.now().UTC(), f.Action)
	f.Ended = f.Grant.State == ui.UserGrantEnded
	_, title := g.titles()
	s.render(w, r, status, ui.UserEndFormPage(s.page(title, ui.UsersPath, p, m), f))
}

// userGrantName is the granted role's or company's name and code, "" when
// it could not be read (logged).
func (s *Server) userGrantName(r *http.Request, m me, g userGrantKind, what uuid.UUID) (name, code string) {
	if !g.role {
		e := s.entities(r.Context(), m)[what]
		return e.Name, e.Code
	}
	res, err := s.API.GetRole(r.Context(), gen.GetRoleParams{ID: what})
	got, ok := res.(*gen.GetRoleOKHeaders)
	if !ok {
		s.lookupUnread(r.Context(), "getRole", res, err)
		return "", ""
	}
	return got.Response.Name, got.Response.Code
}

// userEnd ends the grant on the day typed, at the version its form read:
// done, the principal's page says so; refused, the form says why with
// the day typed; a step-up asked keeps the day across the sign-in, back
// on the form (formRefusal).
func (s *Server) userEnd(g userGrantKind) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, ui.UsersPath, i18n.UserBack)
		if !ok {
			return
		}
		_, title := g.titles()
		m, ok := s.userMay(w, r, p, title, g.barredEnd)
		if !ok {
			return
		}
		f := ui.UserEndForm{Role: g.role, Action: g.endPath(id.String()), CSRF: p.CSRF, ETag: ifMatch, Key: key,
			Until: strings.TrimSpace(r.PostForm.Get(ui.FieldUserTo))}
		day, why := requiredDate(f.Until)
		if why != "" {
			// Nothing was sent: the form keeps its key.
			f.UntilError = ui.FormSaid{Key: i18n.UserDateInvalid}
			s.showUserEnd(w, r, p, m, g, id, http.StatusUnprocessableEntity, f)
			return
		}
		res, err := s.userEndSend(r, g, id, day, ifMatch, key)
		switch got := res.(type) {
		case *gen.EndRoleAssignmentOKHeaders:
			_, done := g.done()
			http.Redirect(w, r, userDonePath(got.Response.PrincipalID.String(), done), http.StatusSeeOther)
			return
		case *gen.EndCompanyAccessOKHeaders:
			_, done := g.done()
			http.Redirect(w, r, userDonePath(got.Response.PrincipalID.String(), done), http.StatusSeeOther)
			return
		}
		kept := formDraft{Path: g.endPath(id.String()), Form: g.endDraft(), Version: ifMatch, Fields: map[string]string{ui.FieldUserTo: f.Until}}
		if prob, show := s.formRefusal(w, r, p, g.endOp(), res, err, kept); show {
			f.Refusal, f.Key, f.ETag = explainIn(i18n.UserProblems, i18n.UserEndRefused, prob, m), uuid.NewString(), ""
			if prob.Code == "identity.invalid_end" {
				f.UntilError = ui.FormSaid{Key: i18n.UserProblems[prob.Code], Code: prob.Code}
			}
			s.showUserEnd(w, r, p, m, g, id, int(prob.Status), f)
		}
	}
}

// userEndSend ends the grant on day.
func (s *Server) userEndSend(r *http.Request, g userGrantKind, id uuid.UUID, day time.Time, ifMatch, key string) (any, error) {
	body := &gen.EndInput{ValidTo: day}
	if g.role {
		return s.API.EndRoleAssignment(r.Context(), body, gen.EndRoleAssignmentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	return s.API.EndCompanyAccess(r.Context(), body, gen.EndCompanyAccessParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
