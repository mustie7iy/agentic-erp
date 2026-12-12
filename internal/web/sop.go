package web

import "net/http"

// Sales and operations planning: the plans, one with its lines, its form,
// fixing and submission for approval (batch 120, lane sop; ADR-0052 §2,
// ADR-0084, ADR-0085). This file is the lane's: its handlers, its routes and
// its inventory. routes.go and operations.go already call both and need no
// further change.

// sopRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) sopRoutes(route func(string, http.HandlerFunc)) {}

// sopScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var sopScreens = map[string][]Operation{}
