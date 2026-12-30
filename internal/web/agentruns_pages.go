package web

import (
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The agent runs' list and a run's page (lane askscreen; ADR-0086 §1):
// who asked which agent with what, and where the run stands. The person
// who asked cancels a queued run at the version read, with the form's own
// key; refused (another person's run, one no longer queued, a version
// changed meanwhile), the page is read again and drawn as the run now
// stands, with why.

// agentRunList is the runs people asked for, newest first, by status, of
// one agent or of the person alone when the filters say so.
func (s *Server) agentRunList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	asked, agent, by := q.Get(ui.FieldStatus), q.Get(ui.FieldAgentRunAgent), q.Get(ui.FieldAgentRunBy)
	_, known := askableNamed(agent)
	l := ui.AgentRunList{Tabs: statusTabsOf(ui.AgentRunsFor, q, agentRunViews, agentRunStatuses, i18n.AgentRunTabAll), Status: asked,
		Agents: agentRunOptions(agent), Mine: by == ui.AgentRunMine,
		Invalid: !slices.Contains(agentRunViews, asked) || (agent != "" && !known) || (by != "" && by != ui.AgentRunMine)}
	if m.may(permAgentRunRequest) {
		l.New = ui.NewAgentRunFor(url.Values{ui.FieldAgentRunAgent: {agent}})
	}
	params := gen.ListAgentRunsParams{PageSize: gen.NewOptInt32(agentRunPageSize)}
	setString(&params.Status, asked)
	setString(&params.Agent, agent)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	if l.Mine {
		params.RequestedBy = gen.NewOptUUID(m.ID)
	}
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListAgentRuns(r.Context(), params)
		page, isPage := res.(*gen.AgentRunPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listAgentRuns", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.AgentRunProblems, i18n.AgentRunsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = agentRunRows(page.Items), nextList(ui.AgentRunsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.AgentRuns(s.page(i18n.AgentRunsTitle, ui.AgentRunsPath, p, m), l))
}

// agentRunRows are a page of runs as the list shows them: each with its
// parameters as "name=value" by name, who asked as the API names them
// (people alone ask for runs), and the agent that picked it up as the run
// itself names it (claimed_by_name), so the list reads nothing per row.
func agentRunRows(items []gen.AgentRun) []ui.AgentRunRow {
	out := make([]ui.AgentRunRow, 0, len(items))
	for _, v := range items {
		pairs := make([]string, 0, len(v.Parameters))
		for _, name := range slices.Sorted(maps.Keys(v.Parameters)) {
			pairs = append(pairs, name+"="+v.Parameters[name])
		}
		out = append(out, ui.AgentRunRow{Path: ui.AgentRunPath(v.ID.String()), Agent: agentRunAgent(v.Agent), Parameters: strings.Join(pairs, ", "),
			Status: labelOf(agentRunStatuses, v.Status), By: ui.Name{Text: v.RequestedByName}, Asked: v.RequestedAt,
			Runner: agentRunRunner(v), Waiting: v.Status == "queued"})
	}
	return out
}

// agentRunDocument is a run's page.
func (s *Server) agentRunDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showAgentRun(w, r, p, m, id, http.StatusOK, nil)
}

// showAgentRun reads the run and renders its page with status and the
// refusal of what was just asked, its cancellation fresh (its current
// ETag, a new key).
func (s *Server) showAgentRun(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, refused *ui.Refusal) {
	res, err := s.API.GetAgentRun(r.Context(), gen.GetAgentRunParams{ID: id})
	got, ok := res.(*gen.AgentRunHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.AgentRunProblems, docRead{op: "getAgentRun", list: ui.AgentRunsPath, title: i18n.AgentRunRefused,
			heading: i18n.AgentRunRefused, back: i18n.AgentRunBack}, res, err)
		return
	}
	v := got.Response
	a, _ := askableNamed(v.Agent) // an agent the list does not hold has no words: its parameters are shown by name
	d := ui.AgentRunPage{ID: v.ID.String(), Operation: v.OperationID.String(), Agent: agentRunAgent(v.Agent), Lead: a.lead,
		Status: labelOf(agentRunStatuses, v.Status), Queued: v.Status == "queued", By: ui.Name{Text: v.RequestedByName}, Asked: v.RequestedAt,
		Updated: v.UpdatedAt, Cancelled: instantOf(v.CancelledAt), CancelledBy: ui.Name{Text: v.CancelledByName.Or("")},
		AgentRuns: ui.AgentRunsFor(url.Values{ui.FieldAgentRunAgent: {v.Agent}}), Audit: auditLink(m, v.ID),
		Done: agentRunDone[r.URL.Query().Get("done")], Refusal: refused}
	for _, name := range slices.Sorted(maps.Keys(v.Parameters)) {
		p := ui.AgentRunParam{Label: ui.Label{Key: agentRunParamLabels[name], Raw: name}, Value: v.Parameters[name]}
		if v.Agent == exceptionsAgent && name == runInvoice && m.may(permReadInvoices) {
			p.Invoice = ui.InvoicesPath + "/" + url.PathEscape(p.Value)
		}
		d.Params = append(d.Params, p)
	}
	agentRunProgress(v, &d)
	if sid, ok := v.SessionID.Get(); ok && !s.agentRunRecs(w, r, p, m, v, sid, &d) {
		return
	}
	switch {
	case !d.Queued:
		d.Why = i18n.AgentRunNotQueued
	case v.RequestedBy != m.ID:
		d.Why = i18n.AgentRunNotYours
	case !m.may(permAgentRunRequest):
		d.Why = i18n.AgentRunMayNot
	default:
		d.Cancel = &ui.AgentRunAction{Action: ui.AgentRunCancelPath(d.ID), CSRF: p.CSRF, ETag: got.ETag.Or(etag.Format(v.Version)),
			Key: uuid.NewString()}
	}
	s.render(w, r, status, ui.AgentRunDocument(s.page(i18n.AgentRunTitle, ui.AgentRunsPath, p, m), d))
}

