package web

import "net/http"

// The purchase order's form: a new order and a draft's change, its lines edited with their lookups (batch 118, lane orderform; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// orderFormRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) orderFormRoutes(route func(string, http.HandlerFunc)) {}

// orderFormScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var orderFormScreens = map[string][]Operation{}
