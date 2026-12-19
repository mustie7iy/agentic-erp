package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// trip is a form's round trip as roundTrip runs it: the person fills in
// the form the page draws, gets one field wrong, sees the form again with
// the message at that field and what they typed kept, corrects it, sends
// it, and finds the result on the list, on the detail page and in the
// API's own answer (ADR-0052 As built 2026-12-16).
type trip struct {
	route string // the POST route the form is sent to, as routes.go registers it
	// page is the page that draws the form, which the person opens; with
	// reach set it is only where the drawing form's answer stands (the
	// preview's path), opened by nothing and read by no check.
	page string
	// reach is how the person comes to the form when no page they open
	// draws it: the answer of another form they send (a preview's, which
	// draws the post of what it shows); nil: page is opened. It never goes
	// with stepUp: the sign-in comes back to page, which would not draw
	// the form again.
	reach func(t *testing.T, v *visitor) reply
	form  string // the form's id, or its action's path for a form without one
	// press is the id of the submit button the person clicks, which sends
	// its own name and value, to its own formaction when it names one; ""
	// for the form's only button, which sends nothing of its own.
	press string
	// wrong is what the person types first, a wrong value in field among
	// it, with wrongFiles chosen; nil for a form with nothing a person can
	// get wrong (an action button, whose ledger row waives the refusal):
	// then the round trip is the accepted side alone.
	wrong      map[string]string
	wrongFiles map[string]upload
	field      string            // the field the refusal's message is at
	right      map[string]string // what the person types then, into the form shown again
	files      map[string]upload // the files chosen then
	// read is what the API holds of what the form writes, read through the
	// API, never the pages; want is its answer once the form is accepted.
	read func(t *testing.T) string
	want string
	// stepUp: the API asks for a fresh sign-in with a second factor before
	// the form's write, which keeps the form and sends nothing (ADR-0052 As
	// built: step-up); the person signs in and sends it again.
	stepUp bool
	// answered: the form is answered with its result on a page of its own
	// (200), drawn from the API's answer, rather than sending the person on
	// to the result: a run, an evaluation or a webhook's signing key, whose
	// answer is not kept as a page to come back to.
	answered bool
	// answer checks what else the page the person is answered with holds
	// beyond what done says (a signing key drawn once); nil: nothing more.
	answer func(t *testing.T, r reply)
	done   string   // what the page the person is sent on to (or answered with) says
	detail string   // the detail page that shows the result; "": the page the person is sent on to
	shown  []string // what the detail page shows of it
	list   string   // the list page that shows the result
	listed []string // what the list shows of it; nil: shown
}

// roundTrip runs tr as the person v and notes it for the form ledger,
// which must name t's test for tr.route as a round trip.
func roundTrip(t *testing.T, v *visitor, tr trip) {
	t.Helper()
	test, _, _ := strings.Cut(t.Name(), "/")
	if ev := formLedger[tr.route]; !ev.trip || (ev.accepted != test && ev.refused != test) {
		t.Fatalf("form ledger: no round trip of %s names %s; add it to the ledger (formledger_test.go)", tr.route, test)
	} else if ev.answered != tr.answered {
		t.Fatalf("form ledger: %s's row says answered %v, its round trip %v", tr.route, ev.answered, tr.answered)
	}
	if tr.reach != nil && tr.stepUp {
		t.Fatalf("%s: a trip reached through another form's answer cannot come back to it after a step-up", tr.route)
	}
	v = v.in(t)
	at := &attempts{tr: tr, before: tr.read(t)}
	drawn := tr.reach
	if drawn == nil {
		drawn = func(_ *testing.T, v *visitor) reply { return v.get(tr.page) }
	}
	f := tr.formOf(t, drawn(t, v))
	if route := routeOfAction(t, f); route != tr.route {
		t.Fatalf("form %s is sent to %s, want %s", tr.form, route, tr.route)
	}
	if tr.wrong != nil {
		f = at.refusedAtField(t, v, f)
		note(test, tr.route, func(n *noted) { n.trippedRefused = true })
	}
	r := at.send(t, v, f, tr.right, tr.files)
	if tr.stepUp != at.challenged {
		t.Errorf("%s: asked for a step-up %v, want %v", tr.route, at.challenged, tr.stepUp)
	}
	landed := r
	switch {
	case tr.answered && r.status != http.StatusOK:
		t.Fatalf("%s: got %d to %q, want 200 and the result on the page (%s)", tr.route, r.status, r.location(), mainText(r))
	case !tr.answered && r.status != http.StatusSeeOther:
		t.Fatalf("%s: got %d to %q, want 303 on to the result (%s)", tr.route, r.status, r.location(), mainText(r))
	case !tr.answered:
		landed = v.follow(r)
	}
	shows(t, landed, tr.done)
	if tr.answer != nil {
		tr.answer(t, landed)
	}
	detail := landed
	if tr.detail != "" {
		detail = v.get(tr.detail)
	}
	shows(t, detail, tr.shown...)
	listed := tr.listed
	if listed == nil {
		listed = tr.shown
	}
	shows(t, v.get(tr.list), listed...)
	if got := tr.read(t); got != tr.want {
		t.Errorf("%s: the API holds %q once accepted, want %q", tr.route, got, tr.want)
	}
	note(test, tr.route, func(n *noted) { n.trippedAccepted = true })
}

