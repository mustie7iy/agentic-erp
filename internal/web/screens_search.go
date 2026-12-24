package web

import (
	"net/http"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The screens' search (product owner 2026-12-21, lane shellnav; ADR-0085
// As built): the header's field and the list of every screen. It reads
// nothing but the person (getCurrentPrincipal) and offers exactly the
// screens the person's side bar is drawn from (ui.NavFor), the pruned
// ones included, so it shows no one a screen the side bar would not.

// screenSearchRoutes routes the search; routes.go's screenRoutes calls it.
func (s *Server) screenSearchRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.ScreensPath, s.signedIn(s.screens))
}

// screenSearchScreens are the operations the search calls, by its
// pattern; operations.go's Screens takes them in.
var screenSearchScreens = map[string][]Operation{
	"GET " + ui.ScreensPath: {opMe},
}

// screens answers the search: words that name one screen go on to it
// (303), any other words list the screens they match, and no words list
// every screen the person may open.
func (s *Server) screens(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	sh := s.page(i18n.ScreensTitle, ui.ScreensPath, p, m)
	words := r.URL.Query().Get(ds.ScreensWords)
	hits, jump := ui.FindScreens(r.Context(), sh.Nav, words)
	if jump != "" {
		http.Redirect(w, r, jump, http.StatusSeeOther) // #nosec G710 -- a path of the person's own navigation (NavFor), never the words
		return
	}
	s.render(w, r, http.StatusOK, ui.Screens(sh, ui.ScreenSearch{Words: words, Hits: hits}))
}
