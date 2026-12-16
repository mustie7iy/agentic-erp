package web

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A person's binding to one of the tenant's identity providers
// (bindPrincipal, unbindPrincipal, listIdentityProviders; ADR-0031 As
// built (idpbind); product owner, 2026-12-15): the binding's form, sent at
// the person's version under its own key, and the binding's removal, a
// danger with its reason on the person's page. Both are a person's alone
// (x-agent: false) and need identity.principal.bind, which hides them; the
// API refuses binding oneself, an agent or a service, a person with access
// the caller does not hold, a subject taken and a retired provider, and
// the page shows its code. Both writes need a fresh sign-in with a second
// factor (x-step-up; product owner 2026-12-15), which the API checks: a
// step-up it asks keeps the form across the sign-in (formRefusal), back on
// the binding's form or the person's page.

// The binding's reads: the person, and the tenant's active providers.
var (
	opUserProviders = Operation{ID: "listIdentityProviders", HiddenBy: permReadAccess}
	opUserBindForm  = []Operation{opMe, opUser, opUserProviders}
)

// userBindWrite is one of the binding's writes: a person's alone that
// needs identity.principal.bind.
func userBindWrite(id string) Operation {
	return Operation{ID: id, HiddenBy: permBindPeople, HumanOnly: true}
}

// userProvidersSize is the most active providers the form offers; a
// tenant has a handful.
const userProvidersSize = 100

// bindingMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not bind people, the
// page that says so with 403 and no form. The step-up is the API's to
// ask, on the write (formRefusal): the workspace cannot tell how recently
// the provider confirmed a second factor.
func (s *Server) bindingMay(w http.ResponseWriter, r *http.Request, p *person, barred func(ui.Shell) templ.Component) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permBindPeople) {
		s.render(w, r, http.StatusForbidden, barred(s.page(i18n.UserBindTitle, ui.UsersPath, p, m)))
		return m, false
	}
	return m, ok
}

// userBindBarred is the binding's page for a person who may not bind
// people.
func userBindBarred(sh ui.Shell) templ.Component {
	return ui.UserBindingFormPage(sh, ui.UserBindingForm{Barred: true})
}

// userBindingForm is the form that binds the person, filled in as the
// person typed it before a step-up sign-in came between, if it did
// (keptDraft).
func (s *Server) userBindingForm(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.bindingMay(w, r, p, userBindBarred)
	if !ok {
		return
	}
	f := ui.UserBindingForm{Action: ui.UserBindingPath(id.String()), CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{}}
	if d, ok := s.keptDraft(w, r, p); ok && d.Form == draftUserBind {
		f.Values, f.Kept, f.ETag = d.Fields, true, d.Version
	}
	s.showUserBinding(w, r, p, m, id, http.StatusOK, f)
}

// showUserBinding reads the person (their binding and ETag, unless the
// form keeps the one sent) and the tenant's active providers, and renders
// the binding's form with status. A form kept across a step-up sign-in
// (Kept, at the version it was typed at) is drawn at the version read now,
// as typed only when the person did not change meanwhile (keptAt).
func (s *Server) showUserBinding(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, f ui.UserBindingForm) {
	ctx := r.Context()
	res, err := s.API.GetPrincipal(ctx, gen.GetPrincipalParams{ID: id})
	got, ok := res.(*gen.GetPrincipalOKHeaders)
	if !ok {
		s.userUnread(w, r, p, m, "getPrincipal", res, err)
		return
	}
	v := got.Response
	f.Person, f.Back, f.Issuer, f.Subject = v.DisplayName, ui.UserPath(id.String()), v.ExternalIssuer.Or(""), v.ExternalSubject.Or("")
	now := got.ETag.Or(etag.Format(v.Version))
	if f.Kept && f.ETag != now {
		f.Values, f.Kept, f.Refusal, f.ETag = map[string]string{}, false, movedMeanwhile(i18n.UserBindRefused, m), ""
	}
	if f.ETag == "" {
		f.ETag = now
	}
	list, _ := s.API.ListIdentityProviders(ctx, gen.ListIdentityProvidersParams{PageSize: gen.NewOptInt32(userProvidersSize)}) // unread: the id is typed
	if page, ok := list.(*gen.IdentityProviderPage); ok {
		f.Options = []ui.Option{}
		for _, idp := range page.Items {
			f.Options = append(f.Options, ui.Option{Value: idp.ID.String(), Text: idp.Issuer, Selected: idp.ID.String() == f.Values[ui.FieldUserProvider]})
		}
	}
	s.render(w, r, status, ui.UserBindingFormPage(s.page(i18n.UserBindTitle, ui.UsersPath, p, m), f))
}

