package web

import "net/http"

// Physical inventory: the count documents, the counts due, a new count, and a
// count document with its counts, recounts and the posting of its differences
// (batch 120, lane invcounts; ADR-0052 §2, ADR-0082, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// invCountRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) invCountRoutes(route func(string, http.HandlerFunc)) {}

// invCountScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var invCountScreens = map[string][]Operation{}
