package web

import "net/http"

// Asset retirements (sale or scrapping) and transfers (to other centers,
// or a share to another asset), each with its page and reversal (batch
// 122, lane assetretire; ADR-0057, ADR-0085). They post to the ledger.
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further
// change.

// assetRetireRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) assetRetireRoutes(route func(string, http.HandlerFunc)) {}

// assetRetScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var assetRetScreens = map[string][]Operation{}
