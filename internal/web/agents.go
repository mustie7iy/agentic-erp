package web

import "net/http"

// Agent sessions with their tool calls and recommendations, the
// recommendations' list and page, and the tenant's AI policy with its usage
// of the month (batch 123, lane agents; ADR-0036, ADR-0072, ADR-0085).
// getAiPolicy, getAiUsage and updateAiPolicy are x-agent:false: human-only.
// decideRecommendation stays on the invoice's page. Its names begin with
// AgentAdmin: ui's Agent and AgentMade fields and the keys agent. exist.
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further change.

// agentRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) agentRoutes(route func(string, http.HandlerFunc)) {}

// agentAdminScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var agentAdminScreens = map[string][]Operation{}
