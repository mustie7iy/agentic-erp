package e2e

import (
	"fmt"
	"strings"
	"testing"
)

// The round trips of the person's preferences (product owner 2026-12-21,
// ADR-0085 As built shellnav): the form a page sends once loaded, which
// records the page's screen as opened and answers with the side bar's
// pinned and recent screens, the header's pin and the account menu's
// colours; the pin, which pins the page's screen; and a colour, which
// sets the side bar's; and the button of a screen opened last, which
// removes it from them (lane recentrm). Each is a button or loaded by
// the page, nothing typed, so none has a wrong input to refuse.

// prefsHeld are the person's preferences as the API holds them: "pinned
// P; recent R; sidebar S".
func prefsHeld(t *testing.T, s stack) string {
	t.Helper()
	_, got := apiRead(t, s, s.ten.Human, "/v1/me/preferences")
	join := func(k string) string {
		raw, _ := got[k].([]any) // an absent list holds none
		var out []string
		for _, p := range raw {
			out = append(out, fmt.Sprint(p))
		}
		return strings.Join(out, " ")
	}
	return fmt.Sprintf("pinned %s; recent %s; sidebar %v", join("pinned"), join("recent"), got["sidebar"])
}

// TestRoundTripsOfPreferences: the companies' page loads the person's
// preferences, the companies recorded as opened last; the pin pins them,
// and Graphite is chosen for the side bar, each read back through the API
// and in the next fragment; the organisational units, opened too, are
// removed from the screens opened last by their button on the companies'
// page, gone from the API's list and the next fragment, and back once
// opened again.
func TestRoundTripsOfPreferences(t *testing.T) {
	endToEnd(t)
	s := newStack(t)
	v := visiting(t, s)
	held := func(t *testing.T) string { t.Helper(); return prefsHeld(t, s) }
	const page = "/companies"
	quick := func(t *testing.T, v *visitor) reply {
		t.Helper()
		return formOf(t, v.get(page), "erp-quick").submit(v, nil)
	}

	roundTrip(t, v, trip{route: "POST /preferences/quick", page: page, form: "erp-quick", answered: true,
		read: held, want: "pinned ; recent /companies; sidebar indigo", done: "Opened last", list: page})

	roundTrip(t, v, trip{route: "POST /preferences/pin", page: "/preferences/quick", reach: quick, form: "/preferences/pin", press: "erp-pin-switch",
		read: held, want: "pinned /companies; recent /companies; sidebar indigo", done: "Acme GmbH", list: page})
	shows(t, quick(t, v), "Pinned")

	roundTrip(t, v, trip{route: "POST /preferences/sidebar", page: "/preferences/quick", reach: quick, form: "/preferences/sidebar", press: "erp-sidebar-graphite",
		read: held, want: "pinned /companies; recent /companies; sidebar graphite", done: "Acme GmbH", list: page})
	if r := quick(t, v); !strings.Contains(r.body, `data-erp-sidebar-value="graphite"`) {
		t.Errorf("the next fragment: got %s, want the side bar's colour graphite", r.body)
	}

	const units = "/org-units"
	visit := func(t *testing.T, path string) reply {
		t.Helper()
		return formOf(t, v.get(path), "erp-quick").submit(v, nil)
	}
	visit(t, units)
	if got := held(t); got != "pinned /companies; recent /org-units /companies; sidebar graphite" {
		t.Fatalf("two screens opened: the API holds %q", got)
	}
	// The companies' page records its own visit, then draws the units
	// with their button; its own row has none.
	roundTrip(t, v, trip{route: "POST /preferences/recent/remove", page: "/preferences/quick", reach: quick, form: "/preferences/recent/remove", press: "erp-recent-remove-1",
		read: held, want: "pinned /companies; recent /companies; sidebar graphite", done: "Acme GmbH", list: page})
	if r := quick(t, v); strings.Contains(r.body, `value="`+units+`"`) || strings.Contains(r.body, "erp-sidenav-remove") {
		t.Errorf("the next fragment: got %s, want the units gone and no button for the page's own screen", r.body)
	}
	if r := visit(t, units); !strings.Contains(r.body, `href="`+page+`"`) || !strings.Contains(r.body, `name="screen"`) {
		t.Errorf("the units opened again: got %s, want the companies among those opened last with their button", r.body)
	}
	if got := held(t); got != "pinned /companies; recent /org-units /companies; sidebar graphite" {
		t.Errorf("the units opened again: the API holds %q, want them back, the newest", got)
	}
}
