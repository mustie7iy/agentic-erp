package ds

import (
	"context"
	"slices"
	"strconv"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// HTMXConfig is htmx's configuration (ADR-0052 §8): no eval (no hx-on
// handlers, event filters or js: values), no script tags from swapped
// content, requests to this origin only, no indicator styles (an inline
// style the CSP would refuse), and no history snapshots, which htmx keeps
// in localStorage: a page of business data must not outlive the session
// in the browser, so going back reloads it from the server.
const HTMXConfig = `{"allowEval":false,"allowScriptTags":false,"selfRequestsOnly":true,` +
	`"includeIndicatorStyles":false,"historyCacheSize":0,"refreshOnHistoryMiss":true}`

// Assets are the content-hashed paths of what a page loads.
type Assets struct {
	Tokens string // the design system's tokens
	CSS    string // the design system's stylesheet
	Script string // the design system's script
	Sheet  string // the stylesheet of the screens not yet moved (workspace.css)
	HTMX   string // htmx
}

// NavRow is one row of the navigation table: a screen under its module.
// A lane that adds a screen adds its row. Path "" is a module whose
// screens do not exist yet: its row is shown, and is not a link.
type NavRow struct {
	Module i18n.Key // the group's heading; "": none (home)
	// Group is the row's group within its module, by its name: a heading
	// under the module's where it changes between two rows of one module
	// that the person sees (polish 2), so a long module reads as a few
	// short lists, each named. "": the module has one group.
	Group i18n.Key
	Path  string
	// Planned is a screen whose route does not exist yet: its row is
	// shown by its name to the people who will read it, and is not a
	// link. The lane that builds the screen takes the word away.
	Planned bool
	Label   i18n.Key
	Icon    string
	// Any are the permissions any one of which lets a person read the
	// screen (advisory, ADR-0052 §7: the API decides each call); none:
	// every signed-in person.
	Any []string
	// All are the permissions the screen's own read needs besides one of
	// Any, each of which the person must hold too: the operation's
	// x-also-permissions, or the reads behind an analytics query
	// (crawl findings, ADR-0052 As built: the crawl). A row shown by Any
	// alone would lead such a person to a refusal.
	All []string
	// Public rows are shown before sign-in too.
	Public bool
	// Under is the path of the row whose page this screen is reached
	// from, in the same module: a document's, a run's, a report's or a
	// setting's screen of one area (product owner 2026-12-21, the side
	// bar's pruning). The side bar lists no line of its own for it; the
	// area's links (Shell.area), on that row's page and on each screen
	// reached from it, lead to it, and the search finds it. A person
	// shown such a row is shown its area's row too (ui's
	// TestNavPruning holds the permissions to that).
	Under string
}

// Shell is the application shell around every page: the header (the
// product, the company in context, the theme switch, the account menu)
// and the side navigation by module, dark in both themes.
type Shell struct {
	Title   Msg
	Assets  Assets
	Nav     []NavRow // the rows this person sees, in the table's order
	Current string   // the path of the row the page belongs to
	// Company is the company switcher's slot: the company in context and
	// the way to another. nil until a screen has a company in context.
	Company templ.Component
	// CSRF is the signed-in person's token: with it the account menu
	// offers sign-out and htmx sends it as a header. "": no one signed in.
	CSRF string
	// Refresh, when set, is the same-site path the page goes on to at
	// once (a continue page, ADR-0052 §5).
	Refresh string
	// Sheet marks the content of a screen not yet moved to the design
	// system: it is put on the sheet workspace.css styles, apart from the
	// shell.
	Sheet bool
	// Search is the path of the screens' search, which the header's field
	// sends its words to and the foot links as every screen's list; ""
	// (before sign-in) offers neither.
	Search string
	// Pinned and Recent are the person's pinned screens and the screens
	// they opened last, rows of Nav, shown above the modules (product
	// owner 2026-12-21): only a row the side bar is drawn from is ever
	// one of them, so neither shows a screen the person may not open.
	Pinned, Recent []NavRow
	// Sidebar is the side bar's colour, the person's choice: "" (indigo,
	// the default), "stone" or "graphite" (data-erp-sidebar).
	Sidebar string
	// Prefs are the forms that change the person's preferences: the
	// header's pin of the page's screen and the account menu's colours.
	// nil: none (before sign-in, or the preferences could not be read).
	Prefs *PrefForms
	// Quick is where the page asks for the person's preferences once it
	// is loaded (htmx, a POST with the CSRF token): the side bar's pinned
	// and recent screens, the header's pin and the account menu's colours
	// arrive as a fragment (Preferences), so a page's own calls and
	// markup stay its own; "" (before sign-in) asks for none.
	Quick string
}

// PrefForms are the forms of the person's preferences, each a POST with
// the CSRF token that comes back to the page (Path).
type PrefForms struct {
	PinAction     string // where the pin's form posts; "": the page's screen cannot be pinned
	Pinned        bool   // the page's screen is pinned: the switch unpins it
	SidebarAction string // where the colour's form posts
	RecentAction  string // where a screen opened last is removed from them; "": none is offered
	Path          string // the page's screen, which each form comes back to
}

// Sidebars are the side bar's colours a person may choose, the default
// first (design system 2.2).
var Sidebars = []string{"indigo", "stone", "graphite"}

// quickAttrs are the placeholder the fragment of the person's
// preferences replaces once the page is loaded.
func (s Shell) quickAttrs() templ.Attributes {
	return templ.Attributes{"id": QuickID, "method": "post", "action": s.Quick, "hx-post": s.Quick, "hx-trigger": "load", "hx-swap": "outerHTML"}
}

// The fragment's places: the side bar's block (replaced), and the
// header's pin and the account menu's colours (swapped out of band).
const (
	QuickID   = "erp-quick"
	PinID     = "erp-pin"
	ColoursID = "erp-colours"
)

// sidebarValue is the side bar's colour as the fragment gives it to the
// script, which sets the shell's data-erp-sidebar (the default: none)
// and keeps it for the next page.
func (s Shell) sidebarValue() string {
	if slices.Contains(Sidebars, s.Sidebar) {
		return s.Sidebar
	}
	return Sidebars[0]
}

// pinAttrs are the pin switch's: pressed when the screen is pinned, its
// name saying what pressing does, its value what the form asks.
func pinAttrs(ctx context.Context, pinned bool) templ.Attributes {
	k, value := i18n.NavPin, "1"
	if pinned {
		k, value = i18n.NavUnpin, "0"
	}
	return templ.Attributes{"class": "erp-shell-action", "id": "erp-pin-switch", "type": "submit", "name": PinField, "value": value,
		"aria-pressed": pressed(pinned), "aria-label": i18n.T(ctx, k), "title": i18n.T(ctx, k)}
}

// pressed is a toggle's aria-pressed.
func pressed(on bool) string {
	if on {
		return "true"
	}
	return "false"
}

// PinField is the pin form's field: "1" pins the page's screen, "0"
// unpins it; SidebarField the colour's; RecentField the screen to remove
// from those opened last; ReturnField the page's screen.
const (
	PinField     = "pin"
	SidebarField = "sidebar"
	RecentField  = "screen"
	ReturnField  = "return"
)

// removable is whether the screens opened last are drawn with their
// remove buttons: the fragment of a person whose preferences were read.
func (s Shell) removable() bool { return s.Prefs != nil && s.Prefs.RecentAction != "" }

// removeAttrs are the button that removes the i-th screen opened last
// from them (lane recentrm, product owner 2026-12-25): the form's
// button of that screen, named after it, since it holds an icon alone.
func removeAttrs(ctx context.Context, i int, r NavRow) templ.Attributes {
	name := i18n.T(ctx, i18n.NavRecentRemove, i18n.T(ctx, r.Label))
	return templ.Attributes{"class": "erp-sidenav-remove", "id": "erp-recent-remove-" + strconv.Itoa(i), "type": "submit", "name": RecentField, "value": r.Path,
		"aria-label": name, "title": name}
}

// colourAttrs are a colour's button: pressed for the side bar's own.
func colourAttrs(colour, current string) templ.Attributes {
	return templ.Attributes{"class": "erp-menu-item", "id": "erp-sidebar-" + colour, "type": "submit", "name": SidebarField, "value": colour,
		"aria-pressed": pressed(colour == current)}
}

// colourName is a colour's name.
func colourName(colour string) i18n.Key {
	return map[string]i18n.Key{"indigo": i18n.NavSidebarIndigo, "stone": i18n.NavSidebarStone, "graphite": i18n.NavSidebarGraphite}[colour]
}

// quickSlots are the page's placeholders for the person's preferences.
func (s Shell) quickSlot() templ.Component { return when(s.Quick != "", quickPlaceholder(s)) }
func (s Shell) pinSlot() templ.Component   { return when(s.Quick != "", slotFor(PinID)) }
func (s Shell) colourSlot() templ.Component {
	return when(s.Quick != "", slotFor(ColoursID))
}

// Preferences is the fragment of the person's preferences that replaces
// the page's placeholders: the side bar's pinned and recent screens, the
// header's pin when the page's screen may be pinned, and the account
// menu's colours.
func (s Shell) Preferences() templ.Component { return preferencesFragment(s) }

func (s Shell) pin() templ.Component {
	return when(s.Prefs != nil && s.Prefs.PinAction != "", pinForm(s))
}

func (s Shell) colours() templ.Component {
	return when(s.Prefs != nil, colourForm(s))
}

// htmlAttrs are the root element's language and direction.
func htmlAttrs(ctx context.Context) templ.Attributes {
	l, ok := i18n.From(ctx)
	if !ok {
		return templ.Attributes{"lang": "en", "dir": "ltr"}
	}
	return templ.Attributes{"lang": l.Tag.String(), "dir": l.Dir}
}

// title is the document's title: the page's, then the application's.
func (s Shell) title(ctx context.Context) templ.Component {
	return T(i18n.PageTitle, s.Title.String(ctx), i18n.T(ctx, i18n.AppName))
}

func stylesheet(path string) templ.Attributes {
	return templ.Attributes{"rel": "stylesheet", "href": href(path)}
}

// script loads a script of this origin with the request's nonce (CSP).
// The design system's runs before the page is drawn, so the theme the
// person chose is there from the first paint; htmx is deferred.
func script(ctx context.Context, path string, deferred bool) templ.Attributes {
	return templ.Attributes{"src": href(path), "nonce": templ.GetNonce(ctx), "defer": deferred}
}

func htmxMeta() templ.Attributes {
	return templ.Attributes{"name": "htmx-config", "content": HTMXConfig}
}

// refresh goes on to path at once: a navigation the page itself starts,
// so the browser sends the same-site cookies (ADR-0052 §5).
func refresh(path string) templ.Attributes {
	return templ.Attributes{"http-equiv": "refresh", "content": "0;url=" + href(path)}
}

// bodyAttrs gives htmx the CSRF token of a signed-in person's page, sent
// with every request htmx makes from it.
func (s Shell) bodyAttrs() templ.Attributes {
	if s.CSRF == "" {
		return templ.Attributes{}
	}
	return templ.Attributes{"hx-headers": `{"` + CSRFHeader + `":"` + s.CSRF + `"}`}
}

func (s Shell) sheet() templ.Component {
	return when(s.Sheet, sheetLink(s.Assets.Sheet))
}

func (s Shell) redirect() templ.Component {
	return when(s.Refresh != "", refreshMeta(s.Refresh))
}

func (s Shell) account() templ.Component {
	return when(s.CSRF != "", accountMenu(s))
}

// content is the page's content, on the sheet when the screen has not
// moved yet.
func (s Shell) content(c templ.Component) templ.Component {
	if s.Sheet {
		return sheet(slot(c))
	}
	return slot(c)
}

func label(ctx context.Context, k i18n.Key) templ.Attributes {
	return templ.Attributes{"aria-label": i18n.T(ctx, k)}
}

// navModule is one module's part of the side bar: a disclosure, open on
// a page of the module, holding the rows the side bar lists of it.
type navModule struct {
	Module i18n.Key
	Open   bool
	Rows   []NavRow
}

// place is the row of the page (Current), when the person is shown it.
func (s Shell) place() (NavRow, bool) {
	for _, r := range s.Nav {
		if r.Path != "" && r.Path == s.Current {
			return r, true
		}
	}
	return NavRow{}, false
}

// sideBar splits the rows the side bar lists (a screen reached from an
// area's page has no line, NavRow.Under): first those of no module (the
// home page, the approvals), then each module's, in the table's order.
// The page's module is open; the others are closed, and opening one
// closes the open one (the disclosures share a name).
func (s Shell) sideBar() ([]NavRow, []navModule) {
	here, _ := s.place()
	var top []NavRow
	var modules []navModule
	for _, r := range s.Nav {
		switch {
		case r.Module == "":
			if r.Under == "" {
				top = append(top, r)
			}
			continue
		case len(modules) == 0 || modules[len(modules)-1].Module != r.Module:
			modules = append(modules, navModule{Module: r.Module, Open: r.Module == here.Module})
		}
		if r.Under == "" {
			modules[len(modules)-1].Rows = append(modules[len(modules)-1].Rows, r)
		}
	}
	// A module the person reaches only through an area they are not shown
	// (its rows all pruned) has no line.
	return top, slices.DeleteFunc(modules, func(m navModule) bool { return len(m.Rows) == 0 })
}

// soon is a module without screens: its one row, the module's name, is
// shown alone, not as a disclosure.
func (m navModule) soon() bool { return len(m.Rows) == 1 && m.Rows[0].Path == "" }

// moduleAttrs are a module's disclosure's: the name the modules share,
// so that one is open at a time, and open on a page of the module.
func (m navModule) moduleAttrs() templ.Attributes {
	return templ.Attributes{"name": NavModuleName, "open": m.Open, "data-erp-module": string(m.Module)}
}

// NavModuleName is the name the side bar's modules share (one open at a
// time) and the script finds them by; each module's data-erp-module (its
// name's key, the same in every language) is what the script remembers.
const NavModuleName = "erp-nav-module"

// group is the group's heading before the module's i-th row: where the
// group changes, or the module begins.
func (m navModule) group(i int) templ.Component {
	r := m.Rows[i]
	return when(r.Group != "" && (i == 0 || m.Rows[i-1].Group != r.Group), navGroup(r.Group))
}

// entry is a row's entry: a link, the page's own marked and with the
// filled icon (the area's page's row marks a screen reached from it), or
// for a module without screens, and for a screen still planned, its name
// alone.
func (s Shell) entry(r NavRow) templ.Component {
	if r.Path == "" || r.Planned {
		return navSoon(r)
	}
	here, _ := s.place()
	current := ""
	switch {
	case r.Path == s.Current:
		current = "page"
	case here.Under != "" && r.Path == here.Under:
		current = "true"
	}
	return navLink(r, current)
}

// navAttrs are a row's link's attributes: no class, the stylesheet styling
// `.erp-sidenav a` (the close link apart) as it styles
// `.erp-sidenav-item`, so the class's bytes are not spent on every row of
// every page (navGlyph). current is aria-current's value: "page" for the
// page's own row, "true" for the area's row of a screen reached from it.
func navAttrs(r NavRow, current string) templ.Attributes {
	a := templ.Attributes{"href": href(r.Path)}
	if current != "" {
		a["aria-current"] = current
	}
	return a
}

// areaAttrs are an area link's attributes: the page's own marked.
func areaAttrs(r NavRow, current string) templ.Attributes {
	c := ""
	if r.Path == current {
		c = "page"
	}
	return navAttrs(r, c)
}

// area is the page's area: the row of an area's page and the screens
// reached from it (NavRow.Under) that the person sees, the area's page
// first, when the page is one of them and the person sees more than one.
func (s Shell) area() []NavRow {
	here, ok := s.place()
	if !ok {
		return nil
	}
	head := here.Path
	if here.Under != "" {
		head = here.Under
	}
	var first, rest []NavRow
	for _, r := range s.Nav {
		switch {
		case r.Planned:
		case r.Path == head:
			first = append(first, r)
		case r.Under == head:
			rest = append(rest, r)
		}
	}
	// No links without the area's page (the person is not shown it) or
	// without a screen reached from it.
	if len(first) == 0 || len(rest) == 0 {
		return nil
	}
	return append(first, rest...)
}

// areaLinks are the area's links over the page's content, the page's
// own marked; none where the page is in no area.
func (s Shell) areaLinks() templ.Component {
	rows := s.area()
	return when(len(rows) > 0, areaNav(rows, s.Current))
}

func (s Shell) searchField() templ.Component {
	return when(s.Search != "", searchForm(s.Search))
}

func (s Shell) allScreens() templ.Component {
	return when(s.Search != "", allScreensLink(s.Search))
}

// ScreensWords is the name of the search's words in its address.
const ScreensWords = "q"

func searchAttrs(ctx context.Context) templ.Attributes {
	return templ.Attributes{"type": "search", "name": ScreensWords, "autocomplete": "off",
		"aria-label": i18n.T(ctx, i18n.NavSearchLabel), "placeholder": i18n.T(ctx, i18n.NavSearchPlaceholder)}
}

// NavFor are the rows of table a person sees: before sign-in (may nil)
// the public ones; signed in, every row one of whose permissions may
// allows, and those that ask for none, when may allows each of its All.
func NavFor(table []NavRow, may func(permission string) bool) []NavRow {
	var rows []NavRow
	for _, r := range table {
		if may == nil {
			if r.Public {
				rows = append(rows, r)
			}
			continue
		}
		if (len(r.Any) == 0 || slices.ContainsFunc(r.Any, may)) && !slices.ContainsFunc(r.All, func(p string) bool { return !may(p) }) {
			rows = append(rows, r)
		}
	}
	return rows
}
