package web

import "net/http"

// Outbound deliveries: the list, a delivery with its picking, goods issue
// (whole or partial), reversal, short close, cancellation, trade compliance
// release and proof of delivery, and the form that delivers a sales order from
// stock (batch 120, lane outbound; ADR-0052 §2, ADR-0083, ADR-0085). This file
// is the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// outboundRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) outboundRoutes(route func(string, http.HandlerFunc)) {}

// outboundScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var outboundScreens = map[string][]Operation{}
