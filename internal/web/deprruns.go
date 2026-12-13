package web

import "net/http"

// Depreciation runs (preview, start, the run's page), the asset history
// sheet and the assets' order expenses (batch 122, lane deprruns;
// ADR-0057, ADR-0085). A run posts depreciation for the period in every
// ledger. This file is the lane's: its handlers, its routes and its
// inventory. routes.go and operations.go already call both and need no
// further change.

// deprRunRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) deprRunRoutes(route func(string, http.HandlerFunc)) {}

// deprRunScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var deprRunScreens = map[string][]Operation{}
