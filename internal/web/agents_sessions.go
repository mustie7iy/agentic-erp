package web

import (
	"encoding/json"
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

// The agent sessions' list and a session's page (ADR-0036): a session is
// an agent's work through the API, its tool calls in order and the
// recommendations it made. The page reads the session, the first page of
// its tool calls (or the page the address names) and of its
// recommendations: with getCurrentPrincipal and the names four or five
// calls. Nothing here changes anything: agents start, record and end
// their sessions themselves.

// The sessions' status tabs in order, every status first (the list's
// default), and their words.
var (
	agentAdminSessionViews    = []string{"", "running", "completed", "failed", "refused"}
	agentAdminSessionStatuses = map[string]i18n.Key{"running": i18n.AgentAdminStatusRunning, "completed": i18n.AgentAdminStatusCompleted,
		"failed": i18n.AgentAdminStatusFailed, "refused": i18n.AgentAdminStatusRefused}
)

// agentAdminInputMax is the most of a tool call's input a page shows: the
// gateway keeps it minimized, but an agent may give a long one.
const agentAdminInputMax = 300

// agentAdminSessionList is every agent's sessions, or one agent's, newest
// first, by status.
func (s *Server) agentAdminSessionList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	asked := q.Get(ui.FieldStatus)
	l := ui.AgentAdminSessionList{Tabs: statusTabsOf(ui.AgentSessionsFor, q, agentAdminSessionViews, agentAdminSessionStatuses, i18n.AgentAdminTabAll),
		Status: asked, Agent: strings.TrimSpace(q.Get(ui.FieldAgentAdminAgent)), Invalid: !slices.Contains(agentAdminSessionViews, asked)}
	params := gen.ListAgentSessionsParams{PageSize: gen.NewOptInt32(agentAdminPageSize)}
	setString(&params.Status, asked)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	var agent []uuid.UUID
	if l.Agent != "" {
		id, err := uuid.Parse(l.Agent)
		l.Invalid = l.Invalid || err != nil
		params.AgentID, agent = gen.NewOptUUID(id), []uuid.UUID{id}
	}
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListAgentSessions(ctx, params)
		page, ok := res.(*gen.AgentSessionPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listAgentSessions", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.AgentAdminProblems, i18n.AgentAdminSessionsRefused, prob, m), int(prob.Status)
		} else {
			for _, v := range page.Items {
				agent = append(agent, v.AgentID)
			}
			names := s.names(ctx, p, agent)
			l.Rows, l.More = agentAdminSessionRows(page.Items, names), nextList(ui.AgentSessionsFor, q, page.NextPageToken)
			if l.Agent != "" {
				l.AgentName = names[agent[0]]
			}
		}
	}
	s.render(w, r, status, ui.AgentSessions(s.page(i18n.AgentAdminNav, ui.AgentSessionsPath, p, m), l))
}

// agentAdminSessionRows are a page of sessions as the list shows them.
func agentAdminSessionRows(items []gen.AgentSession, names map[uuid.UUID]ui.Name) []ui.AgentAdminSessionRow {
	out := make([]ui.AgentAdminSessionRow, 0, len(items))
	for _, v := range items {
		out = append(out, ui.AgentAdminSessionRow{Path: ui.AgentSessionPath(v.ID.String()), Purpose: v.Purpose, Model: v.Model, Status: v.Status,
			Agent: names[v.AgentID], InputTokens: v.InputTokens, OutputTokens: v.OutputTokens, Cost: agentAdminMoney(v.Cost), Started: v.StartedAt,
			Ended: instantOf(v.EndedAt)})
	}
	return out
}

