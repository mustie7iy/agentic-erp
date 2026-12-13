package web

import "net/http"

// Plan versions (plan categories: new, lock, unlock, copy) and plan lines (by
// batch or upload) (batch 121, lane costplans; ADR-0050, ADR-0064, ADR-0085).
// Plan amounts are amounts, not postings. This file is the lane's: its
// handlers, its routes and its inventory. routes.go and operations.go already
// call both and need no further change.

// costPlanRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) costPlanRoutes(route func(string, http.HandlerFunc)) {}

// costPlanScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var costPlanScreens = map[string][]Operation{}
