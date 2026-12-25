package ds

import (
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
)

// prunedTable is a module whose area's page has two screens reached from
// it (NavRow.Under) besides a row of its own, and a second module.
var prunedTable = []NavRow{
	{Path: "/", Label: i18n.NavHome, Icon: "home", Public: true},
	{Module: i18n.ModuleFinance, Group: i18n.NavGroupFixedAssets, Path: "/fixed-assets", Label: i18n.FixedAssetNav, Icon: "building-factory"},
	{Module: i18n.ModuleFinance, Group: i18n.NavGroupFixedAssets, Path: "/asset-transfers", Under: "/fixed-assets", Label: i18n.AssetRetNavTransfers, Icon: "arrow-redo"},
	{Module: i18n.ModuleFinance, Group: i18n.NavGroupFixedAssets, Path: "/asset-retirements", Under: "/fixed-assets", Label: i18n.AssetRetNav, Icon: "document-dismiss"},
	{Module: i18n.ModuleFinance, Group: i18n.NavGroupFixedAssets, Path: "/leases", Label: i18n.LeaseNav, Icon: "key"},
	{Module: i18n.ModuleSales, Path: "/customers", Label: i18n.CustomerNav, Icon: "people"},
	{Module: i18n.ModuleSales, Path: "/planned", Under: "/customers", Label: i18n.CustomerNav, Icon: "people", Planned: true},
}

// TestSideBarModules: each module is a disclosure sharing one name, so
// one is open at a time; the page's module is open and the others are
// closed; a page of no module opens none.
func TestSideBarModules(t *testing.T) {
	ctx := locale(t)
	for name, tc := range map[string]struct {
		current string
		open    string
	}{
		"a finance page":            {"/leases", "Finance"},
		"a screen reached from one": {"/asset-transfers", "Finance"},
		"a sales page":              {"/customers", "Sales"},
		"home":                      {"/", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, Current: tc.current}.Page(Value("c")))
			if n := strings.Count(got, ` name="`+NavModuleName+`"`); n != 2 {
				t.Errorf("modules: got %d disclosures named %s, want 2", n, NavModuleName)
			}
			opened := strings.Count(got, ` name="`+NavModuleName+`" open>`)
			want := map[bool]int{true: 0, false: 1}[tc.open == ""]
			if opened != want {
				t.Errorf("open: got %d, want %d", opened, want)
			}
			if tc.open != "" && !strings.Contains(got, `open><summary class="erp-sidenav-head"><span>`+tc.open+`</span>`) {
				t.Errorf("open: want %s's module open", tc.open)
			}
		})
	}
}

// TestSideBarPruning: a screen reached from an area's page has no line in
// the side bar; on its page the area's row is marked (aria-current
// "true", its icon filled) and the area's links over the page name the
// area's page first, then the screens reached from it, the page's own
// marked; a planned one is not among them. A page of no area has no
// area links, nor an area of one.
func TestSideBarPruning(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, Current: "/asset-transfers"}.Page(Value("c")))
	nav := got[strings.Index(got, `<nav class="erp-sidenav"`):strings.Index(got, `</nav>`)]
	for what, n := range map[string]int{`href="/asset-transfers"`: 0, `href="/asset-retirements"`: 0, `<a aria-current="true" href="/fixed-assets">`: 1, `aria-current="page"`: 0} {
		if c := strings.Count(nav, what); c != n {
			t.Errorf("side bar: %s: got %d, want %d", what, c, n)
		}
	}
	_, after, _ := strings.Cut(got, `<nav class="erp-subnav"`)
	area, _, _ := strings.Cut(`<nav class="erp-subnav"`+after, `</nav>`)
	want := `<nav class="erp-subnav" aria-label="Fixed assets"><a href="/fixed-assets">Fixed assets</a>` +
		`<a aria-current="page" href="/asset-transfers">Transfers</a><a href="/asset-retirements">Retirements</a>`
	if area != want {
		t.Errorf("area: got %s, want %s", area, want)
	}
	if head := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, Current: "/fixed-assets"}.Page(Value("c"))); !strings.Contains(head,
		`<a aria-current="page" href="/fixed-assets">Fixed assets</a><a href="/asset-transfers">`) {
		t.Error("the area's page: want its links, its own marked")
	}
	for _, current := range []string{"/leases", "/customers", "/", ""} {
		if page := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, Current: current}.Page(Value("c"))); strings.Contains(page, "erp-subnav") {
			t.Errorf("%q: got area links, want none", current)
		}
	}
	alone := []NavRow{prunedTable[1], prunedTable[2]}
	if page := html(t, ctx, Shell{Title: Raw("x"), Nav: alone[1:], Current: "/asset-transfers"}.Page(Value("c"))); strings.Contains(page, "erp-subnav") ||
		strings.Contains(page, "<details") {
		t.Error("a screen whose area the person is not shown: want no area links and no line")
	}
}

