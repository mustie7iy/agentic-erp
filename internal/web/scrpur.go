package web

import (
	"maps"
	"net/http"
)

// Lane scrpur's screens (product owner 2026-12-22: a screen for every
// operation without one): Purchasing's remaining operations and the
// employees' expense pages, each in its own file. routes.go and
// operations.go call the two lists here, so a further screen of the lane
// changes neither.

// scrpurRoutes routes the lane's pages; routes.go's laterScreenRoutes
// calls it.
func (s *Server) scrpurRoutes(route func(string, http.HandlerFunc)) {
	for _, routes := range []func(func(string, http.HandlerFunc)){
		s.contractMoreRoutes, s.contractEditRoutes, s.rfqWithdrawRoutes, s.poMoreRoutes, s.catalogRoutes, s.stockOrderRoutes, s.poIssueRoutes, s.expOwnRoutes,
	} {
		routes(route)
	}
}

// scrpurScreens are the operations each of the lane's routes calls;
// operations.go's Screens takes them in.
var scrpurScreens = func() map[string][]Operation {
	screens := map[string][]Operation{}
	for _, more := range []map[string][]Operation{contractMoreScreens, contractEditScreens, rfqWithdrawScreens, poMoreScreens, catalogScreens, stockOrderScreens, poIssueScreens, expOwnScreens} {
		maps.Copy(screens, more)
	}
	return screens
}()
