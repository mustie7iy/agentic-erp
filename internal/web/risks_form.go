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

// The forms of the risk register (createRisk, updateRisk; batch 135,
// lane risks; ADR-0078 §10-§12): a new risk with its title, category,
// owner, first inherent rating and controls; and a risk's change of its
// title, category, owner and controls, sent as a merge patch of what
// changed at the version it was opened at (If-Match). The owner is
// chosen among the tenant's active people (listPrincipals, for a person
// who may read access), else among the person themselves and the risk's
// owner; the controls among the library's active ones (listControls, for
// a person who may read it) and those the risk names already. Every
// rule is the API's (grc.invalid_owner, grc.invalid_text,
// grc.invalid_control), said by its code with what was typed kept.

// riskMaxChoices is how many people and controls a form offers: one
// page of each, the API's largest.
const riskMaxChoices = 500

// riskTextFields are a risk's texts and its owner as the forms post
// them.
var riskTextFields = []string{ui.FieldRiskTitle, ui.FieldRiskCategory, ui.FieldRiskOwner}

// riskBarred answers a person who may not write risks with the form's
// page that says so (403), reading nothing more; false when they may.
// risk is the risk's page for its change, "" for a new risk.
func (s *Server) riskBarred(w http.ResponseWriter, r *http.Request, p *person, m me, risk string) bool {
	if m.may(permRiskWrite) {
		return false
	}
	f := ui.RiskForm{Risk: risk, Barred: true}
	if risk == "" {
		s.render(w, r, http.StatusForbidden, ui.NewRisk(s.page(i18n.RiskNew, ui.RisksPath, p, m), f))
	} else {
		s.render(w, r, http.StatusForbidden, ui.ChangeRisk(s.page(i18n.RiskEditTitle, ui.RisksPath, p, m), f))
	}
	return true
}

// riskChoices fills the form's owners and controls: the people and the
// active controls the person may read, the person themselves, and what
// the risk names already (k, nil for a new risk), the owner chosen in
// the form's values marked.
func (s *Server) riskChoices(ctx context.Context, p *person, m me, k *gen.Risk, f *ui.RiskForm) {
	owners := map[string]string{}
	if m.may(permReadAccess) {
		res, err := s.API.ListPrincipals(ctx, gen.ListPrincipalsParams{Kind: gen.NewOptString("human"), Status: gen.NewOptString("active"),
			PageSize: gen.NewOptInt32(riskMaxChoices)})
		if page, ok := res.(*gen.PrincipalPage); ok {
			for _, pr := range page.Items {
				owners[pr.ID.String()] = pr.DisplayName
			}
		} else {
			s.warnUnread(ctx, "web: the people could not be read", "listPrincipals", res, err)
		}
	}
	if _, listed := owners[m.ID.String()]; !listed {
		owners[m.ID.String()] = cmp.Or(s.names(ctx, p, []uuid.UUID{m.ID})[m.ID].Text, m.ID.String())
	}
	if k != nil {
		owners[k.OwnerID.String()] = k.OwnerName
	}
	for id, name := range owners {
		f.Owners = append(f.Owners, ui.Option{Value: id, Text: cmp.Or(name, id), Selected: id == f.Values[ui.FieldRiskOwner]})
	}
	sortOptions(f.Owners)
	f.Controls, f.ControlsUnread = s.riskControls(ctx, m, k)
}

// riskControls are the controls a form offers, by code: the library's
// active ones (for a person who may read it) and those the risk names
// already, a retired one marked. unread is true when the library could
// not be read or may not be (logged when refused).
func (s *Server) riskControls(ctx context.Context, m me, k *gen.Risk) (out []ui.RiskControlChoice, unread bool) {
	seen := map[uuid.UUID]bool{}
	unread = !m.may(permGrcControlRead)
	if !unread {
		res, err := s.API.ListControls(ctx, gen.ListControlsParams{Status: gen.NewOptString("active"), PageSize: gen.NewOptInt32(riskMaxChoices)})
		if page, ok := res.(*gen.ControlPage); ok {
			for _, c := range page.Items {
				seen[c.ID] = true
				out = append(out, ui.RiskControlChoice{ID: c.ID.String(), Code: c.Code, Objective: c.Objective})
			}
		} else {
			s.warnUnread(ctx, "web: the control library could not be read", "listControls", res, err)
			unread = true
		}
	}
	if k != nil {
		for _, c := range k.Controls {
			if !seen[c.ControlID] {
				out = append(out, ui.RiskControlChoice{ID: c.ControlID.String(), Code: c.Code, Retired: c.Status == "retired"})
			}
		}
	}
	return out, unread
}

// riskTypedValues are the form's values as sent: its texts trimmed, its
// levels and each control ticked.
func riskTypedValues(r *http.Request) map[string]string {
	v := map[string]string{}
	for _, name := range append(riskTextFields, ui.FieldRiskLikelihood, ui.FieldRiskImpact) {
		v[name] = strings.TrimSpace(r.PostForm.Get(name))
	}
	for name := range r.PostForm {
		if strings.HasPrefix(name, ui.FieldRiskControl) && r.PostForm.Get(name) == "true" {
			v[name] = "true"
		}
	}
	return v
}

