package web

import "net/http"

// Allocation cycles (assessment and distribution), their runs and reversals,
// and statistical key figures with their postings (batch 121, lane
// allocations; ADR-0064, ADR-0085). A run posts to the ledger. This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// allocationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) allocationRoutes(route func(string, http.HandlerFunc)) {}

// allocScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var allocScreens = map[string][]Operation{}
