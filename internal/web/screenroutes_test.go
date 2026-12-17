package web

import (
	"net/http"
	"strings"
	"testing"
)

// TestScreenRoutesListed: ScreenRoutes lists what screenRoutes registers,
// each pattern once and naming its method, POST forms among them, so the
// browser suite's form ledger reads every form (internal/web/e2e).
func TestScreenRoutesListed(t *testing.T) {
	seen, posts := map[string]bool{}, 0
	for _, p := range ScreenRoutes() {
		if seen[p] {
			t.Errorf("%s: listed twice", p)
		}
		seen[p] = true
		method, _, _ := strings.Cut(p, " ")
		if method != http.MethodGet && method != http.MethodPost {
			t.Errorf("%s: got method %q, want GET or POST", p, method)
		}
		if method == http.MethodPost {
			posts++
		}
	}
	if posts == 0 {
		t.Error("got no POST route, want the screens' forms")
	}
}