// riskControlIDs are the controls ticked among those the form offers,
// in its order (each an id the API gave): a control ticked that the
// form does not offer (not the form's) is left out.
func riskControlIDs(f *ui.RiskForm) []uuid.UUID {
	ids := []uuid.UUID{}
	for _, c := range f.Controls {
		if id, err := uuid.Parse(c.ID); err == nil && f.Values[ui.FieldRiskControl+c.ID] == "true" {
			ids = append(ids, id)
		}
	}
	return ids
}

// riskNew is the form, its owner the person themselves.
func (s *Server) riskNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.riskBarred(w, r, p, m, "") {
		return
	}
	f := ui.RiskForm{CSRF: p.CSRF, Key: uuid.NewString(), Values: map[string]string{ui.FieldRiskOwner: m.ID.String()}}
	s.riskChoices(r.Context(), p, m, nil, &f)
	s.render(w, r, http.StatusOK, ui.NewRisk(s.page(i18n.RiskNew, ui.RisksPath, p, m), f))
}

// riskCreate records the risk: done, the person goes to its page, which
// says so; not valid, the form says why with what was typed and its key
// kept; refused, the form says why with a new key (the API keeps its
// refusal under the one sent).
func (s *Server) riskCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewRiskPath, i18n.RiskBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.riskBarred(w, r, p, m, "") {
		return
	}
	ctx := r.Context()
	f := ui.RiskForm{CSRF: p.CSRF, Key: key, Values: riskTypedValues(r), Errors: map[string]ui.FormSaid{}}
	s.riskChoices(ctx, p, m, nil, &f)
	shell := s.page(i18n.RiskNew, ui.RisksPath, p, m)
	body := riskNewBody(&f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.NewRisk(shell, f))
		return
	}
	res, err := s.API.CreateRisk(ctx, body, gen.CreateRiskParams{IdempotencyKey: key})
	if got, ok := res.(*gen.RiskHeaders); ok {
		http.Redirect(w, r, riskPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createRisk", res, err); show {
		f.Refusal, f.Key = explainIn(i18n.RiskProblems, i18n.RiskCreateRefused, prob, m), uuid.NewString()
		s.render(w, r, int(prob.Status), ui.NewRisk(shell, f))
	}
}

// riskNewBody checks what was sent: the risk to record, or nil with what
// is wrong said on the form.
func riskNewBody(f *ui.RiskForm) *gen.RiskCreate {
	v := f.Values
	body := gen.RiskCreate{Title: v[ui.FieldRiskTitle], Category: v[ui.FieldRiskCategory], ControlIds: riskControlIDs(f)}
	riskTextsNeeded(f)
	body.OwnerID = riskOwnerOf(f)
	var said i18n.Key
	if body.Likelihood, said = riskLevel(v[ui.FieldRiskLikelihood], i18n.RiskLikelihoodNeeded); said != "" {
		f.Errors[ui.FieldRiskLikelihood] = ui.FormSaid{Key: said}
	}
	if body.Impact, said = riskLevel(v[ui.FieldRiskImpact], i18n.RiskImpactNeeded); said != "" {
		f.Errors[ui.FieldRiskImpact] = ui.FormSaid{Key: said}
	}
	if len(f.Errors) > 0 {
		return nil
	}
	return &body
}

// riskTextsNeeded says on the form a title or a category not given.
func riskTextsNeeded(f *ui.RiskForm) {
	for name, said := range map[string]i18n.Key{ui.FieldRiskTitle: i18n.RiskTitleNeeded, ui.FieldRiskCategory: i18n.RiskCategoryNeeded} {
		if f.Values[name] == "" {
			f.Errors[name] = ui.FormSaid{Key: said}
		}
	}
}

// riskOwnerOf is the owner chosen, or uuid.Nil with what is wrong said
// on the form: none chosen, or one that is no id (not the form's).
func riskOwnerOf(f *ui.RiskForm) uuid.UUID {
	owner, err := uuid.Parse(f.Values[ui.FieldRiskOwner])
	if err != nil {
		f.Errors[ui.FieldRiskOwner] = ui.FormSaid{Key: i18n.RiskOwnerNeeded}
	}
	return owner
}

// riskEditOpen is the risk's id from the address and who the person is,
// for a person who may write risks; ok is false when the answer is
// already written.
func (s *Server) riskEditOpen(w http.ResponseWriter, r *http.Request, p *person) (uuid.UUID, me, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return uuid.Nil, me{}, false
	}
	m, ok := s.whoami(w, r, p)
	return id, m, ok && !s.riskBarred(w, r, p, m, riskPath(id))
}