// formOf is the trip's form on r's page, its button pressed.
func (tr trip) formOf(t *testing.T, r reply) *form {
	t.Helper()
	f := formOf(t, r, tr.form)
	if tr.press != "" {
		f.press(t, tr.press)
	}
	return f
}

// attempts are a round trip's sendings of its form: the API's state before
// the first, which every refused or challenged one leaves as it was, and
// whether the API asked for a step-up.
type attempts struct {
	tr         trip
	before     string
	challenged bool
}

// send types values into f and sends it with files, through a step-up's
// sign-in when the API asks for one.
func (at *attempts) send(t *testing.T, v *visitor, f *form, values map[string]string, files map[string]upload) reply {
	t.Helper()
	for name, value := range values {
		f.set(t, name, value)
	}
	r := f.submit(v, files)
	if !challenge(r) {
		return r
	}
	if at.challenged {
		t.Fatalf("%s: asked for a step-up again right after one", at.tr.route)
	}
	at.challenged = true
	return at.throughStepUp(t, v, r, values).submit(v, files)
}

// challenge says whether r sends the person to sign in: a redirect there,
// or the continue page that leads there from a form (signInAgain).
func challenge(r reply) bool {
	return (r.status == http.StatusSeeOther && strings.HasPrefix(r.location(), "/login")) ||
		(r.status == http.StatusOK && refreshTarget(r.doc) != "")
}

// refusedAtField sends tr.wrong and checks the refusal: the form again,
// 422, the message at tr.field, everything typed kept and nothing
// written. It returns the form shown again.
func (at *attempts) refusedAtField(t *testing.T, v *visitor, f *form) *form {
	t.Helper()
	tr := at.tr
	r := at.send(t, v, f, tr.wrong, tr.wrongFiles)
	if r.status != http.StatusUnprocessableEntity {
		t.Fatalf("%s with %s wrong: got %d, want 422 and the form again (%s)", tr.route, tr.field, r.status, mainText(r))
	}
	again := tr.formOf(t, r)
	if msg := fieldMessage(again, tr.field); msg == "" {
		t.Errorf("%s with %s wrong: got no message at the field (%s)", tr.route, tr.field, mainText(r))
	}
	at.kept(t, "refused", again, tr.wrong)
	return again
}

// kept checks that f shows what was typed and that the API holds what it
// held before.
func (at *attempts) kept(t *testing.T, when string, f *form, typed map[string]string) {
	t.Helper()
	for name, value := range typed {
		if !f.holds(t, name, value) {
			t.Errorf("%s %s: field %s does not show %q as typed", at.tr.route, when, name, value)
		}
	}
	if got := at.tr.read(t); got != at.before {
		t.Errorf("%s %s: the API holds %q, want %q as before (nothing written)", at.tr.route, when, got, at.before)
	}
}

