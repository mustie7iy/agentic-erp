package web

import "net/http"

// Webhook subscriptions (list, new, page with deliveries, edit, pause,
// resume, ping, replay, delete, rotate the signing key) and a delivery's
// page with its redelivery (batch 123, lane webhooks; ADR-0041, ADR-0085).
// Every write is x-agent:false: human-only. The signing key is in create's
// and rotate's answers only and is drawn on that POST's own page, never in
// an address, a cookie, a log line or a test's failure message. Its names
// begin with Hook and never hold "secret", "token", "pass", "pw" or "cred"
// (gosec G101). This file is the lane's: its handlers, its routes and its
// inventory. routes.go and operations.go already call both and need no
// further change.

// webhookRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) webhookRoutes(route func(string, http.HandlerFunc)) {}

// hookScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var hookScreens = map[string][]Operation{}
