package e2e

import (
	"bytes"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/web"
)

// The form ledger's watch (ledger_test.go, ADR-0052 As built 2026-12-16):
// every stack's workspace is watched, and each POST to a screen route is
// noted, by the test that built the stack, as the person's browser was
// answered: accepted, or refused with the form shown again and a message
// at a field. At the end of a test the ledger names, the notes must hold
// what the ledger says the test shows. The ledger is a table checked per
// test, not a tally the run adds up: the suite runs in parts on separate
// runners (scripts/screens-race.sh), and a test checks its own rows on
// whichever runner it runs.

// screenPosts finds the screen route a request is for, as the server's own
// mux would: one built from the same patterns.
var screenPosts = sync.OnceValue(func() *http.ServeMux {
	mux := http.NewServeMux()
	for _, p := range web.ScreenRoutes() {
		if strings.HasPrefix(p, http.MethodPost+" ") {
			mux.HandleFunc(p, func(http.ResponseWriter, *http.Request) {})
		}
	}
	return mux
})

// postRoute is the screen route r was sent to, "" for none.
func postRoute(r *http.Request) string {
	if r.Method != http.MethodPost {
		return ""
	}
	_, pattern := screenPosts().Handler(r)
	return pattern
}

// noted is what a test's stacks were sent, for one route: answers seen
// by the watch, and the sides roundTrip went through with all its checks.
type noted struct {
	accepted, refused, answered     bool
	trippedAccepted, trippedRefused bool
}

// notes are every running test's, by the test's name. A test's own are
// reset when its first stack is built, so a repeated run (-count) starts
// clean.
var notes = struct {
	sync.Mutex
	by      map[string]map[string]*noted
	watched map[*testing.T]bool
}{by: map[string]map[string]*noted{}, watched: map[*testing.T]bool{}}

// note records what happened to route for test.
func note(test, route string, fn func(*noted)) {
	notes.Lock()
	defer notes.Unlock()
	if notes.by[test] == nil {
		notes.by[test] = map[string]*noted{}
	}
	n := notes.by[test][route]
	if n == nil {
		n = &noted{}
		notes.by[test][route] = n
	}
	fn(n)
}

// notesOf is a copy of test's notes of route.
func notesOf(test, route string) noted {
	notes.Lock()
	defer notes.Unlock()
	if n := notes.by[test][route]; n != nil {
		return *n
	}
	return noted{}
}

// watch is the workspace's handler, watched for the ledger on behalf of
// t, which must be a test the ledger may name: a top-level one.
func watch(t *testing.T, h http.Handler) http.Handler {
	t.Helper()
	test := t.Name()
	if top, _, sub := strings.Cut(test, "/"); sub && len(rowsOf(top)) > 0 {
		t.Fatalf("%s builds a stack in a subtest; the form ledger names %s, so build it in the test itself, where the ledger checks it", test, top)
	}
	notes.Lock()
	first := !notes.watched[t]
	if first {
		notes.watched[t] = true
		notes.by[test] = map[string]*noted{}
	}
	notes.Unlock()
	if first {
		t.Cleanup(func() { checkNotes(t) })
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := postRoute(r)
		if route == "" {
			h.ServeHTTP(w, r)
			return
		}
		rec := &written{ResponseWriter: w}
		h.ServeHTTP(rec, r)
		switch outcome(rec) {
		case sentAccepted:
			note(test, route, func(n *noted) { n.accepted = true })
		case sentRefused:
			note(test, route, func(n *noted) { n.refused = true })
		case sentAnswered:
			note(test, route, func(n *noted) { n.answered = true })
		case sentOther: // a refusal of another kind, or a challenge: not evidence
		}
	})
}

// checkNotes fails t when it did not show what the ledger says it shows.
func checkNotes(t *testing.T) {
	t.Helper()
	if t.Skipped() || t.Failed() {
		return // nothing shown, or the failure already said why
	}
	test := t.Name()
	notes := map[string]noted{}
	for _, route := range rowsOf(test) {
		notes[route] = notesOf(test, route)
	}
	for _, p := range notesProblems(test, formLedger, notes) {
		t.Error(p)
	}
}

// notesProblems are the rows of ledger naming test that its notes, by
// route, do not hold.
func notesProblems(test string, ledger map[string]evidence, notes map[string]noted) []string {
	var out []string
	for _, route := range slices.Sorted(maps.Keys(ledger)) {
		ev, got := ledger[route], notes[route]
		accepted := got.accepted || (ev.answered && got.answered)
		if ev.accepted == test && (!accepted || (ev.trip && !got.trippedAccepted)) {
			out = append(out, fmt.Sprintf("form ledger: %s names %s as sending it and seeing it accepted%s; the watch saw no such answer (%+v)", route, test, how(ev), got))
		}
		if ev.refused == test && (!got.refused || (ev.trip && !got.trippedRefused)) {
			out = append(out, fmt.Sprintf("form ledger: %s names %s as sending it wrong and seeing the message at a field%s; the watch saw no such answer (%+v)", route, test, how(ev), got))
		}
	}
	return out
}

// how says how a ledger row's evidence is shown.
func how(ev evidence) string {
	if ev.trip {
		return ", through roundTrip"
	}
	return ""
}

// rowsOf are the routes whose ledger row names test, sorted.
func rowsOf(test string) []string {
	var out []string
	for _, route := range slices.Sorted(maps.Keys(formLedger)) {
		if ev := formLedger[route]; ev.accepted == test || ev.refused == test {
			out = append(out, route)
		}
	}
	return out
}

// sent is how the workspace answered a form.
type sent int

const (
	sentOther    sent = iota
	sentAccepted      // sent on to another page (303), not to sign in
	sentRefused       // the form again (422) with a message at a field
	sentAnswered      // a page (200) that sends the person nowhere: a result, accepted only on a row that says so (evidence.answered)
)

// outcome reads the answer: a redirect that is not to sign in is an
// accepted form (a step-up's challenge sends the person to sign in); a
// 422 whose page marks a field invalid is a refused one; a page (200)
// that is no continue page on to sign in (a meta refresh) answers the
// form where it stands, which only a row marked answered takes for its
// acceptance.
func outcome(a *written) sent {
	switch {
	case a.status == http.StatusSeeOther && !strings.HasPrefix(a.Header().Get("Location"), "/login"):
		return sentAccepted
	case a.status == http.StatusUnprocessableEntity && bytes.Contains(a.body.Bytes(), []byte(`aria-invalid="true"`)):
		return sentRefused
	case a.status == http.StatusOK && !bytes.Contains(a.body.Bytes(), []byte(`http-equiv="refresh"`)):
		return sentAnswered
	}
	return sentOther
}

// written is a response as it is written, kept for outcome.
type written struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (a *written) WriteHeader(code int) {
	if a.status == 0 {
		a.status = code
	}
	a.ResponseWriter.WriteHeader(code)
}

func (a *written) Write(b []byte) (int, error) {
	if a.status == 0 {
		a.status = http.StatusOK
	}
	if a.status == http.StatusUnprocessableEntity || a.status == http.StatusOK {
		a.body.Write(b)
	}
	return a.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection's writer (the
// capture's streamed upload sets its deadlines through it).
func (a *written) Unwrap() http.ResponseWriter { return a.ResponseWriter }
