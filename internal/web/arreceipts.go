package web

import "net/http"

// Incoming payments: the list, the unapplied receipts, a payment with its
// applications, the form that applies one to open items, and its reset (batch
// 119, lane receipts; ADR-0052 §2, ADR-0085). This file is the lane's: its
// handlers, its routes and its inventory. routes.go and operations.go already
// call both and need no further change.

// arReceiptRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) arReceiptRoutes(route func(string, http.HandlerFunc)) {}

// arReceiptScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var arReceiptScreens = map[string][]Operation{}
