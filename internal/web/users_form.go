package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"
	"github.com/ogen-go/ogen/validate"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form of a new principal (createPrincipal) and of a principal's
// change (updatePrincipal, a merge patch at the version read): its name,
// e-mail, sign-in subject (a new one's only) and whether it acts in every
// company; an agent's profile besides. The form checks what the client
// would refuse to send (lengths, the e-mail's shape, an amount's) and
// leaves the rest to the API: a profile for a person, an autonomy the
// agent's type is not certified for, a subject another principal has.

// The API's longest values: a name, an e-mail, a subject, a model and a
// profile's description; an agent's highest autonomy level.
const (
	userMaxName        = 200
	userMaxEmail       = 320
	userMaxSubject     = 255
	userMaxModel       = 100
	userMaxDescription = 2000
	userMaxAutonomy    = 3
)

// userCurrencyShape is a currency's code as the API takes it.
var userCurrencyShape = regexp.MustCompile(`^[A-Z]{3}$`)

// The form's fields: those every principal has, and an agent's profile.
var (
	userFormFields  = []string{ui.FieldUserKind, ui.FieldUserName, ui.FieldUserEmail, ui.FieldUserSubject, ui.FieldUserAll}
	userAgentFields = []string{ui.FieldUserAutonomy, ui.FieldUserAgentType, ui.FieldUserModel, ui.FieldUserAbout, ui.FieldUserBudget,
		ui.FieldUserCurrency}
)

// userAPIFields are the API's names of a body's fields with the form's
// field each is typed in.
var userAPIFields = map[string]string{"kind": ui.FieldUserKind, "display_name": ui.FieldUserName, "email": ui.FieldUserEmail,
	"external_subject": ui.FieldUserSubject, "agent_profile": ui.FieldUserModel, "agent_profile.autonomy_level": ui.FieldUserAutonomy,
	"agent_profile.agent_type": ui.FieldUserAgentType, "agent_profile.model": ui.FieldUserModel,
	"agent_profile.description": ui.FieldUserAbout, "agent_profile.monthly_budget": ui.FieldUserBudget}

// userMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not manage access, the
// form's page that says so with 403 and no form.
func (s *Server) userMay(w http.ResponseWriter, r *http.Request, p *person, title i18n.Key, barred func(ui.Shell) templ.Component) (me,
	bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permManageAccess) {
		s.render(w, r, http.StatusForbidden, barred(s.page(title, ui.UsersPath, p, m)))
		return m, false
	}
	return m, ok
}

// userBarredNew and userBarredEdit are the new principal's and the
// change's pages for a person who may not manage access.
func userBarredNew(sh ui.Shell) templ.Component {
	return ui.UserFormPage(sh, ui.UserForm{Barred: true})
}

func userBarredEdit(sh ui.Shell) templ.Component {
	return ui.UserFormPage(sh, ui.UserForm{Barred: true, Edit: true})
}

// userNew is the form of a new principal: a person, acting in the
// companies granted to them, until the person chooses otherwise.
func (s *Server) userNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.userMay(w, r, p, i18n.UserNewTitle, userBarredNew)
	if !ok {
		return
	}
	f := ui.UserForm{Action: ui.NewUserPath, Back: ui.UsersPath, CSRF: p.CSRF, Key: uuid.NewString(),
		Values: map[string]string{ui.FieldUserKind: ui.UserKinds[0]}, Currencies: s.lookupList(r.Context(), m, ui.LookupCurrency, uuid.Nil),
		Models: s.lookupList(r.Context(), m, ui.LookupModelAlias, uuid.Nil)}
	s.render(w, r, http.StatusOK, ui.UserFormPage(s.page(i18n.UserNewTitle, ui.UsersPath, p, m), f))
}

