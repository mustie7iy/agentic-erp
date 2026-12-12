package web

import "net/http"

// Valuation: the materials' valuations, one with its revaluations and
// documents, its price change and change, and the form of a new one (batch 120,
// lane valuation; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's:
// its handlers, its routes and its inventory. routes.go and operations.go
// already call both and need no further change.

// valuationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) valuationRoutes(route func(string, http.HandlerFunc)) {}

// valuationScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var valuationScreens = map[string][]Operation{}