// throughStepUp follows a step-up's challenge: the person is sent to sign
// in again, confirms the second factor, and is back on the form's page
// with the form as they typed it and nothing sent. It returns that form.
func (at *attempts) throughStepUp(t *testing.T, v *visitor, r reply, typed map[string]string) *form {
	t.Helper()
	if r.status == http.StatusOK {
		r = v.get(refreshTarget(r.doc))
	}
	ask := v.follow(r)
	if !strings.Contains(mainText(ask), "Confirm second factor") {
		t.Fatalf("%s: the challenge led to %s, want the second factor's page", at.tr.route, ask.url)
	}
	q := ask.url.Query()
	q.Set(authntest.SecondFactorParam, "confirmed")
	confirmed := *ask.url
	confirmed.RawQuery = q.Encode()
	back := v.follow(v.get(confirmed.String()))
	if target := refreshTarget(back.doc); target != "" {
		back = v.follow(v.get(target))
	}
	if page, _, _ := strings.Cut(at.tr.page, "?"); back.url.Path != page {
		t.Fatalf("%s: the sign-in came back to %s, want the form's page %s", at.tr.route, back.url.Path, page)
	}
	shows(t, back, "Sign-in confirmed. Check and submit again.")
	f := at.tr.formOf(t, back)
	at.kept(t, "after the step-up", f, typed)
	return f
}

// routeOfAction is the screen route f is sent to.
func routeOfAction(t *testing.T, f *form) string {
	t.Helper()
	action, err := f.page.Parse(f.action)
	if err != nil {
		t.Fatal(err)
	}
	return postRoute(&http.Request{Method: http.MethodPost, URL: &url.URL{Path: action.Path}, Host: action.Host})
}

// fieldMessage is the message at the form's field of the name: the text
// of the error its aria-describedby names, "" when it is not marked
// invalid.
func fieldMessage(f *form, name string) string {
	for _, fl := range f.fields {
		if fl.name != name || attrValue(fl.node, "aria-invalid") != "true" {
			continue
		}
		for _, id := range strings.Fields(attrValue(fl.node, "aria-describedby")) {
			if strings.HasSuffix(id, "-error") {
				if n := byID(root(fl.node), id); n != nil {
					return text(n)
				}
			}
		}
	}
	return ""
}

// root is the document n is in.
func root(n *html.Node) *html.Node {
	for n.Parent != nil {
		n = n.Parent
	}
	return n
}

// mainText is the text of r's main element (the whole page's without
// one), for checks and for what a failure says.
func mainText(r reply) string {
	var m *html.Node
	walkNodes(r.doc, func(n *html.Node) {
		if m == nil && n.Data == "main" {
			m = n
		}
	})
	if m == nil {
		return text(r.doc)
	}
	return text(m)
}

// shows checks that r is a page (200) whose main element says each text.
func shows(t *testing.T, r reply, texts ...string) {
	t.Helper()
	if r.status != http.StatusOK {
		t.Errorf("%s: got %d, want 200", r.url.Path, r.status)
		return
	}
	got := mainText(r)
	for _, want := range texts {
		if !strings.Contains(got, want) {
			t.Errorf("%s: got %q, want it to show %q", r.url.Path, got, want)
		}
	}
}

// apiRead is the API's answer to a GET of path, as who, with a token of
// the stack's own provider (the fixture's no longer signs the tenant's
// people in once the stack is built): the test reading the API itself,
// never through the workspace's pages.
func apiRead(t *testing.T, s stack, who pgtest.Actor, path string) (int, map[string]any) {
	t.Helper()
	return apiDo(t, s, who, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
}

// apiDo is the API's answer to req, sent as who with a token of the
// stack's own provider.
func apiDo(t *testing.T, s stack, who pgtest.Actor, req *http.Request) (int, map[string]any) {
	t.Helper()
	req.Header.Set("Authorization", "Bearer "+s.is.TokenFor(t, authntest.User{Tenant: s.ten.ID, Subject: who.Subject}, uuid.NewString()))
	rec := httptest.NewRecorder()
	s.api.Handler.ServeHTTP(rec, req)
	var body map[string]any
	if rec.Body.Len() > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: %v in %s", req.Method, req.URL.Path, err, rec.Body)
		}
	}
	return rec.Code, body
}
