package web

import "net/http"

// Fixed assets: the list, an asset's page with its schedule by ledger and
// year and its movements, the new asset's form, a planned asset's changes
// and its cancellation (batch 122, lane fixedassets; ADR-0057, ADR-0085).
// Its names begin with FixedAsset: the stem is never assets (assets.go is
// the static files', a guarded file). This file is the lane's: its
// handlers, its routes and its inventory. routes.go and operations.go
// already call both and need no further change.

// fixedAssetRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) fixedAssetRoutes(route func(string, http.HandlerFunc)) {}

// fixedAssetScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var fixedAssetScreens = map[string][]Operation{}
