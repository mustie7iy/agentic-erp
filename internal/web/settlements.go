package web

import "net/http"

// Internal orders' settlement: an order's settlements and their reversal,
// settling one order, and settlement runs (preview, start, page, reverse)
// (batch 121, lane settlements; ADR-0064, ADR-0085). It posts to the ledger.
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further change.

// settlementRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) settlementRoutes(route func(string, http.HandlerFunc)) {}

// settleScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var settleScreens = map[string][]Operation{}
