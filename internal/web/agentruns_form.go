package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The form that asks an agent for a run (requestAgentRun, lane
// askscreen; ADR-0086 §2–4): the agents of the list to choose from, then
// the chosen one's parameters as fields, which the address may fill in
// (a page that leads here names the agent and what it knows); a
// parameter that names a company, a role, a plan category, a customer or
// a material is picked from its list (agentruns_picks.go). Sent under
// the form's own key; queued, the person goes to the run's page. The API
// judges everything; each refusal is said as it is: the parameters' field
// errors at their fields with what was typed kept, the permissions the
// person lacks in the API's own words, the AI switched off, the agent's
// run already queued (linked, for a person who may read runs), and the
// day's number of runs reached, with when the person may ask again.

// agentRunBarred answers a person who may not ask for runs with no form,
// and says so; it reports whether it did. Nothing but the person is read.
func (s *Server) agentRunBarred(w http.ResponseWriter, r *http.Request, p *person, m me) bool {
	if m.may(permAgentRunRequest) {
		return false
	}
	s.render(w, r, http.StatusForbidden, ui.AgentRunFormPage(s.page(i18n.AgentRunNewTitle, ui.AgentRunsPath, p, m), ui.AgentRunForm{Barred: true}))
	return true
}

// agentRunNew is the form: the agents to choose from, or the agent the
// address names with its parameters as the address fills them in. An
// agent that may not be asked for is said above the choice (400).
func (s *Server) agentRunNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok || s.agentRunBarred(w, r, p, m) {
		return
	}
	q := r.URL.Query()
	name := q.Get(ui.FieldAgentRunAgent)
	a, known := askableNamed(name)
	if !known {
		status := http.StatusOK
		if name != "" {
			status = http.StatusBadRequest
		}
		s.render(w, r, status, ui.AgentRunFormPage(s.page(i18n.AgentRunNewTitle, ui.AgentRunsPath, p, m),
			ui.AgentRunForm{Choices: agentRunChoices(), Unknown: name != ""}))
		return
	}
	values, _ := a.typed(q)
	s.showAgentRunForm(w, r, p, m, http.StatusOK, a, ui.AgentRunForm{Values: values})
}

// agentRunChoices are the agents to choose from, each with its form.
func agentRunChoices() []ui.AgentRunChoice {
	out := make([]ui.AgentRunChoice, 0, len(askableAgents))
	for _, a := range askableAgents {
		c := ui.AgentRunChoice{Label: a.label, Lead: a.lead, Path: ui.NewAgentRunFor(url.Values{ui.FieldAgentRunAgent: {a.name}})}
		for _, p := range a.params {
			c.Takes = append(c.Takes, agentRunParamLabels[p.name])
		}
		out = append(out, c)
	}
	return out
}

// showAgentRunForm renders the agent's form with status, a new key
// unless f keeps one.
func (s *Server) showAgentRunForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, a askable, f ui.AgentRunForm) {
	f.Agent, f.Lead, f.Fields, f.CSRF, f.Key = ui.Label{Key: a.label, Raw: a.name}, a.lead, a.fields(), p.CSRF, keptOrNew(f.Key)
	s.agentRunPicks(r.Context(), m, &f)
	s.render(w, r, status, ui.AgentRunFormPage(s.page(i18n.AgentRunNewTitle, ui.AgentRunsPath, p, m), f))
}

