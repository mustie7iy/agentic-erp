package web

import "net/http"

// Configuration change requests (list by status, new from the active
// version, page with its findings and simulation, edit, simulate, submit,
// withdraw, activate) and regression suites (list, new, page) (batch 123,
// lane changereqs; ADR-0009, ADR-0048, ADR-0085). The configuration drives
// posting, tax and approval limits: activateChangeRequest is x-agent:false,
// human-only, and a danger form. The stem is never config… (config*.go in
// internal/web is guarded); approval_object.go's changeRequestSummary is
// called, never copied. This file is the lane's: its handlers, its routes
// and its inventory. routes.go and operations.go already call both and need
// no further change.

// changeReqRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) changeReqRoutes(route func(string, http.HandlerFunc)) {}

// changeReqScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var changeReqScreens = map[string][]Operation{}
