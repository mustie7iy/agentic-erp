package ui

import (
	"testing"
)

// TestShellPreferences: the person's pinned and recent screens become rows
// of their own navigation, in their order, a path the navigation does not
// offer left out (never a screen the side bar would not show); the pin is
// offered on a page of a screen, pressed when it is pinned, and not on
// the home page; without preferences there is nothing to show.
func TestShellPreferences(t *testing.T) {
	nav := NavFor(func(p string) bool { return p == "cash.position.read" })
	prefs := &Preferences{Pinned: []string{PaymentsPath, CashPath}, Recent: []string{"/nowhere", CashPath}, Sidebar: "stone"}
	out := Shell{Person: &Person{CSRF: "t"}, Nav: nav, Current: CashPath, Prefs: prefs}.shell(false)
	if got := rowPaths(out.Pinned); got != CashPath {
		t.Errorf("pinned: got %q, want %q alone", got, CashPath)
	}
	if got := rowPaths(out.Recent); got != CashPath {
		t.Errorf("recent: got %q, want %q alone", got, CashPath)
	}
	if out.Sidebar != "stone" {
		t.Errorf("colour: got %q, want stone", out.Sidebar)
	}
	if out.Prefs == nil || out.Prefs.PinAction != PinPath || !out.Prefs.Pinned || out.Prefs.SidebarAction != SidebarPath || out.Prefs.Path != CashPath {
		t.Errorf("forms: got %+v, want the pin pressed and the colours, back to %s", out.Prefs, CashPath)
	}
	if out.Prefs != nil && out.Prefs.RecentAction != RecentRemovePath {
		t.Errorf("forms: recent screens removed at %q, want %q", out.Prefs.RecentAction, RecentRemovePath)
	}
	home := Shell{Person: &Person{CSRF: "t"}, Nav: nav, Current: "/", Prefs: prefs}.shell(false)
	if home.Prefs == nil || home.Prefs.PinAction != "" {
		t.Errorf("home: got %+v, want the colours without the pin", home.Prefs)
	}
	if bare := (Shell{Person: &Person{CSRF: "t"}, Nav: nav, Current: CashPath}).shell(false); bare.Prefs != nil || bare.Pinned != nil {
		t.Errorf("no preferences: got %+v, want none", bare.Prefs)
	}
}
