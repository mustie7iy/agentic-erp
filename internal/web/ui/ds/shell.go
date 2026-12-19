package ds

import (
	"context"
	"slices"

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
	return when(s.CSRF != "", accountMenu(s.CSRF))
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

// heading is the heading before the i-th row: its module's, where the
// module changes. A module without screens has its one row and no heading
// (the row is the module's name).
func (s Shell) heading(i int) templ.Component {
	m := s.Nav[i].Module
	return when(m != "" && s.Nav[i].Path != "" && (i == 0 || s.Nav[i-1].Module != m), navHead(m))
}

// group is the group's heading before the i-th row: where the group
// changes within a module, between two rows the person sees, or the
// module begins.
func (s Shell) group(i int) templ.Component {
	r := s.Nav[i]
	return when(r.Group != "" && (i == 0 || s.Nav[i-1].Module != r.Module || s.Nav[i-1].Group != r.Group), navGroup(r.Group))
}

// entry is a row's entry: a link, the current page's marked and with the
// filled icon, or for a module without screens, and for a screen still
// planned, its name alone.
func (s Shell) entry(r NavRow) templ.Component {
	if r.Path == "" || r.Planned {
		return navSoon(r)
	}
	return navLink(r, r.Path == s.Current)
}

// navAttrs are a row's link's attributes: no class, the stylesheet styling
// `.erp-sidenav > a` (the close link apart) as it styles
// `.erp-sidenav-item`, so the class's bytes are not spent on every row of
// every page (navGlyph).
func navAttrs(r NavRow, current bool) templ.Attributes {
	a := templ.Attributes{"href": href(r.Path)}
	if current {
		a["aria-current"] = "page"
	}
	return a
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
