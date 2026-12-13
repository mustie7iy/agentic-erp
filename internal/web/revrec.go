package web

import "net/http"

// Revenue contracts (list, a confirmed sales order's new contract, page
// with schedule, obligations of a draft, activation) and revenue
// recognition runs (batch 122, lane revrec; ADR-0068, ADR-0085). A run
// posts to the ledger. This file is the lane's: its handlers, its routes
// and its inventory. routes.go and operations.go already call both and
// need no further change.

// revRecRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) revRecRoutes(route func(string, http.HandlerFunc)) {}

// revRecScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var revRecScreens = map[string][]Operation{}
