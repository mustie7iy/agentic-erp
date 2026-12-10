package web

import "net/http"

// A purchase order's changes: the list, a change with its approval, its form, its submission and cancellation (batch 118, lane orderchanges; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// orderChangeRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) orderChangeRoutes(route func(string, http.HandlerFunc)) {}

// orderChangeScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var orderChangeScreens = map[string][]Operation{}
