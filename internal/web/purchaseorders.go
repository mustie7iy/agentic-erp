package web

import "net/http"

// Purchase orders: the list, an order with its receipts, down payment requests and changes, its release, closing and cancellation, its match of ordered, received and invoiced, and its document's download (batch 118, lane orders; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// purchaseOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) purchaseOrderRoutes(route func(string, http.HandlerFunc)) {}

// purchaseOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var purchaseOrderScreens = map[string][]Operation{}
