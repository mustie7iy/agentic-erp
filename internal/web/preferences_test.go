package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestPreferences: against the real API, a page asks for the person's
// preferences once loaded; the fragment records the page's screen as the
// newest opened, and offers its pin; the pin pins it at the version read
// and it heads the side bar's pinned screens, its switch pressed, until it
// is unpinned; the account menu's colour sets the side bar's; a form
// naming a screen the person may not open, or no colour, is refused and
// changes nothing; each call is in the inventory. A screen opened last
// has a button that removes it from them, on every page but its own:
// the removal comes back to the page, the screen and, with the last of
// them, the heading gone, twice as once, until the screen is opened
// again (lane recentrm).
func TestPreferences(t *testing.T) {
	t.Parallel()
	s, _ := cashStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	token := b.csrf()
	quick := func(at string) response {
		return b.do(http.MethodPost, "/preferences/quick?at="+url.QueryEscape(at), url.Values{"csrf_token": {token}})
	}

	if page := b.get("/cash"); !strings.Contains(page.body, `hx-post="/preferences/quick?at=%2Fcash"`) {
		t.Error("a screen: want the page to ask for the preferences")
	}
	rec.take()
	cash := quick("/cash")
	status(t, "a screen", cash, http.StatusOK)
	holds(t, "opened last", text(cash.page(t).doc), "Opened last", "Cash")
	if !strings.Contains(cash.body, `aria-pressed="false" class="erp-shell-action"`) {
		t.Error("a screen: want the pin, not pressed")
	}
	inventoried(t, "POST /preferences/quick", rec.take())
	if home := quick("/"); strings.Contains(home.body, "erp-shell-pin") || !strings.Contains(home.body, "erp-shell-colours") {
		t.Error("the home page: want the colours and no pin")
	}
	rec.take()

	pin := b.do(http.MethodPost, "/preferences/pin", url.Values{"csrf_token": {token}, "pin": {"1"}, "return": {"/cash"}})
	status(t, "pinned", pin, http.StatusSeeOther)
	if got := pin.location(); got != "/cash" {
		t.Errorf("pinned: went to %q, want /cash", got)
	}
	inventoried(t, "POST /preferences/pin", rec.take())
	again := quick("/cash")
	holds(t, "pinned", text(again.page(t).doc), "Pinned", "Cash")
	if !strings.Contains(again.body, `aria-pressed="true" class="erp-shell-action"`) {
		t.Error("pinned: want the pin pressed")
	}
	rec.take()

	colour := b.do(http.MethodPost, "/preferences/sidebar", url.Values{"csrf_token": {token}, "sidebar": {"graphite"}, "return": {"/nowhere"}})
	status(t, "a colour", colour, http.StatusSeeOther)
	if got := colour.location(); got != "/" {
		t.Errorf("a colour: went to %q, want the home page for a page that is no screen", got)
	}
	inventoried(t, "POST /preferences/sidebar", rec.take())
	if home := quick("/"); !strings.Contains(home.body, `data-erp-sidebar-value="graphite"`) {
		t.Error("a colour: want the side bar graphite")
	}

	if strings.Contains(quick("/cash").body, "erp-sidenav-remove") {
		t.Error("the screen's own page: want no button that removes it from those opened last")
	}
	elsewhere := quick("/")
	for _, want := range []string{`<form action="/preferences/recent/remove" class="erp-sidenav-recent" method="post">`, `<input name="return" type="hidden" value="/">`,
		`class="erp-sidenav-remove" id="erp-recent-remove-0" name="screen"`, `type="submit" value="/cash"`} {
		if !strings.Contains(elsewhere.body, want) {
			t.Errorf("another page: want %s in %s", want, elsewhere.body)
		}
	}
	rec.take()
	for _, name := range []string{"removed", "removed again"} {
		gone := b.do(http.MethodPost, "/preferences/recent/remove", url.Values{"csrf_token": {token}, "screen": {"/cash"}, "return": {"/"}})
		status(t, name, gone, http.StatusSeeOther)
		if got := gone.location(); got != "/" {
			t.Errorf("%s: went to %q, want the page it was sent from", name, got)
		}
		inventoried(t, "POST /preferences/recent/remove", rec.take())
		if after := quick("/"); strings.Contains(after.body, "Opened last") || !strings.Contains(after.body, "<p>Pinned</p>") {
			t.Errorf("%s: got %s, want no screens opened last and the pinned ones kept", name, after.body)
		}
		rec.take()
	}
	nowhere := b.do(http.MethodPost, "/preferences/recent/remove", url.Values{"csrf_token": {token}, "screen": {"/cash"}, "return": {"/nowhere"}})
	if got := nowhere.location(); nowhere.status != http.StatusSeeOther || got != "/" {
		t.Errorf("removed from a page that is no screen: got %d to %q, want 303 to the home page", nowhere.status, got)
	}
	holds(t, "opened again", text(quick("/cash").page(t).doc), "Opened last", "Cash")

	for name, form := range map[string]url.Values{
		"a screen the person may not open":        {"csrf_token": {token}, "pin": {"1"}, "return": {"/payments"}},
		"no colour":                               {"csrf_token": {token}, "sidebar": {"red"}, "return": {"/cash"}},
		"removing a screen the person cannot see": {"csrf_token": {token}, "screen": {"/payments"}, "return": {"/cash"}},
		"removing no screen":                      {"csrf_token": {token}, "screen": {""}, "return": {"/cash"}},
	} {
		path := "/preferences/pin"
		if form.Has("sidebar") {
			path = "/preferences/sidebar"
		}
		if form.Has("screen") {
			path = "/preferences/recent/remove"
		}
		status(t, name, b.do(http.MethodPost, path, form), http.StatusBadRequest)
	}

	unpin := b.do(http.MethodPost, "/preferences/pin", url.Values{"csrf_token": {token}, "pin": {"0"}, "return": {"/cash"}})
	status(t, "unpinned", unpin, http.StatusSeeOther)
	if strings.Contains(quick("/cash").body, "<p>Pinned</p>") {
		t.Error("unpinned: want no pinned screens")
	}
}
