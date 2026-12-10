package web

import "net/http"

// Suppliers: the list, a supplier with its bank accounts and changes, and a new supplier (batch 117, lane suppliers; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// supplierRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) supplierRoutes(route func(string, http.HandlerFunc)) {}

// supplierScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var supplierScreens = map[string][]Operation{}
