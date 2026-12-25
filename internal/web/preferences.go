package web

import (
	"net/http"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A person's preferences in the workspace (product owner 2026-12-21, lane
// shellnav; ADR-0085 As built shellnav): pinned screens, the screens
// opened last and the side bar's colour, the API's (getMyPreferences,
// updateMyPreferences, recordScreenVisit), the person's own alone. A page
// asks for them once it is loaded (htmx, the shell's placeholder), so its
// own calls and markup stay its own: the fragment records the visit of
// the page's screen, and draws the pinned and recent screens from the
// person's own navigation only, the header's pin and the account menu's
// colours, whose forms come back to the page's screen, as does the
// button that removes a screen from those opened last (lane recentrm,
// product owner 2026-12-25; ADR-0085 As built recentrm).

// The preferences' operations: the visit the fragment records (a read
// for a page of no screen) and the change the forms send.
var (
	opPrefsRead   = Operation{ID: "getMyPreferences"}
	opPrefsVisit  = Operation{ID: "recordScreenVisit", HumanOnly: true}
	opPrefsChange = Operation{ID: "updateMyPreferences", HumanOnly: true}
)

// maxPinned is how many screens a person may pin (the contract's most).
const maxPinned = 12

func (s *Server) prefRoutes(route func(string, http.HandlerFunc)) {
	route("POST "+ui.QuickPath, s.signedIn(s.csrf(s.quick)))
	route("POST "+ui.PinPath, s.signedIn(s.csrf(s.pinScreen)))
	route("POST "+ui.SidebarPath, s.signedIn(s.csrf(s.chooseSidebar)))
	route("POST "+ui.RecentRemovePath, s.signedIn(s.csrf(s.removeRecent)))
}

// prefScreens are the routes' operations, by pattern; operations.go's
// Screens takes them in.
var prefScreens = map[string][]Operation{
	"POST " + ui.QuickPath:        {opPrefsVisit, opMe, opPrefsRead},
	"POST " + ui.PinPath:          {opPrefsChange, opMe, opPrefsRead},
	"POST " + ui.SidebarPath:      {opPrefsChange, opMe, opPrefsRead},
	"POST " + ui.RecentRemovePath: {opPrefsChange, opMe, opPrefsRead},
}

// quick answers a page's placeholder with the fragment of the person's
// preferences for the page's screen (QuickAt): the visit recorded when it
// is a screen of the person's navigation other than the home page, else
// the preferences read. They are no reason to refuse anything: a call
// that fails is logged and the placeholder is replaced by nothing.
func (s *Server) quick(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	at, _ := screenOf(m, r.URL.Query().Get(ui.QuickAt)) // "": a page of no screen, its preferences read alone
	op := "getMyPreferences"
	var res any
	var err error
	if at != "" && at != "/" {
		op = "recordScreenVisit"
		res, err = s.API.RecordScreenVisit(r.Context(), &gen.ScreenVisit{Path: gen.ScreenPath(at)}, gen.RecordScreenVisitParams{IdempotencyKey: uuid.NewString()})
	} else {
		res, err = s.API.GetMyPreferences(r.Context())
	}
	var prefs gen.WorkspacePreferences
	switch v := res.(type) {
	case *gen.WorkspacePreferencesHeaders:
		prefs = v.Response
	case *gen.UpdateMyPreferencesOKHeaders:
		prefs = v.Response
	default:
		s.Log.WarnContext(r.Context(), "web: a page is shown without the person's preferences", unanswered(op, res, err)...)
		w.WriteHeader(http.StatusOK)
		return
	}
	sh := s.page("", at, p, m)
	sh.Prefs = prefsOf(prefs)
	s.render(w, r, http.StatusOK, ui.PreferencesFragment(sh))
}

// screenOf is path when it is a screen of the person's navigation, one
// they may open (NavFor), not one planned.
func screenOf(m me, path string) (string, bool) {
	for _, row := range ui.NavFor(m.may) {
		if row.Path != "" && row.Path == path && !row.Planned {
			return row.Path, true
		}
	}
	return "", false
}

func prefsOf(p gen.WorkspacePreferences) *ui.Preferences {
	out := &ui.Preferences{Sidebar: string(p.Sidebar)}
	for _, path := range p.Pinned {
		out.Pinned = append(out.Pinned, string(path))
	}
	for _, path := range p.Recent {
		out.Recent = append(out.Recent, string(path))
	}
	return out
}

// pinScreen pins the screen the form names, one of the person's
// navigation, or unpins it, at the version just read, and goes back to
// it. With twelve pinned that the person may open, pinning another
// changes nothing.
func (s *Server) pinScreen(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	path, ok := screenOf(m, r.PostFormValue(ds.ReturnField))
	if !ok {
		s.notAScreen(w, r)
		return
	}
	cur, tag, ok := s.currentPrefs(w, r, p)
	if !ok {
		return
	}
	// A pin the person can no longer open is not shown (ui.rowsOf) and
	// does not take one of the twelve places: a change drops it, as it
	// drops the screen unpinned.
	pinned := slices.DeleteFunc(slices.Clone(cur.Pinned), func(x gen.ScreenPath) bool {
		offered, ok := screenOf(m, string(x))
		return !ok || offered == path
	})
	if r.PostFormValue(ds.PinField) == "1" && len(pinned) < maxPinned {
		pinned = append(pinned, gen.ScreenPath(path))
	}
	// Nothing to change (a thirteenth pin, or a switch pressed twice):
	// no change is sent, so no version moves and nothing is audited.
	if slices.Equal(pinned, cur.Pinned) {
		http.Redirect(w, r, path, http.StatusSeeOther) // #nosec G710 -- a path of the person's own navigation (NavFor)
		return
	}
	s.changePrefs(w, r, p, tag, gen.WorkspacePreferencesUpdate{Pinned: append([]gen.ScreenPath{}, pinned...)}, path)
}

// chooseSidebar sets the side bar's colour the form names and goes back
// to the page's screen (the home page when the form names none).
func (s *Server) chooseSidebar(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	colour := r.PostFormValue(ds.SidebarField)
	if !slices.Contains(ds.Sidebars, colour) {
		s.notAScreen(w, r)
		return
	}
	back, known := screenOf(m, r.PostFormValue(ds.ReturnField))
	if !known {
		back = "/"
	}
	_, tag, ok := s.currentPrefs(w, r, p)
	if !ok {
		return
	}
	s.changePrefs(w, r, p, tag, gen.WorkspacePreferencesUpdate{Sidebar: gen.NewOptString(colour)}, back)
}

// removeRecent takes the screen the form's button names, one of the
// person's navigation (the only ones the side bar lists), out of the
// screens they opened last, at the version just read, and goes back to
// the page's screen (the home page when the form names none). Nothing
// is asked first: opening the screen again puts it back. A screen that
// is no longer among them is removed all the same, which changes
// nothing (the API's removal is idempotent).
func (s *Server) removeRecent(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	path, ok := screenOf(m, r.PostFormValue(ds.RecentField))
	if !ok {
		s.notAScreen(w, r)
		return
	}
	back, known := screenOf(m, r.PostFormValue(ds.ReturnField))
	if !known {
		back = "/"
	}
	_, tag, ok := s.currentPrefs(w, r, p)
	if !ok {
		return
	}
	s.changePrefs(w, r, p, tag, gen.WorkspacePreferencesUpdate{RecentRemoved: []gen.ScreenPath{gen.ScreenPath(path)}}, back)
}

// currentPrefs reads the person's preferences and their ETag for a
// change.
func (s *Server) currentPrefs(w http.ResponseWriter, r *http.Request, p *person) (gen.WorkspacePreferences, string, bool) {
	res, err := s.API.GetMyPreferences(r.Context())
	if v, ok := res.(*gen.WorkspacePreferencesHeaders); ok {
		return v.Response, v.ETag.Value, true
	}
	s.apiFailed(w, r, p, "getMyPreferences", res, err)
	return gen.WorkspacePreferences{}, "", false
}

// changePrefs sends the change at the version read and goes back: a
// change refused as stale (another tab's came between the read and the
// change) is dropped, the page showing the preferences as they are.
func (s *Server) changePrefs(w http.ResponseWriter, r *http.Request, p *person, tag string, ch gen.WorkspacePreferencesUpdate, back string) {
	res, err := s.API.UpdateMyPreferences(r.Context(), &ch, gen.UpdateMyPreferencesParams{IfMatch: tag, IdempotencyKey: uuid.NewString()})
	switch res.(type) {
	case *gen.UpdateMyPreferencesOKHeaders, *gen.UpdateMyPreferencesPreconditionFailed:
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	s.apiFailed(w, r, p, "updateMyPreferences", res, err)
}

// notAScreen answers a preference's form that names no screen of the
// person's or no colour: not the form the page sent.
func (s *Server) notAScreen(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusBadRequest, ui.Problem(s.chrome(r, i18n.RefusedTitle), i18n.RefusedTitle, i18n.ProblemInvalidBody, "/", i18n.RequestBack))
}
