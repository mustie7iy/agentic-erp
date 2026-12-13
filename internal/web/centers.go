package web

import "net/http"

// Cost centers: the list, a cost center's page with its hierarchy paths and
// pending changes, and its requests (new, texts, validity, lock, move), each
// but the texts a center change that waits in Approvals (batch 121, lane
// centers; ADR-0050, ADR-0085). This file is the lane's: its handlers, its
// routes and its inventory. routes.go and operations.go already call both and
// need no further change.

// centerRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) centerRoutes(route func(string, http.HandlerFunc)) {}

// centerScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var centerScreens = map[string][]Operation{}
