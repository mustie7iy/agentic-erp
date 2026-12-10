package web

import "net/http"

// Purchase contracts: the list, a contract with its schedule lines and their call-off, its form, its release and termination (batch 118, lane contracts; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// contractRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) contractRoutes(route func(string, http.HandlerFunc)) {}

// contractScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var contractScreens = map[string][]Operation{}
