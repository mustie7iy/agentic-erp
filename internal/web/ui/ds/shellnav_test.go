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
	for _, want := range []string{`<form class="erp-shell-search" role="search" method="get" action="/screens">`,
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
