package web

import "net/http"

// Customer invoices: the list, an invoice, credit memo or debit memo with its
// e-invoices, its form, its posting and reversal, and its e-invoice's
// rendering and sending (batch 119, lane arinvoices; ADR-0052 §2, ADR-0085).
// This file is the lane's: its handlers, its routes and its inventory.
// routes.go and operations.go already call both and need no further change.

// arInvoiceRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) arInvoiceRoutes(route func(string, http.HandlerFunc)) {}

// arInvoiceScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var arInvoiceScreens = map[string][]Operation{}
