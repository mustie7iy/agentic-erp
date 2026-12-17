package e2e

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

// kindsSite is a stand-in workspace whose pages each do one thing the
// crawl must find, on routes of the workspace's own (web.Screens).
var kindsSite = map[string]struct {
	status int
	body   string
}{
	"/": {200, `<html><body><nav class="erp-sidenav"><a href="/approvals">Approvals</a>
		<span class="erp-sidenav-item erp-sidenav-item--soon">Soon</span></nav><main>
		<a href="/invoices">500</a> <a href="/no/such/page">404</a> <a href="/journal">dead end</a> <a href="/payments">empty</a>
		<a href="/bank">forms</a> <a href="/suppliers">refused</a> <a href="/close">signs out</a> <a href="/reports">400</a>
		<a href="/cash">calls</a> <a href="/journal/new">ways on</a> <a href="/templates">leads on</a> <a href="/disputes">loops</a> <a href="#main">here</a></main></body></html>`},
	"/journal/new": {200, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav>
		<div hx-get="/payments/0192/progress" hx-trigger="load"></div> <div hx-get="/bank/statements/0192" hx-trigger="load"></div>
		<iframe src="/invoices/0192/document"></iframe>
		<form method="post" action="/journal/new"><input type="hidden" name="csrf_token" value="t">
		<button formaction="/journal/nowhere">File</button></form></body></html>`},
	"/approvals": {403, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav>refused</body></html>`},
	"/invoices":  {500, `oops`},
	"/journal":   {200, `<html><body><main><p>Nothing to do here, and no way on.</p></main></body></html>`},
	"/payments":  {200, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav><div class="erp-table-wrap"> </div></body></html>`},
	"/bank": {200, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav>
		<form method="post" action="/bank/statements"><button>Import</button></form>
		<form method="post" action="/nowhere"><input type="hidden" name="csrf_token" value="t"></form></body></html>`},
	"/suppliers": {403, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav>refused</body></html>`},
	"/reports":   {400, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav>bad</body></html>`},
	"/cash":      {200, `<html><body><nav class="erp-sidenav"><a href="/">Home</a></nav></body></html>`},
}

// TestCrawlerFindsEachKind: the crawl finds each kind of finding it
// names, on a stand-in workspace that shows one of each, so a check that
// stopped finding its kind fails here and not silently in TestCrawl; a
// route that leads on by a redirect to a page that answers is reached.
func TestCrawlerFindsEachKind(t *testing.T) {
	var mu sync.Mutex
	var pending []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/close":
			http.Redirect(w, r, "/login?return=/close", http.StatusSeeOther)
			return
		case "/templates": // a route that leads on to a page that answers: reached, no orphan
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		case "/disputes": // a loop, cut at the hop limit on no page: not reached
			http.Redirect(w, r, "/disputes", http.StatusSeeOther)
			return
		}
		switch r.URL.Path {
		case "/payments/0192/progress": // a poll's run ended: htmx loads its page, which is gone
			w.Header().Set("HX-Redirect", "/payments/0193")
			w.WriteHeader(http.StatusNoContent)
			return
		case "/bank/statements/0192": // the session ended under htmx
			w.Header().Set("HX-Redirect", "/login?return=/bank")
			w.WriteHeader(http.StatusNoContent)
			return
		case "/invoices/0192/document":
			http.Error(w, "oops", http.StatusInternalServerError)
			return
		}
		if r.URL.Path == "/cash" {
			mu.Lock()
			pending = append(pending, "notInTheInventory")
			mu.Unlock()
		}
		page, ok := kindsSite[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(page.status)
		_, _ = w.Write([]byte(page.body)) // a failed write fails the crawl's read, which the test reports
	}))
	t.Cleanup(srv.Close)
	base, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	c := newCrawler("tester", personClient(srv.Client()), base, newRoutes())
	c.calls = func() []string {
		mu.Lock()
		defer mu.Unlock()
		called := pending
		pending = nil
		return called
	}
	c.run(t.Context())
	all := crawlRun{crawls: []*crawler{c}, took: time.Second}.findings()
	for _, want := range []finding{
		{Route: "GET /invoices", Kind: kindServer}, {Route: "GET /no/such/page", Kind: kindNotFound}, {Route: "GET /reports", Kind: kindStatus},
		{Route: "GET /suppliers", Kind: kindRefused}, {Route: "GET /journal", Kind: kindDeadEnd}, {Route: "GET /payments", Kind: kindEmpty},
		{Route: "POST /bank/statements", Kind: kindForm}, {Route: "POST /nowhere", Kind: kindForm}, {Route: "GET /journal/entries", Kind: kindOrphan}, {Route: "GET /approvals", Kind: kindNav},
		{Route: "nav Soon", Kind: kindNav}, {Route: "GET /payments/{id}", Kind: kindNotFound},
		{Route: "GET /bank/statements/{id}", Kind: kindSignedOut}, {Route: "GET /invoices/{id}/document", Kind: kindServer},
		{Route: "POST /journal/nowhere", Kind: kindForm}, {Route: "GET /cash", Kind: kindCalls}, {Route: "GET /close", Kind: kindSignedOut},
		{Route: "GET /disputes", Kind: kindOrphan}, {Route: "GET /disputes", Kind: kindStatus},
	} {
		want.Actor = "tester"
		if want.Kind == kindOrphan {
			want.Actor = "everyone"
		}
		if _, ok := all[want.key()]; !ok {
			t.Errorf("got no finding %s, want one", want.key())
		}
	}
	if f, ok := all[finding{Route: "GET /templates", Actor: "everyone", Kind: kindOrphan}.key()]; ok {
		t.Errorf("a route reached through its redirect: got %s, want it reached", f.literal())
	}
}
