package web

import "net/http"

// Explore: an analytics query over the model's metrics and dimensions
// (table and chart), the documents behind a row, a forecast, and process
// maps with their event log (batch 122, lane explore; ADR-0044, ADR-0080,
// ADR-0085). Amounts are never summed across currencies (PO 2026-11-13);
// spend.go's query helpers are called, never copied. This file is the
// lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// exploreRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) exploreRoutes(route func(string, http.HandlerFunc)) {}

// exploreScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var exploreScreens = map[string][]Operation{}