// userBind binds the person to the provider chosen with the subject
// typed, at the version read: done, their page says so; refused, the form
// says why beside the field the API names, with a new key, at the version
// read now (a version moved meanwhile is shown as the API's refusal); a
// step-up asked keeps the form across the sign-in (formRefusal).
func (s *Server) userBind(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.UserPath(id.String()), i18n.UserBackOne)
	if !ok {
		return
	}
	m, ok := s.bindingMay(w, r, p, userBindBarred)
	if !ok {
		return
	}
	f := ui.UserBindingForm{Action: ui.UserBindingPath(id.String()), CSRF: p.CSRF, Key: key, ETag: ifMatch}
	provider, subject := userBindTyped(r, &f)
	if len(f.Errors) > 0 {
		// Nothing was sent: the form keeps its key and the version sent.
		s.showUserBinding(w, r, p, m, id, http.StatusUnprocessableEntity, f)
		return
	}
	res, err := s.API.BindPrincipal(r.Context(), &gen.PrincipalBinding{IdentityProviderID: provider, Subject: subject},
		gen.BindPrincipalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePrincipalOKHeaders); ok {
		http.Redirect(w, r, userDonePath(id.String(), "bound"), http.StatusSeeOther)
		return
	}
	kept := formDraft{Path: ui.UserBindingPath(id.String()), Form: draftUserBind, Version: ifMatch, Fields: f.Values}
	if prob, show := s.formRefusal(w, r, p, "bindPrincipal", res, err, kept); show {
		f.Refusal, f.Key, f.ETag = explainIn(i18n.UserProblems, i18n.UserBindRefused, prob, m), uuid.NewString(), ""
		why := ui.FormSaid{Key: i18n.UserProblems[prob.Code], Code: prob.Code}
		for _, fe := range prob.Errors {
			if name, ok := userBindFields[fe.Field]; ok {
				f.Errors[name] = why
			}
		}
		s.showUserBinding(w, r, p, m, id, int(prob.Status), f)
	}
}

// userBindFields are the API's names of the binding's fields with the
// form's field each is typed in.
var userBindFields = map[string]string{"identity_provider_id": ui.FieldUserProvider, "subject": ui.FieldUserBindSubject}

// userBindTyped is what the binding's form sent: the provider chosen and
// the subject typed, trimmed, each wrong put on the form.
func userBindTyped(r *http.Request, f *ui.UserBindingForm) (uuid.UUID, string) {
	f.Values, f.Errors = map[string]string{}, map[string]ui.FormSaid{}
	for _, name := range []string{ui.FieldUserProvider, ui.FieldUserBindSubject} {
		f.Values[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	provider, err := uuid.Parse(f.Values[ui.FieldUserProvider])
	if err != nil {
		f.Errors[ui.FieldUserProvider] = ui.FormSaid{Key: i18n.UserBindProviderNeeded}
	}
	subject := f.Values[ui.FieldUserBindSubject]
	if subject == "" || utf8.RuneCountInString(subject) > userMaxSubject {
		f.Errors[ui.FieldUserBindSubject] = ui.FormSaid{Key: i18n.UserBindSubjectNeeded}
	}
	return provider, subject
}

// userUnbind removes the person's binding with the reason typed: done,
// their page says so; refused, the page is read again and drawn with the
// refusal; a step-up asked keeps the reason across the sign-in, back on
// the person's page (formRefusal).
func (s *Server) userUnbind(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.UserPath(id.String()), i18n.UserBackOne)
	if !ok {
		return
	}
	m, ok := s.bindingMay(w, r, p, userBindBarred)
	if !ok {
		return
	}
	reason := strings.TrimSpace(r.PostForm.Get(ui.FieldUserReason))
	if why := reasonError(reason, true); why != "" {
		// Nothing was sent: the form keeps its key.
		s.showUser(w, r, p, m, id, http.StatusUnprocessableEntity, userShown{unbindReason: reason, unbindError: why, unbindKey: key})
		return
	}
	res, err := s.API.UnbindPrincipal(r.Context(), &gen.ReasonInput{Reason: reason},
		gen.UnbindPrincipalParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdatePrincipalOKHeaders); ok {
		http.Redirect(w, r, userDonePath(id.String(), "unbound"), http.StatusSeeOther)
		return
	}
	kept := formDraft{Path: ui.UserPath(id.String()), Form: draftUserUnbind, Version: ifMatch, Fields: map[string]string{ui.FieldUserReason: reason}}
	if prob, show := s.formRefusal(w, r, p, "unbindPrincipal", res, err, kept); show {
		s.showUser(w, r, p, m, id, int(prob.Status), userShown{refused: explainIn(i18n.UserProblems, i18n.UserUnbindRefused, prob, m),
			unbindReason: reason})
	}
}

// userSignInOf is how the person v signs in, on their page: nil for an
// agent or a service; for a person who may bind people, on another
// person's page, the way to the binding's form and, while bound, its
// removal at the version read.
func userSignInOf(v gen.Principal, tag string, m me, p *person, shown userShown) *ui.UserSignIn {
	if v.Kind != "human" {
		return nil
	}
	in := &ui.UserSignIn{Bound: v.ExternalSubject.Set}
	if !m.may(permBindPeople) || v.ID == m.ID {
		// Nobody changes how they sign in themselves: the API refuses it.
		return in
	}
	in.Bind = ui.UserBindingPath(v.ID.String())
	if in.Bound {
		in.Unbind = &ui.UserBlockForm{Action: ui.UserUnbindPath(v.ID.String()), CSRF: p.CSRF, ETag: tag, Key: keptOrNew(shown.unbindKey),
			Reason: shown.unbindReason, ReasonError: shown.unbindError}
	}
	return in
}
