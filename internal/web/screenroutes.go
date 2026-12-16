package web

import (
	"net/http"
	"slices"
)

// ScreenRoutes is the pattern of every route the screens register
// (screenRoutes), sorted (some routes are registered from maps, in no
// fixed order), for the browser suite's form
// ledger (internal/web/e2e, ADR-0052 As built 2026-12-16): a package
// outside this one cannot read the routes otherwise. Registering builds
// the handlers and never runs them, so a Server with nothing configured
// does.
func ScreenRoutes() []string {
	var patterns []string
	new(Server).screenRoutes(func(pattern string, _ http.HandlerFunc) { patterns = append(patterns, pattern) })
	slices.Sort(patterns)
	return patterns
}
