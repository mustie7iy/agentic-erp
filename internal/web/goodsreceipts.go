package web

import "net/http"

// Goods receipts: the list, a receipt and its reversal, the receipt and the return against a purchase order (batch 118, lane receipts; ADR-0052 §2, ADR-0085). This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// goodsReceiptRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as
// route("GET "+ui.…Path, s.signedIn(s.…)), a POST inside s.csrf besides
// (TestScreenRoutesAreGuarded).
func (s *Server) goodsReceiptRoutes(route func(string, http.HandlerFunc)) {}

// goodsReceiptScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var goodsReceiptScreens = map[string][]Operation{}
