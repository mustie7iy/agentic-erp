package web

import "net/http"

// Finance master data: the accounts with their balances, the exchange rates and the companies (batch 117, lane masterdata; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// masterdataRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) masterdataRoutes(route func(string, http.HandlerFunc)) {}

// masterdataScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var masterdataScreens = map[string][]Operation{}
