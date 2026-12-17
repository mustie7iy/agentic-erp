package web

import (
	"net/http"
	"testing"
)

// TestScreenRoutesAreInventoried: every route screenRoutes registers is a
// route of Screens, so a test outside the package (the crawl of
// internal/web/e2e, ADR-0052 As built 2026-12-16) reads the workspace's
// routes from Screens and misses none: a page it cannot place is a page
// whose API calls it cannot hold to their inventory.
func TestScreenRoutesAreInventoried(t *testing.T) {
	s, _ := testServer(t)
	s.screenRoutes(func(pattern string, _ http.HandlerFunc) {
		if _, ok := Screens[pattern]; !ok {
			t.Errorf("%s: registered by screenRoutes, got no entry in Screens, want its API calls listed", pattern)
		}
	})
}
