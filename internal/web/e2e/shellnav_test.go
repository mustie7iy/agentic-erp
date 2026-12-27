package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// shellNavStack is a tenant whose person reads companies, journal entries
// and access: the side bar's Finance and Administration modules, each
// with a screen pruned from it (the recurring entries under the journal,
// the segregation-of-duties rules under the roles).
func shellNavStack(t *testing.T) stack {
	t.Helper()
	ten := pgtest.NewTenant(t, "tenancy.org.read", "ledger.entry.read", "identity.access.read")
	ten.AllCompanies(t, ten.Human)
	return stackFor(t, ten, ten.Human)
}

// openModules are the side bar's open modules, by their names.
const openModules = `[...document.querySelectorAll("details[name=erp-nav-module][open] > summary")].map(s => s.textContent.trim()).join(",")`

// TestShellNavInTheBrowser: the side bar's modules open one at a time, by
// pointer and by keyboard, none open on the home page; a pruned screen's
// page opens its module, marks its area's row and shows the area's
// links, its own marked, and once loaded the screen among those opened last
// and the header's pin; the header's search goes on to the one screen
// its words name. The search's page and a pruned screen's pass every
// check of TestPagesInTheBrowser, axe included, left to right and right to
// left, at a desktop's and a phone's width.
func TestShellNavInTheBrowser(t *testing.T) {
	s := shellNavStack(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	ctx, _ := tab(t, browserCtx, "", 1280)
	read := func(what, js string) string {
		t.Helper()
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](js))
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return got
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/"), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
		t.Fatal(err)
	}
	if got := read("home", openModules); got != "" {
		t.Errorf("home: open modules %q, want none", got)
	}
	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("details[name=erp-nav-module]:first-of-type > summary"))); err != nil {
		t.Fatal(err)
	}
	if got := read("clicked", openModules); got != "Finance" {
		t.Errorf("clicked: open modules %q, want Finance", got)
	}
	if err := chromedp.Do(ctx, chromedp.Focus(chromedp.CSS("details[name=erp-nav-module]:last-of-type > summary")), chromedp.KeyEvent("\r")); err != nil {
		t.Fatal(err)
	}
	if got := read("by keyboard", openModules); got != "Administration" {
		t.Errorf("by keyboard: open modules %q, want Administration alone", got)
	}

	if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/sod-rules"), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
		t.Fatal(err)
	}
	for what, want := range map[string]string{
		openModules: "Administration",
		`document.querySelector(".erp-sidenav a[aria-current]").getAttribute("href")`:                     "/roles",
		`document.querySelector(".erp-subnav a[aria-current=page]").getAttribute("href")`:                 "/sod-rules",
		`String(document.querySelectorAll(".erp-sidenav a[href='/sod-rules']:not(#erp-quick a)").length)`: "0",
	} {
		if got := read(what, what); got != want {
			t.Errorf("a pruned screen: %s: got %q, want %q", what, got, want)
		}
	}
	// Once loaded, the page fetches the person's preferences: the screen
	// is the one opened last, and the header offers to pin it.
	pgtest.Eventually(t, 10*time.Second, func() bool {
		return read("recent", `String(document.querySelectorAll("#erp-quick a[href='/sod-rules']").length)`) == "1"
	}, "the side bar's screens opened last did not come, or not with the page's")
	if got := read("pin", `String(document.querySelectorAll("header #erp-pin-switch[aria-pressed=false]").length)`); got != "1" {
		t.Errorf("the header's pin: got %s, want one, not pressed", got)
	}

	if err := chromedp.Do(ctx, chromedp.SendKeys(chromedp.CSS(".erp-shell-search input"), "recurring\r")); err != nil {
		t.Fatal(err)
	}
	pgtest.Eventually(t, 10*time.Second, func() bool {
		at, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname`)) // an error: the next page still on its way
		return err == nil && at == "/templates"
	}, "searched: want the recurring entries")
	if err := chromedp.Do(ctx, chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
		t.Fatal(err)
	}

	src := axe(t)
	for _, l := range []lang{{"", "en", "ltr"}, {"ar-XB", "ar-XB", "rtl"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range []string{"/screens", "/screens?q=zzz", "/sod-rules"} {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestRecentRemovedInTheBrowser (lane recentrm, product owner 2026-12-25):
// a screen opened last has a button in the side bar that removes it from
// them, named after the screen, hidden until the row is pointed at or the
// button has the keyboard's focus; pressed by keyboard it comes back to
// the page, the screen gone from the list, after a reload too, and from
// the API's; opening the screen again brings it back. The page's own
// screen has no button.
func TestRecentRemovedInTheBrowser(t *testing.T) {
	s := shellNavStack(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s)
	ctx, _ := tab(t, browserCtx, "", 1280)
	read := func(what, js string) string {
		t.Helper()
		got, err := chromedp.Run(ctx, chromedp.Evaluate[string](js))
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return got
	}
	// recent are the fragment's screens opened last, once it has come
	// ("": the page, or the fragment, is still on its way).
	const recent = `document.querySelector("div#erp-quick") ? "at " + location.pathname + ": " + [...document.querySelectorAll("#erp-quick a")].map(a => a.getAttribute("href")).join(" ") : ""`
	open := func(path, want string) {
		t.Helper()
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+path), chromedp.WaitReady(chromedp.CSS("main")), loaded); err != nil {
			t.Fatal(err)
		}
		var got string
		pgtest.Eventually(t, 10*time.Second, func() bool {
			var err error
			got, err = chromedp.Run(ctx, chromedp.Evaluate[string](recent)) // an error: the page still on its way
			return err == nil && got == "at "+path+": "+want
		}, "opened %s: want the screens opened last %s", path, want)
	}
	open("/sod-rules", "/sod-rules")
	open("/companies", "/companies /sod-rules")

	const button = "#erp-quick button[name=screen][value='/sod-rules']"
	// The style sheet draws the button always where nothing can hover (a
	// runner's browser without a pointer), and only on the row pointed at
	// where something can: the test expects what that rule says here.
	resting := "0"
	if read("hover", `String(matchMedia("(hover: none)").matches)`) == "true" {
		resting = "1"
	}
	for what, want := range map[string]string{
		`String(document.querySelectorAll("#erp-quick button[name=screen]").length)`:     "1",
		`document.querySelector("` + button + `").getAttribute("aria-label")`:            "Remove SoD rules from opened last",
		`getComputedStyle(document.querySelector("` + button + `")).opacity`:             resting,
		`String(document.querySelector("` + button + `").getBoundingClientRect().width)`: "24",
	} {
		if got := read(what, what); got != want {
			t.Errorf("the remove button: %s: got %q, want %q", what, got, want)
		}
	}
	if err := chromedp.Do(ctx, chromedp.Focus(chromedp.CSS(button))); err != nil {
		t.Fatal(err)
	}
	if got := read("focused", `getComputedStyle(document.querySelector("`+button+`")).opacity`); got != "1" {
		t.Errorf("the remove button with the keyboard's focus: opacity %s, want 1", got)
	}
	if err := chromedp.Do(ctx, chromedp.KeyEvent("\r")); err != nil {
		t.Fatal(err)
	}
	gone := func(what string) {
		t.Helper()
		pgtest.Eventually(t, 10*time.Second, func() bool {
			got, err := chromedp.Run(ctx, chromedp.Evaluate[string](recent)) // an error: the page still on its way
			return err == nil && got == "at /companies: /companies"
		}, "%s: want the companies alone among the screens opened last, on their page", what)
		if got := prefsHeld(t, s); got != "pinned ; recent /companies; sidebar indigo" {
			t.Errorf("%s: the API holds %q, want the companies alone opened last", what, got)
		}
	}
	gone("removed")
	open("/companies", "/companies")
	gone("loaded again")

	open("/sod-rules", "/sod-rules /companies")
	if got := prefsHeld(t, s); got != "pinned ; recent /sod-rules /companies; sidebar indigo" {
		t.Errorf("opened again: the API holds %q, want the rules back, the newest", got)
	}
}
