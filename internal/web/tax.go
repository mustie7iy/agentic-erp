package web

import "net/http"

// Tax: the registrations with their periods, a return's draft and the returns (batch 117, lane tax; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// taxRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) taxRoutes(route func(string, http.HandlerFunc)) {}

// taxScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var taxScreens = map[string][]Operation{}
