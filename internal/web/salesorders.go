package web

import "net/http"

// Sales orders: the list, an order with its changes, deliveries, credit
// exposure and billing documents, its confirmation, cancellation and delivery,
// the release and rejection of its credit block, and the credit block worklist
// (batch 119, lane salesorders; ADR-0052 §2, ADR-0085). This file is the
// lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// salesOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) salesOrderRoutes(route func(string, http.HandlerFunc)) {}

// salesOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var salesOrderScreens = map[string][]Operation{}