// agentRunRunner is the agent that picked the run up, as the run names
// it; nil while none has.
func agentRunRunner(v gen.AgentRun) *ui.Name {
	if !v.ClaimedBy.IsSet() {
		return nil
	}
	return &ui.Name{Text: v.ClaimedByName.Or(""), Agent: true}
}

// agentRunProgress is where the run stands past the queue, as the run
// says it (ADR-0086 S2, S3): the agent that picked it up and when, its
// hold on the run (the lease, judged passed by the API's clock, never the
// workspace's), the session it runs in, when it ended, and why it failed
// or was refused, in words where the workspace has them for the code.
func agentRunProgress(v gen.AgentRun, d *ui.AgentRunPage) {
	d.Runner, d.Claimed, d.Ended = agentRunRunner(v), instantOf(v.ClaimedAt), instantOf(v.EndedAt)
	if until, ok := v.LeaseUntil.Get(); ok {
		d.Lease = &ui.AgentRunLease{Until: until, Passed: v.LeasePassed.Or(false)}
	}
	if sid, ok := v.SessionID.Get(); ok {
		d.Session, d.SessionPath = sid.String(), ui.AgentSessionPath(sid.String())
	}
	if code, ok := v.ReasonCode.Get(); ok {
		d.Reason = &ui.AgentRunReason{Key: agentRunReasons[code], Code: code, Text: v.Reason.Or(""), Refused: v.Status == "refused"}
	}
}

// agentRunRecs reads the first page of the recommendations the run's
// session made, each named by the agent that picked the run up, whose
// session it is, so no name is read; refused, the refusal takes their
// place on the page. ok is false when the answer is already written (the
// API down).
func (s *Server) agentRunRecs(w http.ResponseWriter, r *http.Request, p *person, m me, v gen.AgentRun, sid uuid.UUID, d *ui.AgentRunPage) bool {
	d.RecsAll = ui.RecommendationsFor(url.Values{ui.FieldAgentAdminSession: {sid.String()}, ui.FieldAgentAdminOutcome: {ui.AgentAdminAll}})
	res, err := s.API.ListRecommendations(r.Context(), gen.ListRecommendationsParams{SessionID: gen.NewOptUUID(sid),
		PageSize: gen.NewOptInt32(agentAdminPageSize)})
	page, ok := res.(*gen.RecommendationPage)
	if !ok {
		d.RecsRefusal, ok = s.inPlace(w, r, p, m, i18n.AgentAdminProblems, "listRecommendations", res, err, i18n.AgentRunRecsRefused,
			"agentrun-recs-refusal")
		return ok
	}
	names := map[uuid.UUID]ui.Name{}
	if runner := agentRunRunner(v); runner != nil {
		names[v.ClaimedBy.Value] = *runner
	}
	d.Recs = agentAdminRecRows(page.Items, names)
	return true
}

// agentRunCancel cancels the run (cancelAgentRun) at the version the page
// showed: done, its page says so; refused, the page is drawn as the run
// now stands, with why.
func (s *Server) agentRunCancel(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.AgentRunPath(id.String()), i18n.AgentRunBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.CancelAgentRun(r.Context(), gen.CancelAgentRunParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.agentRunCancelled(w, r, p, m, id, res, err)
}

// agentRunCancelled answers the cancellation: done, the run's page says
// so; refused, the run is read again and drawn as it now stands, with
// why.
func (s *Server) agentRunCancelled(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, res gen.CancelAgentRunRes, err error) {
	if _, done := res.(*gen.CancelAgentRunOKHeaders); done {
		http.Redirect(w, r, ui.AgentRunPath(id.String())+"?done=cancelled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "cancelAgentRun", res, err); show {
		s.showAgentRun(w, r, p, m, id, int(prob.Status), explainIn(i18n.AgentRunProblems, i18n.AgentRunCancelRefused, prob, m))
	}
}
