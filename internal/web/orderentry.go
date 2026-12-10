package web

import "net/http"

// The sales order's form: a new order and an order's change, its lines edited
// with their lookups, and the sales prices with the form of a new one (batch
// 119, lane orderentry; ADR-0052 §2, ADR-0085). This file is the lane's: its
// handlers, its routes and its inventory. routes.go and operations.go already
// call both and need no further change.

// orderEntryRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) orderEntryRoutes(route func(string, http.HandlerFunc)) {}

// orderEntryScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var orderEntryScreens = map[string][]Operation{}
