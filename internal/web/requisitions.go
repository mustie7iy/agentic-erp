package web

import "net/http"

// Requisitions: the list, a requisition with its approval, its form, its submission and cancellation, and the purchase order made from it (batch 118, lane requisitions; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// requisitionRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) requisitionRoutes(route func(string, http.HandlerFunc)) {}

// requisitionScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var requisitionScreens = map[string][]Operation{}
