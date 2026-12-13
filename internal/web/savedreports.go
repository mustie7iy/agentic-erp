package web

import "net/http"

// Saved reports (list, new, page with runs and shares, run, schedule,
// share, remove) and their runs with the CSV of a run (batch 122, lane
// savedreports; ADR-0044, ADR-0076, ADR-0085). Its names begin with
// SavedRep: Report… are Finance's reports (reports.go). This file is the
// lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// savedReportRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) savedReportRoutes(route func(string, http.HandlerFunc)) {}

// savedRepScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var savedRepScreens = map[string][]Operation{}
