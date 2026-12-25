package web

import (
	"io"
	"maps"
	"net/http"
	"net/url"
	"testing"
)

// TestPreferencesFailures: a fragment whose preferences cannot be read
// leaves the page without them; a pin or a colour whose person, preferences or
// change the API does not give is unavailable, and one refused as stale
// (another tab's change came first) goes back to the page, dropped; the
// same holds for the removal of a screen opened last.
func TestPreferencesFailures(t *testing.T) {
	t.Parallel()
	me := answer(200, meJSON("cash.position.read"))
	prefs := answer(200, `{"pinned":["/payment-runs","/cash"],"recent":[],"sidebar":"stone","version":3}`)
	failing := answer(500, problemJSON(500, "platform.internal"))
	pin := url.Values{"pin": {"1"}, "return": {"/cash"}}
	colour := url.Values{"sidebar": {"stone"}, "return": {"/cash"}}
	remove := url.Values{"screen": {"/cash"}, "return": {"/cash"}}
	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		path   string
		form   url.Values
		want   int
	}{
		"the pin's person":          {map[string]http.HandlerFunc{"GET /v1/me": failing}, "/preferences/pin", pin, http.StatusServiceUnavailable},
		"the colour's person":       {map[string]http.HandlerFunc{"GET /v1/me": failing}, "/preferences/sidebar", colour, http.StatusServiceUnavailable},
		"the preferences":           {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": failing}, "/preferences/pin", pin, http.StatusServiceUnavailable},
		"the colour's preferences":  {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": failing}, "/preferences/sidebar", colour, http.StatusServiceUnavailable},
		"the change":                {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": prefs, "PATCH /v1/me/preferences": failing}, "/preferences/pin", pin, http.StatusServiceUnavailable},
		"the removal's person":      {map[string]http.HandlerFunc{"GET /v1/me": failing}, "/preferences/recent/remove", remove, http.StatusServiceUnavailable},
		"the removal's preferences": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": failing}, "/preferences/recent/remove", remove, http.StatusServiceUnavailable},
		"the removal":               {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": prefs, "PATCH /v1/me/preferences": failing}, "/preferences/recent/remove", remove, http.StatusServiceUnavailable},
		"a removal another tab came before": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": prefs, "PATCH /v1/me/preferences": answer(412, problemJSON(412, "request.version_mismatch"))},
			"/preferences/recent/remove", remove, http.StatusSeeOther},
		"nothing to change, none sent": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": answer(200, `{"pinned":["/cash"],"recent":[],"sidebar":"indigo","version":2}`),
			"PATCH /v1/me/preferences": failing}, "/preferences/pin", pin, http.StatusSeeOther},
		"a change another tab came before": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": prefs, "PATCH /v1/me/preferences": answer(412, problemJSON(412, "request.version_mismatch"))}, "/preferences/sidebar", colour, http.StatusSeeOther},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			form := maps.Clone(tc.form)
			form.Set("csrf_token", token)
			status(t, name, b.do(http.MethodPost, tc.path, form), tc.want)
		})
	}

	t.Run("pins no longer offered", func(t *testing.T) {
		t.Parallel()
		hidden := `"/h1","/h2","/h3","/h4","/h5","/h6","/h7","/h8","/h9","/h10","/h11","/h12"`
		sent := make(chan string, 1)
		_, b, token := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": me,
			"GET /v1/me/preferences": answer(200, `{"pinned":[`+hidden+`],"recent":[],"sidebar":"indigo","version":4}`),
			"PATCH /v1/me/preferences": func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body) // a test's own stub: an unread body fails the comparison below
				sent <- string(body)
				answer(200, `{"pinned":["/cash"],"recent":[],"sidebar":"indigo","version":5}`)(w, r)
			}}})
		status(t, "pinned", b.do(http.MethodPost, "/preferences/pin", url.Values{"csrf_token": {token}, "pin": {"1"}, "return": {"/cash"}}), http.StatusSeeOther)
		if got := <-sent; got != `{"pinned":["/cash"]}` {
			t.Errorf("sent %s, want the twelve screens the person may no longer open dropped and the screen pinned", got)
		}
	})

	t.Run("the removal sent", func(t *testing.T) {
		t.Parallel()
		sent := make(chan string, 1)
		_, b, token := stubStack(t, &stubbed{routes: map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": prefs,
			"PATCH /v1/me/preferences": func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body) // a test's own stub: an unread body fails the comparison below
				sent <- string(body)
				answer(200, `{"pinned":["/payment-runs","/cash"],"recent":[],"sidebar":"stone","version":3}`)(w, r)
			}}})
		status(t, "removed", b.do(http.MethodPost, "/preferences/recent/remove", url.Values{"csrf_token": {token}, "screen": {"/cash"}, "return": {"/cash"}}), http.StatusSeeOther)
		if got := <-sent; got != `{"recent_removed":["/cash"]}` {
			t.Errorf("sent %s, want the screen alone removed, the pins untouched", got)
		}
	})

	for name, tc := range map[string]struct {
		routes map[string]http.HandlerFunc
		want   int
	}{
		"the fragment's person":      {map[string]http.HandlerFunc{"GET /v1/me": failing}, http.StatusServiceUnavailable},
		"the fragment's preferences": {map[string]http.HandlerFunc{"GET /v1/me": me, "GET /v1/me/preferences": failing}, http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, b, token := stubStack(t, &stubbed{routes: tc.routes})
			got := b.do(http.MethodPost, "/preferences/quick?at=%2Fnowhere", url.Values{"csrf_token": {token}})
			status(t, name, got, tc.want)
			if tc.want == http.StatusOK && got.body != "" {
				t.Errorf("got %q, want nothing in place of the placeholder", got.body)
			}
		})
	}
}
