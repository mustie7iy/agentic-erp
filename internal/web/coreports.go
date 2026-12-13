package web

import "net/http"

// Management reporting: plan/actual and plan comparison by cost or profit
// center (and by account), center balances, the margin and profitability
// reports, all reads behind one filter bar (batch 121, lane coreports;
// ADR-0050, ADR-0075, ADR-0085). Amounts are the API's, never summed across
// currencies. This file is the lane's: its handlers, its routes and its
// inventory. routes.go and operations.go already call both and need no further
// change.

// coReportRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) coReportRoutes(route func(string, http.HandlerFunc)) {}

// coReportScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var coReportScreens = map[string][]Operation{}