// riskChangeOf is the change form of the risk at the ETag with its key
// (a new one for ""), holding values, with its choices.
func (s *Server) riskChangeOf(ctx context.Context, k gen.Risk, p *person, m me, tag, key string, values map[string]string) ui.RiskForm {
	f := ui.RiskForm{Risk: riskPath(k.ID), Name: k.Title, Action: ui.RiskPart(k.ID.String(), ui.RiskEdit), CSRF: p.CSRF, ETag: tag,
		Key: keptOrNew(key), Values: values, Errors: map[string]ui.FormSaid{}}
	s.riskChoices(ctx, p, m, &k, &f)
	return f
}

// riskAsIs are the change form's values for the risk as it is.
func riskAsIs(k gen.Risk) map[string]string {
	v := map[string]string{ui.FieldRiskTitle: k.Title, ui.FieldRiskCategory: k.Category, ui.FieldRiskOwner: k.OwnerID.String()}
	for _, c := range k.Controls {
		v[ui.FieldRiskControl+c.ControlID.String()] = "true"
	}
	return v
}

// riskEdit is the change form, holding the risk as it is.
func (s *Server) riskEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, m, ok := s.riskEditOpen(w, r, p)
	if !ok {
		return
	}
	k, tag, ok := s.readRisk(w, r, p, m, id)
	if !ok {
		return
	}
	f := s.riskChangeOf(r.Context(), k, p, m, tag, "", riskAsIs(k))
	s.render(w, r, http.StatusOK, ui.ChangeRisk(s.page(i18n.RiskEditTitle, ui.RisksPath, p, m), f))
}

// riskSave sends what the person changed: done, the risk's page says so;
// not valid, the form says what is wrong with its key kept (nothing was
// sent under it); refused, the form is drawn again on the risk as it is
// now, with what was typed, the refusal and a new key.
func (s *Server) riskSave(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.RiskPart(id.String(), ui.RiskEdit), i18n.RiskBackTo)
	if !ok {
		return
	}
	if id, m, ok := s.riskEditOpen(w, r, p); ok {
		s.riskSaveSend(w, r, p, m, id, ifMatch, key)
	}
}

// riskSaveSend reads the risk, and sends the changes typed against it.
func (s *Server) riskSaveSend(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, ifMatch, key string) {
	shell := s.page(i18n.RiskEditTitle, ui.RisksPath, p, m)
	k, _, ok := s.readRisk(w, r, p, m, id)
	if !ok {
		return
	}
	ctx := r.Context()
	typed := riskTypedValues(r)
	f := s.riskChangeOf(ctx, k, p, m, ifMatch, key, typed)
	body := riskPatch(k, &f)
	if body == nil {
		s.render(w, r, http.StatusUnprocessableEntity, ui.ChangeRisk(shell, f))
		return
	}
	res, err := s.API.UpdateRisk(ctx, body, gen.UpdateRiskParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, done := res.(*gen.UpdateRiskOKHeaders); done {
		http.Redirect(w, r, riskPath(id)+"?done=changed", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "updateRisk", res, err)
	if !show {
		return
	}
	now, tag, ok := s.readRisk(w, r, p, m, id)
	if !ok {
		return
	}
	again := s.riskChangeOf(ctx, now, p, m, tag, "", typed)
	again.Refusal = explainIn(i18n.RiskProblems, i18n.RiskChangeRefused, prob, m)
	s.render(w, r, int(prob.Status), ui.ChangeRisk(shell, again))
}

// riskPatch is the merge patch of what the person changed against the
// risk as it is (the controls as a whole, when any differs), or nil with
// what is wrong said on the form (nothing changed is said on the title).
func riskPatch(k gen.Risk, f *ui.RiskForm) *gen.RiskUpdate {
	v, was := f.Values, riskAsIs(k)
	var body gen.RiskUpdate
	riskTextsNeeded(f)
	owner := riskOwnerOf(f)
	if len(f.Errors) > 0 {
		return nil
	}
	if t := v[ui.FieldRiskTitle]; t != was[ui.FieldRiskTitle] {
		body.Title = gen.NewOptString(t)
	}
	if c := v[ui.FieldRiskCategory]; c != was[ui.FieldRiskCategory] {
		body.Category = gen.NewOptString(c)
	}
	if owner != k.OwnerID {
		body.OwnerID = gen.NewOptUUID(owner)
	}
	if ids := riskControlIDs(f); !riskSameControls(ids, k.Controls) {
		body.ControlIds = ids
	}
	if !body.Title.Set && !body.Category.Set && !body.OwnerID.Set && body.ControlIds == nil {
		f.Errors[ui.FieldRiskTitle] = ui.FormSaid{Key: i18n.RiskNothingChanged}
		return nil
	}
	return &body
}

// riskSameControls is whether the controls ticked are those the risk
// names, in any order.
func riskSameControls(ids []uuid.UUID, controls []gen.RiskControl) bool {
	if len(ids) != len(controls) {
		return false
	}
	named := map[uuid.UUID]bool{}
	for _, c := range controls {
		named[c.ControlID] = true
	}
	for _, id := range ids {
		if !named[id] {
			return false
		}
	}
	return true
}
