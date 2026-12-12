package web

import "net/http"

// Stock: what is on hand by material, plant, storage location and stock type,
// and the stock of batches and serial numbers (batch 120, lane stock; ADR-0052
// §2, ADR-0082, ADR-0085). This file is the lane's: its handlers, its routes
// and its inventory. routes.go and operations.go already call both and need no
// further change.

// stockRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) stockRoutes(route func(string, http.HandlerFunc)) {}

// stockScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var stockScreens = map[string][]Operation{}