// agentRunAsk asks for the run: queued, the person goes to its page,
// which says so; refused, the form is drawn again with why, as typed,
// under a new key (the API keeps its refusal under the one sent).
func (s *Server) agentRunAsk(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewAgentRunPath, i18n.AgentRunsTitle)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || s.agentRunBarred(w, r, p, m) {
		return
	}
	a, known := askableNamed(r.PostForm.Get(ui.FieldAgentRunAgent))
	if !known {
		// Not the page's form, whose agent is one the form offers: said as
		// the address naming such an agent is, above the agents to choose.
		s.render(w, r, http.StatusBadRequest, ui.AgentRunFormPage(s.page(i18n.AgentRunNewTitle, ui.AgentRunsPath, p, m),
			ui.AgentRunForm{Choices: agentRunChoices(), Unknown: true}))
		return
	}
	values, params := a.typed(r.PostForm)
	if errs := s.agentRunPicked(r.Context(), m, a, params); len(errs) > 0 {
		// Nothing was sent under the key (a lookup is a read): it is kept.
		s.showAgentRunForm(w, r, p, m, http.StatusUnprocessableEntity, a, ui.AgentRunForm{Values: values, Errors: errs, Key: key})
		return
	}
	body := &gen.AgentRunRequest{Agent: a.name}
	if len(params) > 0 {
		body.Parameters = gen.NewOptAgentRunParameters(params)
	}
	res, err := s.API.RequestAgentRun(r.Context(), body, gen.RequestAgentRunParams{IdempotencyKey: key})
	if got, ok := res.(*gen.OperationHeaders); ok {
		http.Redirect(w, r, agentRunAsked(got.Response), http.StatusSeeOther)
		return
	}
	f := ui.AgentRunForm{Values: values}
	if limit, ok := res.(*gen.TooManyRequestsHeaders); ok && limit.Response.Code == "agents.run_limit_reached" {
		// The day's number of runs is the person's to know, not a rate
		// limit that fails the page.
		f.Refusal = explainIn(i18n.AgentRunProblems, i18n.AgentRunAskRefused, limit.Response, m)
		if after, set := limit.RetryAfter.Get(); set {
			at := s.now().Add(time.Duration(after) * time.Second)
			f.RetryAt = &at
		}
		s.showAgentRunForm(w, r, p, m, http.StatusTooManyRequests, a, f)
		return
	}
	if prob, show := s.refusal(w, r, p, "requestAgentRun", res, err); show {
		s.agentRunRefused(w, r, p, m, a, prob, f)
	}
}

// agentRunRefused draws the form again with the API's refusal and what it
// adds by its code: the field errors at their fields, the API's words
// naming the permissions lacking, the way to the run already queued or to
// the AI policy.
func (s *Server) agentRunRefused(w http.ResponseWriter, r *http.Request, p *person, m me, a askable, prob gen.Problem, f ui.AgentRunForm) {
	f.Refusal = explainIn(i18n.AgentRunProblems, i18n.AgentRunAskRefused, prob, m)
	switch prob.Code {
	case "agents.invalid_parameters":
		f.Errors = a.errorsOf(prob.Errors)
		agentRunInvoiceRefused(prob, &f)
	case "identity.permission_missing":
		f.Detail = prob.Detail.Or("")
	case "agents.run_in_progress":
		f.Queued = s.agentRunQueued(r.Context(), m, a.name)
	case "agents.ai_disabled":
		if m.may(permAgentAdminPolicyRead) {
			f.Policy = ui.AIPolicyPath
		}
	}
	s.showAgentRunForm(w, r, p, m, int(prob.Status), a, f)
}

// agentRunInvoiceRefused says why the exceptions agent does not look into
// the invoice as the refusal itself, a person having come from the
// invoice's page rather than typed its id, with the way back to it.
func agentRunInvoiceRefused(prob gen.Problem, f *ui.AgentRunForm) {
	field := ui.FieldAgentRunParam + runInvoice
	for _, fe := range prob.Errors {
		if why, ok := agentRunInvoiceSaid[fe.Code]; ok && fe.Field == field {
			f.Refusal.Message = why
			if fe.Code != "unknown" {
				f.Invoice = ui.InvoicesPath + "/" + url.PathEscape(f.Values[field])
			}
		}
	}
}

// agentRunAsked is where a run asked for is shown: its page, by the
// Operation's resource (/v1/agent-runs/{id}); the runs' list should the
// resource name none.
func agentRunAsked(op gen.Operation) string {
	id, err := uuid.Parse(strings.TrimPrefix(op.Resource.Value, "/v1/agent-runs/"))
	if err != nil {
		return ui.AgentRunsPath
	}
	return ui.AgentRunPath(id.String()) + "?done=asked"
}

// agentRunQueued is the page of the agent's run already queued, for a
// person who may read runs; "" when the API gives none (it ended
// meanwhile) or does not answer, which the refusal says without the link.
func (s *Server) agentRunQueued(ctx context.Context, m me, agent string) string {
	if !m.may(permReadRecommendations) {
		return ""
	}
	res, err := s.API.ListAgentRuns(ctx, gen.ListAgentRunsParams{Agent: gen.NewOptString(agent), Status: gen.NewOptString("queued"),
		PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.AgentRunPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the queued run of an agent was not found to link", unanswered("listAgentRuns", res, err)...)
		return ""
	}
	if len(page.Items) == 0 {
		return ""
	}
	return ui.AgentRunPath(page.Items[0].ID.String())
}
