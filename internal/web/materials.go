package web

import "net/http"

// Materials: the list, a material with its plants, units, stock, valuation,
// planning and changes, and the material changes waiting or decided (batch 120,
// lane materials; ADR-0052 §2, ADR-0082, ADR-0085). This file is the lane's:
// its handlers, its routes and its inventory. routes.go and operations.go
// already call both and need no further change.

// materialRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) materialRoutes(route func(string, http.HandlerFunc)) {}

// materialScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var materialScreens = map[string][]Operation{}
