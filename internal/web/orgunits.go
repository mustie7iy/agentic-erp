package web

import "net/http"

// Org units (list by company, kind and status, new, a unit's page with its
// children, edit, activate, block, unblock) and the companies' writes on
// Finance's built pages (new, edit, activate, block, unblock) (batch 123,
// lane orgunits; ADR-0003, ADR-0085). This lane alone also changes
// accounts_companies.go and ui/accounts_companies.go. Its names begin with
// OrgUnit (orgUnits, orgUnitsBy and orgUnitJSON exist) and companyForm for
// the companies' writes. This file is the lane's: its handlers, its routes
// and its inventory. routes.go and operations.go already call both and need
// no further change.

// orgUnitRoutes routes the lane's pages; routes.go's screenRoutes calls it.
// None yet: each is added here as route("GET "+ui.…Path, s.signedIn(s.…)), a
// POST inside s.csrf besides (TestScreenRoutesAreGuarded).
func (s *Server) orgUnitRoutes(route func(string, http.HandlerFunc)) {}

// orgUnitScreens are the operations each of the lane's routes calls, by its
// pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract.
var orgUnitScreens = map[string][]Operation{}
