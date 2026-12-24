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
