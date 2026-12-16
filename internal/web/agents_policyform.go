package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The AI policy's change (updateAiPolicy, a person's alone, ADR-0036): the
// form shows the policy as it is; sent, only what differs from the policy
// as it is now is patched (a merge patch: routes and the models allowed
// replaced whole, an empty cap removed, null), at the ETag the form was
// opened with, under the form's own idempotency key, so a resubmit
// replays the first answer. A change that widens what reaches models (a
// route moved, a model allowed, the list of models emptied to any priced
// one, documents let through) is sent only once the person confirms it;
// until then, and for a form that changes nothing, nothing is sent and
// the form keeps its key. The API checks the rest: an alias the platform
// lacks, a model without a price, an agent not certified on a route's
// model.

// The form's fields by the name it sends them under, which are the
// API's names of the policy's fields too; agentAdminMaxRoutes and
// agentAdminMaxModels the API's most routes and models, agentAdminMaxName
// its longest model or alias.
var agentAdminFormFields = []string{ui.FieldAgentAdminEnabled, ui.FieldAgentAdminDocuments, ui.FieldAgentAdminCap, ui.FieldAgentAdminRoutes,
	ui.FieldAgentAdminModels, ui.FieldAgentAdminConfirm}

const (
	agentAdminMaxRoutes = 16
	agentAdminMaxModels = 50
	agentAdminMaxName   = 100
)

// agentAdminBarred answers a person who may not change the policy with
// no form, and says so; it reports whether it did. Nothing but the person
// is read.
func (s *Server) agentAdminBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permAgentAdminPolicyManage) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.AIPolicyFormPage(s.page(i18n.AgentAdminPolicyEditTitle, ui.AIPolicyPath, p, m),
		ui.AgentAdminPolicyForm{Barred: true}))
	return true
}

// agentAdminPolicyEdit is the form of the policy's change, as the policy
// is, or as the person typed it before a step-up sign-in came between
// (keptDraft), with what it widens to confirm again.
func (s *Server) agentAdminPolicyEdit(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.agentAdminBarred(w, r, p, m) {
		return
	}
	pol, tag, ok := s.agentAdminReadPolicy(w, r, p, m)
	if !ok {
		return
	}
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	f := ui.AgentAdminPolicyForm{Key: uuid.NewString(), ETag: tag, Values: agentAdminTypedOf(pol, loc)}
	if d, ok := s.keptDraft(w, r, p); ok && d.Form == draftAIPolicy {
		if d.keptAt(tag) {
			f.Values, f.Kept, f.Widens = d.Fields, true, agentAdminChangeOf(pol, d.Fields, loc).widens
		} else {
			f.Refusal = movedMeanwhile(i18n.AgentAdminPolicyChangeRefused, m)
		}
	}
	s.showAgentAdminForm(w, r, p, m, pol, http.StatusOK, f)
}

// showAgentAdminForm renders the form with status, the platform's aliases
// those the policy routes.
func (s *Server) showAgentAdminForm(w http.ResponseWriter, r *http.Request, p *person, m me, pol gen.AiPolicy, status int,
	f ui.AgentAdminPolicyForm) {
	f.CSRF, f.Aliases = p.CSRF, slices.Sorted(maps.Keys(pol.EffectiveRoutes))
	s.render(w, r, status, ui.AIPolicyFormPage(s.page(i18n.AgentAdminPolicyEditTitle, ui.AIPolicyPath, p, m), f))
}

