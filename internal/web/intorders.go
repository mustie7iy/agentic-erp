package web

import "net/http"

// Internal orders: the list, an order's page with its budget, settlement rule
// and balances, and its writes (new, release, close, budget, supplement or
// return, transfer, settlement rule) (batch 121, lane intorders; ADR-0064,
// ADR-0085). Its names begin with IntOrder: order… are Purchasing's and
// Sales'. This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further change.

// intOrderRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) intOrderRoutes(route func(string, http.HandlerFunc)) {}

// intOrderScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var intOrderScreens = map[string][]Operation{}
