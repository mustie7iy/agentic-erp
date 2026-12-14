package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A subscription's forms (createWebhookSubscription,
// updateWebhookSubscription; ADR-0041): its HTTPS endpoint, what it is
// for and its event types. Made, the answer is the signing key's own page,
// drawn by this POST and never by a redirect (the key is in no address);
// changed, the subscription's page says so. What is wrong is said before
// the API is asked and the form keeps its key; the API's refusal is said
// beside the fields it names, with a fresh key. The API checks the rest:
// that the host resolves to public addresses only, that each event type
// is offered, the limit of 20 subscriptions.

// The API's limits: an endpoint's and a description's length, and how
// many event types a subscription names.
const (
	hookMaxURL         = 2048
	hookMaxDescription = 200
	hookMaxEvents      = 100
)

// hookAPIFields are the API's names of a body's fields with the form's
// field each is typed in; an event type's (event_types[i]) is the event
// types'.
var hookAPIFields = map[string]string{"url": ui.FieldHookURL, "description": ui.FieldHookDescription, "event_types": ui.FieldHookEvent}

// hookTyped is what a subscription's form sent: the endpoint and what it
// is for, trimmed, and the event types chosen, each once.
type hookTyped struct {
	url, description string
	events           []string
}

// hookTypedOf reads the form.
func hookTypedOf(sent url.Values) hookTyped {
	t := hookTyped{url: strings.TrimSpace(sent.Get(ui.FieldHookURL)), description: strings.TrimSpace(sent.Get(ui.FieldHookDescription))}
	for _, e := range sent[ui.FieldHookEvent] {
		if e = strings.TrimSpace(e); e != "" && !slices.Contains(t.events, e) {
			t.events = append(t.events, e)
		}
	}
	return t
}

// wrong is what is wrong with what was typed, by field; a change's
// endpoint may be left empty, which keeps it.
func (t hookTyped) wrong(change bool) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	switch {
	case t.url == "" && change:
	case t.url == "":
		errs[ui.FieldHookURL] = ui.FormSaid{Key: i18n.HookURLNeeded}
	case utf8.RuneCountInString(t.url) > hookMaxURL || !strings.HasPrefix(strings.ToLower(t.url), "https://"):
		errs[ui.FieldHookURL] = ui.FormSaid{Key: i18n.HookURLInvalid}
	}
	if utf8.RuneCountInString(t.description) > hookMaxDescription {
		errs[ui.FieldHookDescription] = ui.FormSaid{Key: i18n.HookDescriptionTooLong}
	}
	switch n := len(t.events); {
	case n == 0:
		errs[ui.FieldHookEvent] = ui.FormSaid{Key: i18n.HookEventsNeeded}
	case n > hookMaxEvents:
		errs[ui.FieldHookEvent] = ui.FormSaid{Key: i18n.HookEventsTooMany}
	}
	return errs
}

// form is the form drawn again with what was typed.
func (t hookTyped) form(f ui.HookForm, errs map[string]ui.FormSaid) ui.HookForm {
	f.Values = map[string]string{ui.FieldHookURL: t.url, ui.FieldHookDescription: t.description}
	f.Errors = errs
	f.Groups, f.Others = hookGroups(t.events)
	return f
}

// hookRefusedFields are the API's refusal said beside the fields it
// names.
func hookRefusedFields(prob gen.Problem) map[string]ui.FormSaid {
	errs := map[string]ui.FormSaid{}
	why := ui.FormSaid{Key: i18n.HookProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		name, _, _ := strings.Cut(fe.Field, "[")
		if field, ok := hookAPIFields[name]; ok {
			errs[field] = why
		}
	}
	return errs
}

// hookMay reads the signed-in person; ok is false when the answer is
// written: the API's own, or, for a person who may not manage webhooks,
// the page that says so with 403 and no form.
func (s *Server) hookMay(w http.ResponseWriter, r *http.Request, p *person, change bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permHookManage) {
		s.render(w, r, http.StatusForbidden, ui.HookFormPage(s.page(hookFormTitle(change), ui.WebhooksPath, p, m), ui.HookForm{Barred: true, Change: change}))
		return m, false
	}
	return m, ok
}

// hookFormTitle is a new subscription's form's title, or a change's.
func hookFormTitle(change bool) i18n.Key {
	if change {
		return i18n.HookEditTitle
	}
	return i18n.HookNewTitle
}

// hookNew is the form of a new subscription, no event type chosen.
func (s *Server) hookNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.hookMay(w, r, p, false)
	if !ok {
		return
	}
	f := hookTyped{}.form(ui.HookForm{Action: ui.NewWebhookPath, Back: ui.WebhooksPath, CSRF: p.CSRF, Key: uuid.NewString()}, nil)
	s.render(w, r, http.StatusOK, ui.HookFormPage(s.page(i18n.HookNewTitle, ui.WebhooksPath, p, m), f))
}

