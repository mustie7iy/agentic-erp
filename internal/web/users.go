package web

import "net/http"

// People, agents and services (list by kind and status, new, a principal's
// page with its roles and companies, edit, block), their role assignments
// and company access (new, end) (batch 123, lane users; ADR-0010, ADR-0031,
// ADR-0085). Every write is x-agent:false, so every write route is
// human-only, and identity.access.manage hides it; the API decides every
// permission and the page shows its refusal's code. Its names begin with
// User: principalsOf (invoice.go) and roleHolder exist. People's names are
// listPrincipalNames' as approvals.go reads them, never copied. This file
// is the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// userRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) userRoutes(route func(string, http.HandlerFunc)) {}

// userScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var userScreens = map[string][]Operation{}
