package web

import "net/http"

// Roles (list, new, a role's page with its permissions valid today and its
// holders, edit), their permission grants (new, end) and
// segregation-of-duties rules (list, new, page, end) (batch 123, lane
// roles; ADR-0010, ADR-0085). Every write is x-agent:false: human-only.
// There is no permission catalog in the API: a grant's code is typed and
// the API refuses an unknown one (identity.unknown_permission). Its names
// begin with AccessRole or SodRule: Role… are the consolidation's fields
// and roleHolder the approvals'. This file is the lane's: its handlers, its
// routes and its inventory. routes.go and operations.go already call both
// and need no further change.

// roleRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) roleRoutes(route func(string, http.HandlerFunc)) {}

// accessRoleScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var accessRoleScreens = map[string][]Operation{}
