package ui

import (
	"slices"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Preferences are the signed-in person's own preferences in the
// workspace (product owner 2026-12-21; ADR-0085 As built shellnav), as
// getMyPreferences answers: the screens pinned to the side bar, in the
// person's order, the screens opened last, newest first, and the side
// bar's colour.
type Preferences struct {
	Pinned  []string
	Recent  []string
	Sidebar string
}

// The preferences' routes: the fragment a page asks for once loaded
// (QuickAt names the page's screen), the header's pin of the page's
// screen, the account menu's colours, and the removal of a screen from
// those opened last.
const (
	QuickPath        = "/preferences/quick"
	QuickAt          = "at"
	PinPath          = "/preferences/pin"
	SidebarPath      = "/preferences/sidebar"
	RecentRemovePath = "/preferences/recent/remove"
)

// PreferencesFragment is the fragment of the person's preferences for
// the page of the shell's screen (ds.Shell.Preferences).
func PreferencesFragment(s Shell) templ.Component { return s.shell(false).Preferences() }

// preferences puts the person's preferences in the shell: the pinned and
// recent screens as rows of the person's navigation (a path that is none,
// or a screen no longer offered, is left out, so neither ever shows a
// screen the side bar would not), the colour, and the forms, the pin
// offered on a page of a screen of the navigation other than the home
// page. The shell calls it for a signed-in person alone.
func (s Shell) preferences(out *ds.Shell) {
	p := s.Prefs
	if p == nil {
		return
	}
	out.Pinned, out.Recent, out.Sidebar = rowsOf(s.Nav, p.Pinned), rowsOf(s.Nav, p.Recent), p.Sidebar
	out.Prefs = &ds.PrefForms{SidebarAction: SidebarPath, RecentAction: RecentRemovePath, Path: s.Current}
	if here := rowsOf(s.Nav, []string{s.Current}); len(here) == 1 && here[0].Path != "/" {
		out.Prefs.PinAction, out.Prefs.Pinned = PinPath, slices.Contains(p.Pinned, s.Current)
	}
}

// rowsOf are the rows of nav at paths, in their order: each a screen of
// the navigation, not one planned.
func rowsOf(nav []ds.NavRow, paths []string) []ds.NavRow {
	var out []ds.NavRow
	for _, path := range paths {
		i := slices.IndexFunc(nav, func(r ds.NavRow) bool { return r.Path != "" && r.Path == path && !r.Planned })
		if i >= 0 {
			out = append(out, nav[i])
		}
	}
	return out
}
