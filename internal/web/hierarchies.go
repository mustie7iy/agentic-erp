package web

import "net/http"

// Standard and alternative hierarchies of cost and profit centers, their
// nodes, and the center changes that wait in Approvals (batch 121, lane
// hierarchies; ADR-0050, ADR-0085). The center change's page is this lane's:
// the centers' pages link to it by ui.CenterChangePath. This file is the
// lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// hierarchyRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) hierarchyRoutes(route func(string, http.HandlerFunc)) {}

// hierScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var hierScreens = map[string][]Operation{}