// agentAdminSessionDocument is a session's page.
func (s *Server) agentAdminSessionDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := s.API.GetAgentSession(ctx, gen.GetAgentSessionParams{ID: id})
	got, ok := res.(*gen.GetAgentSessionOKHeaders)
	if !ok {
		s.agentAdminUnread(w, r, p, m, "getAgentSession", res, err, i18n.AgentAdminSessionRefused, ui.AgentSessionsPath)
		return
	}
	v := got.Response
	d := ui.AgentAdminSessionPage{ID: v.ID.String(), Purpose: v.Purpose, Model: v.Model, Status: v.Status, InputTokens: v.InputTokens,
		OutputTokens: v.OutputTokens, Cost: agentAdminMoney(v.Cost), Started: v.StartedAt, Updated: v.UpdatedAt, Ended: instantOf(v.EndedAt),
		AgentSessions: ui.AgentSessionsFor(url.Values{ui.FieldAgentAdminAgent: {v.AgentID.String()}}), Audit: auditLink(m, v.ID),
		RecsAll: ui.RecommendationsFor(url.Values{ui.FieldAgentAdminSession: {v.ID.String()}, ui.FieldAgentAdminOutcome: {ui.AgentAdminAll}})}
	if !s.agentAdminCalls(w, r, p, m, v.ID, &d) {
		return
	}
	recs, ok := s.agentAdminSessionRecs(w, r, p, m, v.ID, &d)
	if !ok {
		return
	}
	names := s.names(ctx, p, agentAdminAgents(recs, v.AgentID))
	d.Agent, d.Recs = names[v.AgentID], agentAdminRecRows(recs, names)
	s.render(w, r, http.StatusOK, ui.AgentSessionDocument(s.page(i18n.AgentAdminSessionTitle, ui.AgentSessionsPath, p, m), d))
}

// agentAdminCalls reads a page of the session's tool calls, the first or
// the one the address names; ok is false when the answer is already
// written, a refusal shown in their place.
func (s *Server) agentAdminCalls(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, d *ui.AgentAdminSessionPage) bool {
	q := r.URL.Query()
	params := gen.ListAgentToolCallsParams{ID: id, PageSize: gen.NewOptInt32(agentAdminPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldAgentAdminCalls))
	res, err := s.API.ListAgentToolCalls(r.Context(), params)
	page, ok := res.(*gen.AgentToolCallPage)
	if !ok {
		d.CallsRefusal, ok = s.inPlace(w, r, p, m, i18n.AgentAdminProblems, "listAgentToolCalls", res, err, i18n.AgentAdminCallsRefused,
			"calls-refusal")
		return ok
	}
	for _, c := range page.Items {
		d.Calls = append(d.Calls, ui.AgentAdminToolCall{Seq: c.Seq, Tool: c.Tool, Input: agentAdminInput(c.Input), Result: c.ResultSummary.Or(""),
			Failed: c.IsError, At: c.CalledAt})
	}
	if next := page.NextPageToken.Or(""); next != "" {
		d.CallsMore = ui.AgentSessionPath(id.String()) + "?" + url.Values{ui.FieldAgentAdminCalls: {next}}.Encode()
	}
	return true
}

// agentAdminSessionRecs reads the first page of the session's
// recommendations; ok is false when the answer is already written, a
// refusal shown in their place.
func (s *Server) agentAdminSessionRecs(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID,
	d *ui.AgentAdminSessionPage) ([]gen.Recommendation, bool) {
	res, err := s.API.ListRecommendations(r.Context(), gen.ListRecommendationsParams{SessionID: gen.NewOptUUID(id),
		PageSize: gen.NewOptInt32(agentAdminPageSize)})
	page, ok := res.(*gen.RecommendationPage)
	if !ok {
		d.RecsRefusal, ok = s.inPlace(w, r, p, m, i18n.AgentAdminProblems, "listRecommendations", res, err, i18n.AgentAdminRecsRefused,
			"recs-refusal")
		return nil, ok
	}
	return page.Items, true
}

// agentAdminInput is a tool call's input as the API recorded it, its
// fields in order of name, cut short past agentAdminInputMax characters.
func agentAdminInput(in gen.AgentToolCallInput) string {
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range in {
			if !yield(k) {
				return
			}
		}
	})
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(k) // a string always marshals
		b.Write(name)
		b.WriteByte(':')
		b.Write(in[k])
	}
	b.WriteByte('}')
	text := b.String()
	if utf8.RuneCountInString(text) <= agentAdminInputMax {
		return text
	}
	return string([]rune(text)[:agentAdminInputMax]) + "…"
}

// agentAdminUnread answers a session or a recommendation the API did not
// give: not found, or its refusal on a page of its own leading back to its
// list (the API down is already answered).
func (s *Server) agentAdminUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title i18n.Key,
	back string) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	why := explainIn(i18n.AgentAdminProblems, title, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, back, p, m), title, back, i18n.AgentAdminBack, *why))
}
