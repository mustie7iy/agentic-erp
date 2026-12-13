package web

import "net/http"

// Metric watchers (list, new, page with alerts, evaluate, pause, snooze,
// resume, remove) and their alerts (list, page, acknowledge) (batch 122,
// lane metrics; ADR-0077, ADR-0085). This file is the lane's: its
// handlers, its routes and its inventory. routes.go and operations.go
// already call both and need no further change.

// metricRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) metricRoutes(route func(string, http.HandlerFunc)) {}

// metricScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var metricScreens = map[string][]Operation{}