// agentAdminPolicySave sends the change: done, the policy's page says so;
// refused by the checks or by the API, the form says why as typed.
func (s *Server) agentAdminPolicySave(w http.ResponseWriter, r *http.Request, p *person) {
	ifMatch, key, ok := s.formFields(w, r, ui.AIPolicyPath, i18n.AgentAdminBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.agentAdminBarred(w, r, p, m) {
		return
	}
	pol, _, ok := s.agentAdminReadPolicy(w, r, p, m)
	if !ok {
		return
	}
	ctx := r.Context()
	loc, _ := i18n.From(ctx) // every request has its locale (localized)
	f := ui.AgentAdminPolicyForm{Key: key, ETag: ifMatch, Values: agentAdminTyped(r.PostForm)}
	c := agentAdminChangeOf(pol, f.Values, loc)
	f.Errors, f.Widens = c.errs, c.widens
	switch {
	case len(c.errs) > 0:
	case !c.changed:
		f.Unchanged = true
	case len(c.widens) > 0 && f.Values[ui.FieldAgentAdminConfirm] != "true":
		f.Errors[ui.FieldAgentAdminConfirm] = ui.FormSaid{Key: i18n.AgentAdminConfirmNeeded}
	default:
		s.agentAdminSend(w, r, p, m, pol, f, c.patch)
		return
	}
	// Nothing was sent: the form keeps its key.
	s.showAgentAdminForm(w, r, p, m, pol, http.StatusUnprocessableEntity, f)
}

// agentAdminSend sends the patch at the form's ETag under its key; a
// step-up asked keeps the form across the sign-in (formRefusal).
func (s *Server) agentAdminSend(w http.ResponseWriter, r *http.Request, p *person, m me, pol gen.AiPolicy, f ui.AgentAdminPolicyForm,
	patch *gen.AiPolicyUpdate) {
	res, err := s.API.UpdateAiPolicy(r.Context(), patch, gen.UpdateAiPolicyParams{IfMatch: f.ETag, IdempotencyKey: f.Key})
	if _, ok := res.(*gen.UpdateAiPolicyOKHeaders); ok {
		http.Redirect(w, r, ui.AIPolicyFor(url.Values{"done": {"changed"}}), http.StatusSeeOther)
		return
	}
	prob, show := s.formRefusal(w, r, p, "updateAiPolicy", res, err, formDraft{Path: ui.AIPolicyEditPath, Form: draftAIPolicy,
		Version: f.ETag, Fields: f.Values})
	if !show {
		return
	}
	// The API keeps its refusal under the key: what is sent again,
	// corrected, is another request.
	f.Refusal, f.Key = explainIn(i18n.AgentAdminProblems, i18n.AgentAdminPolicyChangeRefused, prob, m), uuid.NewString()
	why := ui.FormSaid{Key: i18n.AgentAdminProblems[prob.Code], Code: prob.Code}
	for _, fe := range prob.Errors {
		if name, _, _ := strings.Cut(fe.Field, "."); slices.Contains(agentAdminFormFields, name) {
			f.Errors[name] = why
		}
	}
	s.showAgentAdminForm(w, r, p, m, pol, int(prob.Status), f)
}

// agentAdminTypedOf is the form as the policy is: its switches, its cap as
// a person of the locale types it, its routes one "alias = model" a line
// by alias, and its models one a line.
func agentAdminTypedOf(pol gen.AiPolicy, loc i18n.Locale) map[string]string {
	v := map[string]string{ui.FieldAgentAdminEnabled: agentAdminTick(pol.Enabled), ui.FieldAgentAdminDocuments: agentAdminTick(pol.DocumentsToModels),
		ui.FieldAgentAdminRoutes: agentAdminRoutesText(pol.Routes), ui.FieldAgentAdminModels: strings.Join(pol.AllowedModels, "\n")}
	if c, ok := pol.MonthlyCap.Get(); ok {
		v[ui.FieldAgentAdminCap] = loc.AmountInput(c.Amount)
	}
	return v
}

// agentAdminTick is a checkbox's value as the form sends it: "true"
// ticked, "" not.
func agentAdminTick(on bool) string {
	if on {
		return "true"
	}
	return ""
}

// agentAdminRoutesText is the routes one "alias = model" a line, by alias.
func agentAdminRoutesText(routes map[string]string) string {
	lines := make([]string, 0, len(routes))
	for _, alias := range slices.Sorted(maps.Keys(routes)) {
		lines = append(lines, alias+" = "+routes[alias])
	}
	return strings.Join(lines, "\n")
}

// agentAdminTyped is what the form sent, each field trimmed.
func agentAdminTyped(sent url.Values) map[string]string {
	out := make(map[string]string, len(agentAdminFormFields))
	for _, name := range agentAdminFormFields {
		out[name] = strings.TrimSpace(sent.Get(name))
	}
	return out
}

// agentAdminChange is the change the form asks for: the patch of what
// differs from the policy, whether anything does, what it widens, and
// what is wrong with what was typed, by field.
type agentAdminChange struct {
	patch   *gen.AiPolicyUpdate
	changed bool
	widens  []i18n.Key
	errs    map[string]ui.FormSaid
}

// agentAdminChangeOf compares what was typed with the policy as it is.
func agentAdminChangeOf(pol gen.AiPolicy, v map[string]string, loc i18n.Locale) agentAdminChange {
	c := agentAdminChange{patch: &gen.AiPolicyUpdate{}, errs: map[string]ui.FormSaid{}}
	if on := v[ui.FieldAgentAdminEnabled] == "true"; on != pol.Enabled {
		c.patch.Enabled, c.changed = gen.NewOptBool(on), true
	}
	if on := v[ui.FieldAgentAdminDocuments] == "true"; on != pol.DocumentsToModels {
		c.patch.DocumentsToModels, c.changed = gen.NewOptBool(on), true
		if on {
			c.widens = append(c.widens, i18n.AgentAdminWidensDocuments)
		}
	}
	c.capOf(pol, v[ui.FieldAgentAdminCap], loc)
	c.routesOf(pol, v[ui.FieldAgentAdminRoutes])
	c.modelsOf(pol, v[ui.FieldAgentAdminModels])
	return c
}

// capOf patches the cap when it differs from the policy's as the form
// showed it: removed when emptied, else the amount typed in USD.
func (c *agentAdminChange) capOf(pol gen.AiPolicy, typed string, loc i18n.Locale) {
	now := ""
	if m, ok := pol.MonthlyCap.Get(); ok {
		now = loc.AmountInput(m.Amount)
	}
	switch amount, ok := loc.Amount(typed); {
	case typed == now:
	case typed == "":
		c.patch.MonthlyCap, c.changed = gen.OptNilAiPolicyUpdateMonthlyCap{Set: true, Null: true}, true
	case !ok || strings.HasPrefix(amount, "-"):
		c.errs[ui.FieldAgentAdminCap] = ui.FormSaid{Key: i18n.AgentAdminCapInvalid}
	default:
		c.patch.MonthlyCap = gen.NewOptNilAiPolicyUpdateMonthlyCap(gen.AiPolicyUpdateMonthlyCap{Amount: amount, Currency: ui.AgentAdminUSD})
		c.changed = true
	}
}

// routesOf patches the routes when they differ from the policy's: one
// "alias = model" a line, each alias once. Any route changed widens.
func (c *agentAdminChange) routesOf(pol gen.AiPolicy, typed string) {
	routes := gen.AiPolicyUpdateRoutes{}
	for _, line := range agentAdminLines(typed) {
		alias, model, found := strings.Cut(line, "=")
		alias, model = strings.TrimSpace(alias), strings.TrimSpace(model)
		_, twice := routes[alias]
		if !found || alias == "" || model == "" || twice || utf8.RuneCountInString(alias) > agentAdminMaxName ||
			utf8.RuneCountInString(model) > agentAdminMaxName {
			c.errs[ui.FieldAgentAdminRoutes] = ui.FormSaid{Key: i18n.AgentAdminRoutesInvalid}
			return
		}
		routes[alias] = model
	}
	if len(routes) > agentAdminMaxRoutes {
		c.errs[ui.FieldAgentAdminRoutes] = ui.FormSaid{Key: i18n.AgentAdminRoutesInvalid}
		return
	}
	if !maps.Equal(routes, map[string]string(pol.Routes)) {
		c.patch.Routes, c.changed = gen.NewOptAiPolicyUpdateRoutes(routes), true
		c.widens = append(c.widens, i18n.AgentAdminWidensRoutes)
	}
}

// modelsOf patches the models allowed when they differ from the
// policy's, one a line, each once. Emptying a list of some (any priced
// model then) or adding one to it widens.
func (c *agentAdminChange) modelsOf(pol gen.AiPolicy, typed string) {
	models := []string{}
	for _, m := range agentAdminLines(typed) {
		if utf8.RuneCountInString(m) > agentAdminMaxName {
			c.errs[ui.FieldAgentAdminModels] = ui.FormSaid{Key: i18n.AgentAdminModelsInvalid}
			return
		}
		if !slices.Contains(models, m) {
			models = append(models, m)
		}
	}
	if len(models) > agentAdminMaxModels {
		c.errs[ui.FieldAgentAdminModels] = ui.FormSaid{Key: i18n.AgentAdminModelsInvalid}
		return
	}
	if slices.Equal(slices.Sorted(slices.Values(models)), slices.Sorted(slices.Values(pol.AllowedModels))) {
		return
	}
	c.patch.AllowedModels, c.changed = models, true
	added := slices.ContainsFunc(models, func(m string) bool { return !slices.Contains(pol.AllowedModels, m) })
	if len(pol.AllowedModels) > 0 && (len(models) == 0 || added) {
		c.widens = append(c.widens, i18n.AgentAdminWidensModels)
	}
}

// agentAdminLines are a text's lines that are not blank, trimmed.
func agentAdminLines(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}
