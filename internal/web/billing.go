package web

import "net/http"

// Billing documents: the list, a document, the form that bills a sales order,
// its posting and cancellation (batch 119, lane billing; ADR-0052 §2,
// ADR-0085). This file is the lane's: its handlers, its routes and its
// inventory. routes.go and operations.go already call both and need no further
// change.

// billingRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) billingRoutes(route func(string, http.HandlerFunc)) {}

// billingScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var billingScreens = map[string][]Operation{}
