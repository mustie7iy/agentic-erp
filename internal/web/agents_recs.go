package web

import (
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The recommendations' list and a recommendation's page (ADR-0036,
// ADR-0052 §7): what agents recommended on the tenant's objects and what
// people decided. Agents recommend; people decide, on the object's own
// page (an invoice's), to which this page leads, or, for a count proposal,
// here (countproposal.go).

// The recommendations' outcome tabs in order, the open ones first (the
// list's default), and their words; agentAdminObjectMax is the longest
// kind of object the filter takes.
var (
	agentAdminRecViews  = []string{"open", "accepted", "overridden", "ignored", ui.AgentAdminAll}
	agentAdminRecLabels = []i18n.Key{i18n.RecOpen, i18n.RecAccepted, i18n.RecOverridden, i18n.RecIgnored, i18n.AgentAdminTabAll}
)

const agentAdminObjectMax = 100

// agentAdminRecList is the recommendations by outcome, newest first: of
// one kind of object, or one session's, when the address asks.
func (s *Server) agentAdminRecList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.AgentAdminRecList{Outcome: q.Get(ui.FieldAgentAdminOutcome), ObjectType: strings.TrimSpace(q.Get(ui.FieldAgentAdminObjectType))}
	if l.Outcome == "" {
		l.Outcome = agentAdminRecViews[0]
	}
	for i, v := range agentAdminRecViews {
		l.Tabs = append(l.Tabs, ui.StatusTab{Label: agentAdminRecLabels[i], Path: ui.RecommendationsFor(with(q, ui.FieldAgentAdminOutcome, v)),
			Current: v == l.Outcome})
	}
	params := gen.ListRecommendationsParams{PageSize: gen.NewOptInt32(agentAdminPageSize)}
	if l.Outcome != ui.AgentAdminAll {
		params.Outcome = gen.NewOptString(l.Outcome)
	}
	setString(&params.ObjectType, l.ObjectType)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	l.Invalid = !slices.Contains(agentAdminRecViews, l.Outcome) || utf8.RuneCountInString(l.ObjectType) > agentAdminObjectMax
	if session := q.Get(ui.FieldAgentAdminSession); session != "" {
		id, err := uuid.Parse(session)
		l.Invalid, params.SessionID = l.Invalid || err != nil, gen.NewOptUUID(id)
	}
	status := http.StatusOK
	if l.Invalid {
		status = http.StatusBadRequest
	} else {
		res, err := s.API.ListRecommendations(ctx, params)
		page, ok := res.(*gen.RecommendationPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listRecommendations", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.AgentAdminProblems, i18n.AgentAdminRecsRefused, prob, m), int(prob.Status)
		} else {
			l.Rows = agentAdminRecRows(page.Items, s.names(ctx, p, agentAdminAgents(page.Items)))
			l.More = nextList(ui.RecommendationsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.Recommendations(s.page(i18n.AgentAdminNavRecommendations, ui.RecommendationsPath, p, m), l))
}

// agentAdminRecDocument is a recommendation's page: its object's page
// linked for a person who may open it, and, while it is open, the way to
// decide it where the workspace decides it, for a person who may.
func (s *Server) agentAdminRecDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRecommendation(w, r, p, m, id, http.StatusOK, typed{}, nil)
}

// showRecommendation reads the recommendation and renders its page with
// status: a count proposal's materials and its decision, holding what was
// typed, and the API's refusal of the decision sent.
func (s *Server) showRecommendation(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t typed, refused *ui.Refusal) {
	res, err := s.API.GetRecommendation(r.Context(), gen.GetRecommendationParams{ID: id})
	got, ok := res.(*gen.GetRecommendationOKHeaders)
	if !ok {
		s.agentAdminUnread(w, r, p, m, "getRecommendation", res, err, i18n.AgentAdminRecRefused, ui.RecommendationsPath)
		return
	}
	v := got.Response
	ids := []uuid.UUID{v.AgentID}
	if by, ok := v.DecidedBy.Get(); ok {
		ids = append(ids, by)
	}
	names := s.names(r.Context(), p, ids)
	d := ui.AgentAdminRecPage{Count: s.countProposal(r, p, m, got, t, refused), ID: v.ID.String(), ObjectID: v.ObjectID.String(), Session: ui.AgentSessionPath(v.SessionID.String()),
		Content: v.Content, ObjectType: agentAdminObjectType(v.ObjectType), Kind: labelOf(recommendationKinds, v.Kind),
		Outcome: labelOf(recommendationOutcomes, v.Outcome.Or("")), Agent: names[v.AgentID], DecidedBy: names[v.DecidedBy.Value],
		Decided: v.Outcome.Set, Created: v.CreatedAt, Updated: v.UpdatedAt, Audit: auditLink(m, v.ID)}
	if o, known := agentAdminObjects[v.ObjectType]; known && m.may(o.needs) {
		d.Object = o.path(d.ObjectID)
		if o.decide && !d.Decided && m.may(permDecideRecommendations) {
			d.Decide = d.Object
		}
	}
	s.render(w, r, status, ui.RecommendationDocument(s.page(i18n.AgentAdminRecTitle, ui.RecommendationsPath, p, m), d))
}
