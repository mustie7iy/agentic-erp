package web

import "net/http"

// Lease contracts (list, page with payments and schedule, new, correction,
// activation), lease runs and the lease liability's split (batch 122, lane
// leases; ADR-0073, ADR-0085). Activating and a run post to the ledger.
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further
// change.

// leaseRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) leaseRoutes(route func(string, http.HandlerFunc)) {}

// leaseScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var leaseScreens = map[string][]Operation{}