// hookCreate makes the subscription: made, its signing key is drawn on
// this answer, once; made already by this form (the API replays it
// without the key), its page says so; refused, the form says why.
func (s *Server) hookCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewWebhookPath, i18n.HookBack)
	if !ok {
		return
	}
	m, ok := s.hookMay(w, r, p, false)
	if !ok {
		return
	}
	t, shell := hookTypedOf(r.PostForm), s.page(i18n.HookNewTitle, ui.WebhooksPath, p, m)
	f := ui.HookForm{Action: ui.NewWebhookPath, Back: ui.WebhooksPath, CSRF: p.CSRF, Key: key}
	if errs := t.wrong(false); len(errs) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, ui.HookFormPage(shell, t.form(f, errs)))
		return
	}
	body := &gen.WebhookSubscriptionCreate{URL: t.url, EventTypes: t.events}
	setString(&body.Description, t.description)
	res, err := s.API.CreateWebhookSubscription(r.Context(), body, gen.CreateWebhookSubscriptionParams{IdempotencyKey: key})
	if got, ok := res.(*gen.WebhookSubscriptionHeaders); ok {
		v := got.Response
		sub := ui.WebhookPath(v.ID.String())
		signing, shown := v.Secret.Get()
		if !shown {
			http.Redirect(w, r, hookDonePath(sub, "created_again"), http.StatusSeeOther)
			return
		}
		s.render(w, r, http.StatusOK, ui.HookKeyDocument(s.page(i18n.HookKeyCreatedTitle, ui.WebhooksPath, p, m),
			ui.HookKeyPage{SigningKey: signing, Path: sub, Endpoint: hookEndpoint(v.URL)}))
		return
	}
	if prob, show := s.refusal(w, r, p, "createWebhookSubscription", res, err); show {
		// The API keeps its refusal under the key: what is sent again,
		// corrected, is another request.
		f.Refusal, f.Key = explainIn(i18n.HookProblems, i18n.HookCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.HookFormPage(shell, t.form(f, hookRefusedFields(prob))))
	}
}

// hookEdit is a subscription's edit form with what it is for and its
// event types as they are; its endpoint is typed only to replace it.
func (s *Server) hookEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.hookMay(w, r, p, true)
	if !ok {
		return
	}
	v, tag, ok := s.hookRead(w, r, p, m, id)
	if !ok {
		return
	}
	f := hookEditForm(v, p, tag, uuid.NewString())
	t := hookTyped{description: v.Description, events: v.EventTypes}
	s.render(w, r, http.StatusOK, ui.HookFormPage(s.page(i18n.HookEditTitle, ui.WebhooksPath, p, m), t.form(f, nil)))
}

// hookRead reads the subscription for its form; ok is false when the
// answer is written.
func (s *Server) hookRead(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.WebhookSubscription, string, bool) {
	res, err := s.API.GetWebhookSubscription(r.Context(), gen.GetWebhookSubscriptionParams{ID: id})
	got, ok := res.(*gen.GetWebhookSubscriptionOKHeaders)
	if !ok {
		s.hookUnread(w, r, p, m, "getWebhookSubscription", res, err, i18n.HookOneRefused, ui.WebhooksPath)
		return gen.WebhookSubscription{}, "", false
	}
	return got.Response, got.ETag.Or(etag.Format(got.Response.Version)), true
}

// hookEditForm is a subscription's edit form, sent at the version tag.
func hookEditForm(v gen.WebhookSubscription, p *person, tag, key string) ui.HookForm {
	sub := ui.WebhookPath(v.ID.String())
	return ui.HookForm{Change: true, Action: ui.WebhookEditPath(v.ID.String()), Back: sub, CSRF: p.CSRF, Key: key, ETag: tag, Current: hookEndpoint(v.URL)}
}

// hookUpdate changes the subscription: what it is for and its event
// types as the form sends them, its endpoint only when another is typed.
// Done, its page says so; wrong, the form is drawn again at the version
// it was opened at with its key; refused, at the version read again (the
// refusal says why) with a fresh key, what was typed kept.
func (s *Server) hookUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	sub := ui.WebhookPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, sub, i18n.HookBackOne)
	if !ok {
		return
	}
	m, ok := s.hookMay(w, r, p, true)
	if !ok {
		return
	}
	t, shell := hookTypedOf(r.PostForm), s.page(i18n.HookEditTitle, ui.WebhooksPath, p, m)
	if errs := t.wrong(true); len(errs) > 0 {
		if v, _, ok := s.hookRead(w, r, p, m, id); ok {
			s.render(w, r, http.StatusUnprocessableEntity, ui.HookFormPage(shell, t.form(hookEditForm(v, p, ifMatch, key), errs)))
		}
		return
	}
	body := &gen.WebhookSubscriptionUpdate{Description: gen.NewOptString(t.description), EventTypes: t.events}
	setString(&body.URL, t.url)
	res, err := s.API.UpdateWebhookSubscription(r.Context(), body, gen.UpdateWebhookSubscriptionParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateWebhookSubscriptionOKHeaders); ok {
		http.Redirect(w, r, hookDonePath(sub, "updated"), http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateWebhookSubscription", res, err)
	if !show {
		return
	}
	v, tag, ok := s.hookRead(w, r, p, m, id)
	if !ok {
		return
	}
	f := hookEditForm(v, p, tag, uuid.NewString())
	f.Refusal = explainIn(i18n.HookProblems, i18n.HookUpdateRefused, prob, m)
	s.render(w, r, int(prob.Status), ui.HookFormPage(shell, t.form(f, hookRefusedFields(prob))))
}
