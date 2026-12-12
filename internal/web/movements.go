package web

import "net/http"

// Stock movements: the material documents, one with its reversal, and the form
// that posts a movement without a purchase order (batch 120, lane movements;
// ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's: its handlers, its
// routes and its inventory. routes.go and operations.go already call both and
// need no further change.

// movementRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) movementRoutes(route func(string, http.HandlerFunc)) {}

// movementScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var movementScreens = map[string][]Operation{}
