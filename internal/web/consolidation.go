package web

import "net/http"

// Consolidation: the group's runs, a run with its balances and entries, the intercompany differences and the consolidated statements (batch 117, lane consolidation; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// consolidationRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) consolidationRoutes(route func(string, http.HandlerFunc)) {}

// consolidationScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var consolidationScreens = map[string][]Operation{}
