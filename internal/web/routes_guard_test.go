package web

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// wildcard is a pattern's wildcard segment, {id} or {path...}.
var wildcard = regexp.MustCompile(`\{[^}]*\}`)

// TestScreenRoutesAreGuarded walks every route the screens register
// (routes.go's screenRoutes) through the real server: each names its
// method, GET or POST; none answers a browser that is not signed in but
// by sending it to sign in; and no POST reaches its handler without the
// session's CSRF token. The screens' routes change under the screens'
// lighter gates (06 §6.5, ADR-0053 As built 2026-12-09), so the guards a
// route must carry are held here, in a file whose own change takes the
// full ones (scripts/ci-changes.sh).
func TestScreenRoutesAreGuarded(t *testing.T) {
	s := newStack(t, stackOptions{})
	var patterns []string
	s.srv.screenRoutes(func(pattern string, _ http.HandlerFunc) { patterns = append(patterns, pattern) })
	if len(patterns) == 0 {
		t.Fatal("screenRoutes registered no route")
	}
	anonymous, person := s.browser(), s.browser()
	person.signIn()
	for _, pattern := range patterns {
		t.Run(pattern, func(t *testing.T) {
			method, path, ok := strings.Cut(pattern, " ")
			if !ok || (method != http.MethodGet && method != http.MethodPost) {
				t.Fatalf("got the pattern %q, want one that names its method, GET or POST", pattern)
			}
			path = wildcard.ReplaceAllString(path, uuid.NewString())
			var form url.Values
			if method == http.MethodPost {
				form = url.Values{}
			}
			if r := anonymous.do(method, path, form); r.status != http.StatusSeeOther || !strings.HasPrefix(r.location(), "/login?") {
				t.Errorf("not signed in: got %d to %q, want 303 to the sign-in", r.status, r.location())
			}
			if method != http.MethodPost {
				return
			}
			// 403 with this page is the CSRF refusal's alone (signin.go's
			// refused): do sends the request as the same origin's, so
			// CrossOriginProtection lets it through, and an API refusal has
			// its own page.
			if r := person.do(method, path, form); r.status != http.StatusForbidden || !strings.Contains(r.body, "This request was refused") {
				t.Errorf("signed in, without the CSRF token: got %d, want 403 and the refusal's page", r.status)
			}
		})
	}
	if s.sessions() != 1 {
		t.Errorf("got %d sessions, want the person's alone, kept", s.sessions())
	}
}
