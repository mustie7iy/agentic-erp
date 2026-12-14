package web

import "net/http"

// Number ranges (list, page), configuration versions (list, page, the
// document by section, read only), custom fields' schemas and country packs
// (list, read only: applyCountryPack is not offered) (batch 123, lane
// numbering; ADR-0004, ADR-0046, ADR-0048, ADR-0085). Every operation is a
// read. This file is the lane's: its handlers, its routes and its
// inventory. routes.go and operations.go already call both and need no
// further change.

// numberingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) numberingRoutes(route func(string, http.HandlerFunc)) {}

// numberingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var numberingScreens = map[string][]Operation{}
