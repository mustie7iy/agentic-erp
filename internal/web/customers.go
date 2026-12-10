package web

import "net/http"

// Customers: the list, a customer with its company data, credit exposure,
// credit limits and sales data, the form of a new one, and the form that sets
// its credit limit (batch 119, lane customers; ADR-0052 §2, ADR-0085). This
// file is the lane's: its handlers, its routes and its inventory. routes.go
// and operations.go already call both and need no further change.

// customerRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) customerRoutes(route func(string, http.HandlerFunc)) {}

// customerScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var customerScreens = map[string][]Operation{}
