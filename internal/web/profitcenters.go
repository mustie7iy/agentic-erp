package web

import "net/http"

// Profit centers and segments: their lists, pages and requests (new, texts,
// validity, lock, move, assignment to companies), each but the texts a center
// change that waits in Approvals (batch 121, lane profitcenters; ADR-0050,
// ADR-0085). Its names begin with ProfitCtr: ProfitCenter… are the journal's
// and the invoices' fields. This file is the lane's: its handlers, its routes
// and its inventory. routes.go and operations.go already call both and need no
// further change.

// profitCenterRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) profitCenterRoutes(route func(string, http.HandlerFunc)) {}

// profitCtrScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var profitCtrScreens = map[string][]Operation{}
