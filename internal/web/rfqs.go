package web

import "net/http"

// Requests for quotation: the list, a request with its quotations and their comparison, its form, its publication, closing, cancellation and award (batch 118, lane rfqs; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// rfqRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) rfqRoutes(route func(string, http.HandlerFunc)) {}

// rfqScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var rfqScreens = map[string][]Operation{}
