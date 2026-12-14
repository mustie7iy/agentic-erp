package web

import "net/http"

// Connectors (list by kind, new by kind, page, edit, enable, disable) and
// their WMS, TMS and GTS messages (batch 123, lane connectors; ADR-0017,
// ADR-0085). A connector takes a secret_ref, a reference to the tenant's
// secret store, never a secret's value. Its names begin with Conn:
// connectorJSON and ui.Connector (the e-invoice form's) exist. This file is
// the lane's: its handlers, its routes and its inventory. routes.go and
// operations.go already call both and need no further change.

// connectorRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) connectorRoutes(route func(string, http.HandlerFunc)) {}

// connScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var connScreens = map[string][]Operation{}