// userCreate creates the principal: done, its page says so (and how a
// person comes to sign in); refused, the form says why beside the fields
// the API names and keeps what was typed.
func (s *Server) userCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewUserPath, i18n.UserBack)
	if !ok {
		return
	}
	m, ok := s.userMay(w, r, p, i18n.UserNewTitle, userBarredNew)
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.UserForm{Action: ui.NewUserPath, Back: ui.UsersPath, CSRF: p.CSRF, Key: key, Values: userTyped(r.PostForm),
		Currencies: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil), Models: s.lookupList(ctx, m, ui.LookupModelAlias, uuid.Nil)}
	errs := map[string]ui.FormSaid{}
	body := &gen.PrincipalCreate{Kind: f.Values[ui.FieldUserKind], DisplayName: f.Values[ui.FieldUserName],
		AllCompanies: gen.NewOptBool(f.Values[ui.FieldUserAll] == "true")}
	userCommon(f.Values, errs, &body.Email)
	if subject := f.Values[ui.FieldUserSubject]; utf8.RuneCountInString(subject) > userMaxSubject {
		errs[ui.FieldUserSubject] = ui.FormSaid{Key: i18n.UserSubjectTooLong}
	} else {
		setString(&body.ExternalSubject, subject)
	}
	body.AgentProfile = userProfile(f.Values, body.Kind == "agent", localeOf(ctx), errs)
	shell := s.page(i18n.UserNewTitle, ui.UsersPath, p, m)
	if f.Errors = errs; len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.UserFormPage(shell, f))
		return
	}
	res, err := s.API.CreatePrincipal(ctx, body, gen.CreatePrincipalParams{IdempotencyKey: key})
	if got, ok := res.(*gen.PrincipalHeaders); ok {
		http.Redirect(w, r, userDonePath(got.Response.ID.String(), "created"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createPrincipal", res, err); show {
		userRefused(&f, prob, m, i18n.UserCreateRefused)
		s.render(w, r, int(prob.Status), ui.UserFormPage(shell, f))
	}
}

// userRefused puts the API's refusal on the form, beside each field it
// names, with a new key: the API keeps its refusal under the one sent,
// so what is sent again, corrected, is another request.
func userRefused(f *ui.UserForm, prob gen.Problem, m me, title i18n.Key) {
	f.Refusal, f.Key = explainIn(i18n.UserProblems, title, prob, m), uuid.NewString()
	why := ui.FormSaid{Key: i18n.UserProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, ok := userAPIFields[fe.Field]; ok {
			f.Errors[name] = why
		}
	}
}

// userTyped is what the form sent, each field trimmed and a currency in
// capitals, as the API keeps it; a box not ticked is "".
func userTyped(sent url.Values) map[string]string {
	out := map[string]string{}
	for _, name := range append(append([]string{}, userFormFields...), userAgentFields...) {
		out[name] = strings.TrimSpace(sent.Get(name))
	}
	out[ui.FieldUserCurrency] = strings.ToUpper(out[ui.FieldUserCurrency])
	if out[ui.FieldUserAll] != "" {
		out[ui.FieldUserAll] = "true"
	}
	return out
}

// userCommon checks the name and the e-mail every principal has, and
// sets the e-mail typed.
func userCommon(v map[string]string, errs map[string]ui.FormSaid, email *gen.OptString) {
	if n := utf8.RuneCountInString(v[ui.FieldUserName]); n == 0 || n > userMaxName {
		errs[ui.FieldUserName] = ui.FormSaid{Key: i18n.UserNameNeeded}
	}
	if e := v[ui.FieldUserEmail]; e != "" {
		if (validate.String{Email: true, MaxLength: userMaxEmail, MaxLengthSet: true}).Validate(e) != nil {
			errs[ui.FieldUserEmail] = ui.FormSaid{Key: i18n.UserEmailInvalid}
		}
		*email = gen.NewOptString(e)
	}
}

// userProfile is the agent's profile typed: sent for an agent, and for
// another kind when any of it is typed (the API refuses a profile there,
// and the form says so); none otherwise.
func userProfile(v map[string]string, agent bool, loc i18n.Locale, errs map[string]ui.FormSaid) gen.OptAgentProfile {
	typed := false
	for _, name := range userAgentFields {
		typed = typed || v[name] != ""
	}
	if !agent && !typed {
		return gen.OptAgentProfile{}
	}
	fail := func(field string, k i18n.Key) { errs[field] = ui.FormSaid{Key: k} }
	a := gen.AgentProfile{Model: v[ui.FieldUserModel], Description: v[ui.FieldUserAbout]}
	if n, err := strconv.ParseInt(v[ui.FieldUserAutonomy], 10, 32); err == nil && n >= 0 && n <= userMaxAutonomy {
		a.AutonomyLevel = int32(n)
	} else {
		fail(ui.FieldUserAutonomy, i18n.UserAutonomyNeeded)
	}
	setString(&a.AgentType, v[ui.FieldUserAgentType])
	if n := utf8.RuneCountInString(a.Model); n == 0 || n > userMaxModel {
		fail(ui.FieldUserModel, i18n.UserModelNeeded)
	}
	if n := utf8.RuneCountInString(a.Description); n == 0 || n > userMaxDescription {
		fail(ui.FieldUserAbout, i18n.UserAboutNeeded)
	}
	amount, currency := v[ui.FieldUserBudget], v[ui.FieldUserCurrency]
	if amount == "" && currency == "" {
		return gen.NewOptAgentProfile(a)
	}
	value, ok := loc.Amount(amount)
	if !ok {
		fail(ui.FieldUserBudget, i18n.UserBudgetInvalid)
	}
	if !userCurrencyShape.MatchString(currency) {
		fail(ui.FieldUserCurrency, i18n.UserCurrencyInvalid)
	}
	a.MonthlyBudget = gen.NewOptMoney(gen.Money{Amount: value, Currency: currency})
	return gen.NewOptAgentProfile(a)
}

// userEdit is the form that changes the principal, filled from what it
// is now.
func (s *Server) userEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.userMay(w, r, p, i18n.UserEditTitle, userBarredEdit)
	if !ok {
		return
	}
	res, err := s.API.GetPrincipal(r.Context(), gen.GetPrincipalParams{ID: id})
	got, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getPrincipal", res, err)
		return
	}
	v := got.Response
	f := ui.UserForm{Edit: true, Action: ui.UserEditPath(id.String()), Back: ui.UserPath(id.String()), CSRF: p.CSRF,
		ETag: got.ETag.Or(etag.Format(v.Version)), Key: uuid.NewString(), Name: v.DisplayName, Kind: v.Kind,
		Values: userValuesOf(v, localeOf(r.Context())), Currencies: s.userCurrencies(r.Context(), m, v.Kind),
		Models: s.userModels(r.Context(), m, v.Kind)}
	s.render(w, r, http.StatusOK, ui.UserFormPage(s.page(i18n.UserEditTitle, ui.UsersPath, p, m), f))
}

