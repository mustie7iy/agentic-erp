package web

import "net/http"

// Asset acquisitions, from a line of the asset clearing account or against
// an offset account, their reversal, the clearing items' worklist, and
// impairments (batch 122, lane assetpostings; ADR-0057, ADR-0085). They
// post to the ledger. This file is the lane's: its handlers, its routes and
// its inventory. routes.go and operations.go already call both and need no
// further change.

// assetPostingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) assetPostingRoutes(route func(string, http.HandlerFunc)) {}

// assetPostScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var assetPostScreens = map[string][]Operation{}
