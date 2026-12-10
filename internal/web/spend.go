package web

import "net/http"

// Purchasing's analysis: the spend by supplier and month, under and off contract, and the suppliers' delivery performance (batch 118, lane spend; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// spendRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) spendRoutes(route func(string, http.HandlerFunc)) {}

// spendScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var spendScreens = map[string][]Operation{}
