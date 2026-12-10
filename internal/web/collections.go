package web

import "net/http"

// Collections: the collection worklist, the dunning runs with their notices,
// confirmation and cancellation, and the dispute cases with their resolution
// and closing (batch 119, lane collections; ADR-0052 §2, ADR-0085). This file
// is the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// collectionRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) collectionRoutes(route func(string, http.HandlerFunc)) {}

// collectionScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var collectionScreens = map[string][]Operation{}
