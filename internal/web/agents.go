package web

import (
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Agent sessions with their tool calls and recommendations, the
// recommendations' list and page, and the tenant's AI policy with its usage
// of the month (batch 123, lane agents; ADR-0036, ADR-0072, ADR-0085).
// getAiPolicy, getAiUsage and updateAiPolicy are x-agent:false: human-only.
// decideRecommendation is on the invoice's page and, for a count proposal,
// on the recommendation's own (countproposal.go). Its names begin with
// AgentAdmin: ui's Agent and AgentMade fields and the keys agent. exist.
// This file is the lane's: its routes, its inventory and what its pages
// share; the sessions are in agents_sessions.go, the recommendations in
// agents_recs.go, the policy's page in agents_policy.go and its form in
// agents_policyform.go. routes.go and operations.go already call both and
// need no further change.
//
// The sessions and the recommendations are read by agents.session.read,
// operations.go's permReadRecommendations; the policy and the usage by
// agents.ai_policy.read, its change by agents.ai_policy.manage. Every
// figure (tokens, calls, costs, the cap) is the API's, shown as it wrote
// it: the workspace adds and compares none.

// The permissions the lane's screens hide by besides
// permReadRecommendations, each the x-permission of the operations it
// stands for.
const (
	permAgentAdminPolicyRead   = "agents.ai_policy.read"
	permAgentAdminPolicyManage = "agents.ai_policy.manage"
)

// agentAdminPageSize is how many sessions, tool calls or recommendations
// a page shows.
const agentAdminPageSize = 25

// The lane's operations: the reads of a session, its tool calls, the
// recommendations and one of them, and the policy's read, usage and change
// (the last three people's alone).
var (
	opAgentAdminSession = Operation{ID: "getAgentSession", HiddenBy: permReadRecommendations}
	opAgentAdminCalls   = Operation{ID: "listAgentToolCalls", HiddenBy: permReadRecommendations}
	opAgentAdminRecs    = Operation{ID: "listRecommendations", HiddenBy: permReadRecommendations}
	opAgentAdminRec     = Operation{ID: "getRecommendation", HiddenBy: permReadRecommendations}
	opAgentAdminPolicy  = Operation{ID: "getAiPolicy", HiddenBy: permAgentAdminPolicyRead, HumanOnly: true}
	opAgentAdminUsage   = Operation{ID: "getAiUsage", HiddenBy: permAgentAdminPolicyRead, HumanOnly: true}
	opAgentAdminUpdate  = Operation{ID: "updateAiPolicy", HiddenBy: permAgentAdminPolicyManage, HumanOnly: true}
)

// agentRoutes routes the lane's pages; routes.go's screenRoutes calls it.
func (s *Server) agentRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.AgentSessionsPath, s.signedIn(s.agentAdminSessionList))
	route("GET "+ui.AgentSessionsPath+"/{id}", s.signedIn(s.agentAdminSessionDocument))
	route("GET "+ui.RecommendationsPath, s.signedIn(s.agentAdminRecList))
	route("GET "+ui.RecommendationsPath+"/{id}", s.signedIn(s.agentAdminRecDocument))
	route("POST "+ui.RecommendationsPath+"/{id}/decide", s.signedIn(s.csrf(s.countProposalDecide)))
	route("GET "+ui.AIPolicyPath, s.signedIn(s.agentAdminPolicy))
	route("GET "+ui.AIPolicyEditPath, s.signedIn(s.agentAdminPolicyEdit))
	route("POST "+ui.AIPolicyEditPath, s.signedIn(s.csrf(s.agentAdminPolicySave)))
	// The runs people ask agents for (batch 129, agentruns.go).
	s.agentRunRoutes(route)
}

// agentAdminScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var agentAdminScreens = map[string][]Operation{
	"GET /agent-sessions":       {opMe, {ID: "listAgentSessions", HiddenBy: permReadRecommendations}, opNames},
	"GET /agent-sessions/{id}":  {opMe, opAgentAdminSession, opAgentAdminCalls, opAgentAdminRecs, opNames},
	"GET /recommendations":      {opMe, opAgentAdminRecs, opNames},
	"GET /recommendations/{id}": {opMe, opAgentAdminRec, opNames, opCountMaterials},
	"POST /recommendations/{id}/decide": {{ID: "decideRecommendation", HiddenBy: permDecideRecommendations, HumanOnly: true}, opMe, opAgentAdminRec,
		opNames, opCountMaterials},
	"GET /ai-policy":       {opMe, opAgentAdminPolicy, opAgentAdminUsage, opNames},
	"GET /ai-policy/edit":  {opMe, opAgentAdminPolicy},
	"POST /ai-policy/edit": {opAgentAdminUpdate, opMe, opAgentAdminPolicy},
}

// agentAdminObjects are the kinds of object agents recommend on whose
// page the workspace has: its words, its page by the object's id, the
// permission that page asks for, and whether a recommendation on it is
// decided there (decideRecommendation, on the invoice's page alone; a
// count proposal is decided on its own page, countproposal.go).
var agentAdminObjects = map[string]struct {
	label  i18n.Key
	path   func(string) string
	needs  string
	decide bool
}{
	countPlantObject:   {i18n.InvCountPlant, ui.OrgUnitPath, permReadCompanies, false},
	"supplier_invoice": {i18n.AgentAdminObjectInvoice, func(id string) string { return ui.InvoicesPath + "/" + id }, permReadInvoices, true},
	"change_request":   {i18n.AgentAdminObjectChange, ui.ChangeRequestPath, permReadConfig, false},
	"purchase_order":   {i18n.AgentAdminObjectOrder, ui.PurchaseOrderPath, permReadOrders, false},
	"business_partner": {i18n.AgentAdminObjectPartner, ui.CustomerPath, permReadSuppliers, false},
}

// agentAdminSupplierKinds are what an agent recommends on a business
// partner as a supplier (the savings agent); any other kind is about it as
// a customer (the collections and credit agents), whose page it leads to.
var agentAdminSupplierKinds = []string{"bring_under_contract", "consolidate_suppliers", "use_contract_price"}

// agentAdminObjectPath is the page of the object a recommendation is on, ""
// where the workspace has none or the person may not open it.
func agentAdminObjectPath(m me, rc gen.Recommendation) string {
	o, known := agentAdminObjects[rc.ObjectType]
	switch {
	case !known || !m.may(o.needs):
		return ""
	case rc.ObjectType == "business_partner" && slices.Contains(agentAdminSupplierKinds, rc.Kind):
		return ui.SupplierPagePath(rc.ObjectID.String())
	}
	return o.path(rc.ObjectID.String())
}

// agentAdminObjectType is a kind of object in its words, as the API wrote
// it where the workspace has none.
func agentAdminObjectType(t string) ui.Label {
	return ui.Label{Key: agentAdminObjects[t].label, Raw: t}
}

// agentAdminRecRows are a page of recommendations as a list shows them,
// each agent named.
func agentAdminRecRows(items []gen.Recommendation, names map[uuid.UUID]ui.Name) []ui.AgentAdminRecRow {
	out := make([]ui.AgentAdminRecRow, 0, len(items))
	for _, rc := range items {
		out = append(out, ui.AgentAdminRecRow{Path: ui.RecommendationPath(rc.ID.String()), ObjectType: agentAdminObjectType(rc.ObjectType),
			Kind: labelOf(recommendationKinds, rc.Kind), Outcome: labelOf(recommendationOutcomes, rc.Outcome.Or("")), Content: recommendationText(rc),
			Agent: names[rc.AgentID], Created: rc.CreatedAt})
	}
	return out
}

// agentAdminAgents are the agents of a page of recommendations after
// more (s.names asks for each once).
func agentAdminAgents(items []gen.Recommendation, more ...uuid.UUID) []uuid.UUID {
	ids := slices.Clone(more)
	for _, rc := range items {
		ids = append(ids, rc.AgentID)
	}
	return ids
}

// agentAdminMoney is an amount the API may leave out, nil without one.
func agentAdminMoney(m gen.OptMoney) *ui.Money {
	if v, ok := m.Get(); ok {
		out := moneyOf(v)
		return &out
	}
	return nil
}