// userCurrencies are the currencies the change form of a principal of
// the kind chooses an agent's budget in (ADR-0087): read for an agent
// alone, whose profile the form shows.
func (s *Server) userCurrencies(ctx context.Context, m me, kind string) ui.Lookup {
	if kind != "agent" {
		return s.lookupOf(m, ui.LookupCurrency)
	}
	return s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil)
}

// userModels are the model aliases the change form of a principal of
// the kind chooses an agent's model from, read for an agent alone as
// its currencies are.
func (s *Server) userModels(ctx context.Context, m me, kind string) ui.Lookup {
	if kind != "agent" {
		return s.lookupOf(m, ui.LookupModelAlias)
	}
	return s.lookupList(ctx, m, ui.LookupModelAlias, uuid.Nil)
}

// userValuesOf is the principal as the change's form shows it.
func userValuesOf(v gen.Principal, loc i18n.Locale) map[string]string {
	out := map[string]string{ui.FieldUserKind: v.Kind, ui.FieldUserName: v.DisplayName, ui.FieldUserEmail: v.Email.Or("")}
	if v.AllCompanies {
		out[ui.FieldUserAll] = "true"
	}
	if a, ok := v.AgentProfile.Get(); ok {
		out[ui.FieldUserAutonomy], out[ui.FieldUserAgentType] = strconv.Itoa(int(a.AutonomyLevel)), a.AgentType.Or("")
		out[ui.FieldUserModel], out[ui.FieldUserAbout] = a.Model, a.Description
		if b, ok := a.MonthlyBudget.Get(); ok {
			out[ui.FieldUserBudget], out[ui.FieldUserCurrency] = loc.AmountInput(b.Amount), b.Currency
		}
	}
	return out
}

// userUpdate sends the change at the version the form was read at: its
// name, e-mail (none clears it), companies and, for an agent, its
// profile. Done, the principal's page says so; refused, the form says
// why and keeps what was typed.
func (s *Server) userUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.UserPath(id.String()), i18n.UserBackOne)
	if !ok {
		return
	}
	m, ok := s.userMay(w, r, p, i18n.UserEditTitle, userBarredEdit)
	if !ok {
		return
	}
	ctx := r.Context()
	f := ui.UserForm{Edit: true, Action: ui.UserEditPath(id.String()), Back: ui.UserPath(id.String()), CSRF: p.CSRF, ETag: ifMatch, Key: key,
		Name: r.PostForm.Get(ui.FieldUserName), Kind: r.PostForm.Get(ui.FieldUserKind), Values: userTyped(r.PostForm)}
	f.Currencies, f.Models = s.userCurrencies(ctx, m, f.Kind), s.userModels(ctx, m, f.Kind)
	errs := map[string]ui.FormSaid{}
	body := &gen.PrincipalUpdate{DisplayName: gen.NewOptString(f.Values[ui.FieldUserName]),
		AllCompanies: gen.NewOptBool(f.Values[ui.FieldUserAll] == "true")}
	body.Email.SetToNull()
	var email gen.OptString
	userCommon(f.Values, errs, &email)
	if e, ok := email.Get(); ok {
		body.Email = gen.NewOptNilString(e)
	}
	body.AgentProfile = userProfile(f.Values, f.Kind == "agent", localeOf(ctx), errs)
	shell := s.page(i18n.UserEditTitle, ui.UsersPath, p, m)
	if f.Errors = errs; len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.UserFormPage(shell, f))
		return
	}
	res, err := s.API.UpdatePrincipal(ctx, body, gen.UpdatePrincipalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePrincipalOKHeaders); ok {
		http.Redirect(w, r, userDonePath(id.String(), "updated"), http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updatePrincipal", res, err); show {
		userRefused(&f, prob, m, i18n.UserUpdateRefused)
		if prob.Code == "request.version_mismatch" {
			f.ETag = s.userTag(r, id, f.ETag)
		}
		s.render(w, r, int(prob.Status), ui.UserFormPage(shell, f))
	}
}

// userTag is the principal's version now, so that the change refused
// because another came first is sent again at it with what was typed;
// the version sent when it cannot be read (logged).
func (s *Server) userTag(r *http.Request, id uuid.UUID, sent string) string {
	res, err := s.API.GetPrincipal(r.Context(), gen.GetPrincipalParams{ID: id})
	got, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.lookupUnread(r.Context(), "getPrincipal", res, err)
		return sent
	}
	return got.ETag.Or(etag.Format(got.Response.Version))
}
