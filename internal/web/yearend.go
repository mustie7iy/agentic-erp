package web

import "net/http"

// Year-end: the year closes with their tasks and sign-off, and the balance carry-forwards (batch 117, lane yearend; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// yearEndRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) yearEndRoutes(route func(string, http.HandlerFunc)) {}

// yearEndScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var yearEndScreens = map[string][]Operation{}