// TestShellSearch: a signed-in person's header has the search, a GET form
// to the search's path with its labelled field, and the foot links every
// screen; before sign-in neither.
func TestShellSearch(t *testing.T) {
	ctx := locale(t)
	got := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, CSRF: "t", Search: "/screens"}.Page(Value("c")))
	for _, want := range []string{`<form action="/screens" class="erp-shell-search" method="get" role="search">`,
		`<input aria-label="Search screens" autocomplete="off" name="q" placeholder="Search screens" type="search">`,
		`<a href="/screens">All screens</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("signed in: want %s", want)
		}
	}
	if out := html(t, ctx, Shell{Title: Raw("x"), Nav: NavFor(prunedTable, nil)}.Page(Value("c"))); strings.Contains(out, "erp-shell-search") || strings.Contains(out, "/screens") {
		t.Error("before sign-in: want no search")
	}
}

// TestShellPreferences: a signed-in person's page holds the places the
// fragment of their preferences fills once loaded, and asks for it; the
// fragment gives the pinned screens and those opened last under their
// headings, the header's pin, a POST back to the page's screen pressed
// when it is pinned, and the account menu's colours, the side bar's own
// pressed (indigo when none, or an unknown one, is chosen).
func TestShellPreferences(t *testing.T) {
	ctx := locale(t)
	page := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable, CSRF: "tok", Quick: "/quick?at=%2Fleases"}.Page(Value("c")))
	for _, want := range []string{`<form action="/quick?at=%2Fleases" hx-post="/quick?at=%2Fleases" hx-swap="outerHTML" hx-trigger="load" id="erp-quick" method="post"><input name="csrf_token" type="hidden" value="tok"></form>`,
		`<div id="erp-pin"></div>`, `<div id="erp-colours"></div>`} {
		if !strings.Contains(page, want) {
			t.Errorf("page: want %s", want)
		}
	}
	if bare := html(t, ctx, Shell{Title: Raw("x"), Nav: prunedTable}.Page(Value("c"))); strings.Contains(bare, "erp-quick") {
		t.Error("before sign-in: want no preferences asked for")
	}
	rows := prunedTable[1:2]
	got := html(t, ctx, Shell{Nav: prunedTable, CSRF: "tok", Pinned: rows, Recent: rows, Sidebar: "graphite",
		Prefs: &PrefForms{PinAction: "/pin", Pinned: true, SidebarAction: "/colour", Path: "/leases"}}.Preferences())
	for _, want := range []string{`<div data-erp-sidebar-value="graphite" id="erp-quick"><p>Pinned</p><a href="/fixed-assets">`, `<p>Opened last</p><a href="/fixed-assets">`,
		`<div hx-swap-oob="true" id="erp-pin"><form action="/pin" class="erp-shell-pin" method="post">`, `<input name="return" type="hidden" value="/leases">`,
		`aria-label="Unpin this screen from the side bar" aria-pressed="true" class="erp-shell-action" id="erp-pin-switch" name="pin"`, `value="0"`,
		`<div hx-swap-oob="true" id="erp-colours"><form action="/colour" class="erp-shell-colours" method="post">`,
		`aria-pressed="true" class="erp-menu-item" id="erp-sidebar-graphite" name="sidebar" type="submit" value="graphite"`,
		`aria-pressed="false" class="erp-menu-item" id="erp-sidebar-indigo" name="sidebar" type="submit" value="indigo"`} {
		if !strings.Contains(got, want) {
			t.Errorf("fragment: want %s in %s", want, got)
		}
	}
	plain := html(t, ctx, Shell{Nav: prunedTable, CSRF: "tok", Sidebar: "red", Prefs: &PrefForms{PinAction: "/pin", SidebarAction: "/colour"}}.Preferences())
	for what, want := range map[string]bool{`data-erp-sidebar-value="indigo"`: true, `<p>Pinned</p>`: false, `<p>Opened last</p>`: false,
		`aria-label="Pin this screen to the side bar" aria-pressed="false"`: true, `value="1"`: true,
		`aria-pressed="true" class="erp-menu-item" id="erp-sidebar-indigo" name="sidebar" type="submit" value="indigo"`: true} {
		if strings.Contains(plain, what) != want {
			t.Errorf("no preferences yet: %s in the fragment: got %v, want %v", what, !want, want)
		}
	}
	removing := html(t, ctx, Shell{Nav: prunedTable, CSRF: "tok", Recent: []NavRow{prunedTable[1], prunedTable[4]},
		Prefs: &PrefForms{SidebarAction: "/colour", RecentAction: "/remove", Path: "/leases"}}.Preferences())
	for _, want := range []string{`<p>Opened last</p><form action="/remove" class="erp-sidenav-recent" method="post"><input name="csrf_token" type="hidden" value="tok">`,
		`<input name="return" type="hidden" value="/leases"> <div><a href="/fixed-assets">`, `</button></div><div><a href="/leases">`, `<span>Leases</span></a></div></form>`,
		`<button aria-label="Remove Fixed assets from opened last" class="erp-sidenav-remove" id="erp-recent-remove-0" name="screen" title="Remove Fixed assets from opened last" type="submit" value="/fixed-assets">`} {
		if !strings.Contains(removing, want) {
			t.Errorf("screens opened last: want %s in %s", want, removing)
		}
	}
	if n := strings.Count(removing, `class="erp-sidenav-remove"`); n != 1 {
		t.Errorf("screens opened last: got %d remove buttons, want one, none for the page's own screen", n)
	}
	if strings.Contains(got, "erp-sidenav-remove") {
		t.Errorf("no removal offered: got %s, want the screens opened last as plain links", got)
	}
	if none := html(t, ctx, Shell{Nav: prunedTable, CSRF: "tok"}.Preferences()); strings.Contains(none, "<form") {
		t.Errorf("no forms: got %s, want none", none)
	}
}
