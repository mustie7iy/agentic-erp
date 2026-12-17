package e2e

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/web"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The crawl (product owner 2026-12-16: "I want agent to run and conduct
// tests on each screen for each user. Screen must not end in dead end.";
// ADR-0052 As built 2026-12-16) signs in as a person, starts at the home
// page and follows every link of the workspace it is shown, over plain
// HTTP with the pages' HTML parsed, GET alone: it never sends a form. Each
// kind below is something a page must not do.
const (
	kindServer    = "5xx"           // a page answered with a server error
	kindNotFound  = "404"           // a link led to no page
	kindStatus    = "4xx"           // a link led to another client error (400, 409, 422, …)
	kindRefused   = "refused-link"  // a link shown to the person led to a refusal for them
	kindDeadEnd   = "dead-end"      // a page with no navigation and no way back
	kindEmpty     = "empty-list"    // a list with no rows and no empty-state text
	kindForm      = "form"          // a form whose action is no route, or a POST without the CSRF field
	kindOrphan    = "orphan"        // a screen route without parameters no person reaches by links
	kindNav       = "nav-nowhere"   // a navigation row shown that leads nowhere
	kindCalls     = "uninventoried" // a page called an API operation its route's Screens entry does not list
	kindSignedOut = "signed-out"    // a page sent a signed-in person back to sign in
)

// finding is one thing a page must not do, as the known list names it:
// the route (a pattern of Screens, or the path of a link to no route),
// the actor and the kind; Note says where it was seen.
type finding struct{ Route, Actor, Kind, Note string }

func (f finding) key() string { return f.Route + " | " + f.Actor + " | " + f.Kind }

// literal is the finding as a line of the known list.
func (f finding) literal() string {
	return fmt.Sprintf("{%q, %q, %q, %q},", f.Route, f.Actor, f.Kind, f.Note)
}

// routes places a path on the workspace's routes: the patterns of
// web.Screens, which TestScreenRoutesAreInventoried (internal/web) holds
// to every route screenRoutes registers, and the service's status page.
type routes struct{ mux *http.ServeMux }

func newRoutes() routes {
	mux := http.NewServeMux()
	for _, p := range slices.Sorted(maps.Keys(web.Screens)) {
		mux.Handle(p, http.NotFoundHandler())
	}
	mux.Handle("GET /health", http.NotFoundHandler())
	return routes{mux: mux}
}

// match is the pattern that serves method at u, "" for none.
func (r routes) match(method string, u *url.URL) string {
	_, pattern := r.mux.Handler(&http.Request{Method: method, URL: &url.URL{Path: u.Path}, Host: u.Host})
	return pattern
}

// screens are the GET routes without parameters: every one is a page some
// person reaches by links, or an orphan.
func screens() []string {
	var out []string
	for p := range web.Screens {
		if strings.HasPrefix(p, "GET ") && !strings.Contains(strings.ReplaceAll(p, "{$}", ""), "{") {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// skipped are the paths the crawl does not follow: the sign-in's own (a
// GET of /login starts a sign-in), sign-out's page and the static files.
func skipped(path string) bool {
	for _, p := range []string{"/login", "/callback", "/signed-out", "/static/", "/logout"} {
		if path == p || strings.HasPrefix(path, p+"/") || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) {
			return true
		}
	}
	return false
}

// visit is a link to follow: where it was shown, whether in the side
// navigation, and whether htmx fetches it as a part of a page.
type visit struct {
	u        *url.URL
	from     string
	nav      bool
	fragment bool
}

// crawler is one person's crawl.
type crawler struct {
	actor   string
	hc      *http.Client
	base    *url.URL
	routes  routes
	calls   func() []string // the API operations called since the last call; nil without a recorder
	pace    <-chan time.Time
	limit   int // instances of a route pattern followed
	max     int // pages at most
	queue   []visit
	seen    map[string]bool
	count   map[string]int
	reached map[string]bool
	found   map[string]finding
	pages   int
	offSite int             // redirects off the workspace (a sign-in again at the provider)
	called  int             // API calls recorded
	empties map[string]bool // routes whose page showed an empty state
	rows    map[string]bool // routes whose page listed rows
}

func newCrawler(actor string, hc *http.Client, base *url.URL, r routes) *crawler {
	return &crawler{actor: actor, hc: hc, base: base, routes: r, limit: 3, max: 5000,
		seen: map[string]bool{}, count: map[string]int{}, reached: map[string]bool{}, found: map[string]finding{}, empties: map[string]bool{}, rows: map[string]bool{}}
}

// run crawls from the home page until no link is left to follow.
func (c *crawler) run(ctx context.Context) {
	c.push(visit{u: c.base.ResolveReference(&url.URL{Path: "/"}), from: "start"})
	for len(c.queue) > 0 && c.pages < c.max && ctx.Err() == nil {
		v := c.queue[0]
		c.queue = c.queue[1:]
		if c.pace != nil {
			<-c.pace
		}
		c.visit(ctx, v)
	}
}

func (c *crawler) add(route, kind, note string) {
	f := finding{Route: route, Actor: c.actor, Kind: kind, Note: note}
	if _, ok := c.found[f.key()]; !ok {
		c.found[f.key()] = f
	}
}

func (c *crawler) sameOrigin(u *url.URL) bool {
	return u.Scheme == c.base.Scheme && u.Host == c.base.Host
}

// push queues a link of the workspace not followed yet, at most limit of
// each route pattern.
func (c *crawler) push(v visit) {
	if !c.sameOrigin(v.u) || skipped(v.u.Path) {
		return
	}
	v.u.Fragment = ""
	key := v.u.String()
	if v.fragment {
		key = "hx " + key
	}
	pattern := c.routes.match(http.MethodGet, v.u)
	if pattern == "" {
		pattern = "? " + v.u.Path
	}
	if c.seen[key] || c.count[pattern] >= c.limit {
		return
	}
	c.seen[key], c.count[pattern] = true, c.count[pattern]+1
	c.queue = append(c.queue, v)
}

// route is the pattern of u for a finding: its route, else its path.
func (c *crawler) route(u *url.URL) string {
	if p := c.routes.match(http.MethodGet, u); p != "" {
		return p
	}
	return "GET " + u.Path
}

// visit follows one link, its redirects within the workspace too (a
// 3xx's Location, or htmx's HX-Redirect on a 2xx), and checks the page
// it ends on. A redirect off the workspace (to the provider, for a
// sign-in again) ends the visit, counted in offSite. A route that led on
// by a redirect to a page that answered is reached as that page is: the
// link to it works (a sales order's link to its revenue contract, which
// leads to the contract once there is one, was an orphan on the
// try-out, 2026-12-17).
func (c *crawler) visit(ctx context.Context, v visit) {
	u := v.u
	var via []*url.URL
	for hop := 0; ; hop++ {
		c.pages++
		res, body, err := fetch(ctx, c.hc, u, v.fragment)
		c.inventory(u)
		if err != nil {
			c.add(c.route(u), kindServer, fmt.Sprintf("from %s: %v", v.from, err))
			return
		}
		location := res.Header.Get("HX-Redirect")
		if res.StatusCode >= 300 && res.StatusCode < 400 {
			location = res.Header.Get("Location")
		}
		if location == "" || res.StatusCode >= 400 || hop == maxHops {
			// A chain cut at the hop limit still redirecting ends on no
			// page: its routes are not reached through it.
			if c.check(v, u, res, body) && location == "" {
				for _, earlier := range via {
					if p := c.routes.match(http.MethodGet, earlier); p != "" {
						c.reached[p] = true
					}
				}
			}
			return
		}
		next, err := u.Parse(location)
		if err != nil || !c.sameOrigin(next) {
			c.offSite++
			return
		}
		if strings.HasPrefix(next.Path, "/login") {
			c.add(c.route(u), kindSignedOut, "from "+v.from)
			return
		}
		// htmx loads an HX-Redirect's target as a whole page.
		via = append(via, u)
		u, v.fragment = next, v.fragment && res.Header.Get("HX-Redirect") == ""
	}
}

// inventory holds the API calls of the page at u to its route's entry in
// web.Screens.
func (c *crawler) inventory(u *url.URL) {
	if c.calls == nil {
		return
	}
	called := c.calls()
	c.called += len(called)
	pattern := c.routes.match(http.MethodGet, u)
	if pattern == "" {
		return
	}
	listed := map[string]bool{}
	for _, op := range web.Screens[pattern] {
		listed[op.ID] = true
	}
	for _, id := range called {
		if !listed[id] {
			c.add(pattern, kindCalls, id+" at "+u.RequestURI())
		}
	}
}

// maxHops is how many redirects a visit follows before it checks where
// it is.
const maxHops = 5

// check checks the answer at u to the link v: its status, then, for a
// page, what it shows. It reports whether the page answered (reached).
func (c *crawler) check(v visit, u *url.URL, res answer, body []byte) bool {
	route := c.route(u)
	note := "from " + v.from
	switch s := res.StatusCode; {
	case s >= 500:
		c.add(route, kindServer, fmt.Sprintf("%d %s", s, note))
		return false
	case s == http.StatusNotFound:
		c.add(route, kindNotFound, note)
		return false
	case s == http.StatusForbidden && v.nav:
		c.add(route, kindNav, "refused, "+note)
		return false
	case s == http.StatusForbidden:
		c.add(route, kindRefused, note)
		return false
	case s >= 400:
		c.add(route, kindStatus, fmt.Sprintf("%d %s", s, note))
		return false
	case s >= 300: // a redirect with no way on, or a loop cut at the hop limit: on no page
		c.add(route, kindStatus, fmt.Sprintf("%d, still redirecting, %s", s, note))
		return false
	}
	if p := c.routes.match(http.MethodGet, u); p != "" {
		c.reached[p] = true
	}
	if mt, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type")); mt == "text/html" {
		c.page(v, u, route, body)
	}
	return true
}

// answer is a response's status and headers; fetch has read its body.
type answer struct {
	StatusCode int
	Header     http.Header
}

// fetch GETs u without following a redirect; a part of a page is asked
// for as htmx asks for it.
func fetch(ctx context.Context, hc *http.Client, u *url.URL, fragment bool) (answer, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return answer{}, nil, fmt.Errorf("crawl: %w", err)
	}
	if fragment {
		req.Header.Set("HX-Request", "true")
	}
	res, err := hc.Do(req)
	if err != nil {
		return answer{}, nil, fmt.Errorf("crawl: %w", err)
	}
	defer func() { _ = res.Body.Close() }() // read in full below
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return answer{}, nil, fmt.Errorf("crawl: %w", err)
	}
	return answer{StatusCode: res.StatusCode, Header: res.Header}, body, nil
}

// pageShows is what a page shows that the crawl reads.
type pageShows struct {
	links   int  // links within the workspace
	navLink bool // a link in the side navigation
}

// page checks a page's links, navigation, lists and forms, and queues
// its links.
func (c *crawler) page(v visit, u *url.URL, route string, body []byte) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		c.add(route, kindServer, "unparsable HTML: "+err.Error())
		return
	}
	var s pageShows
	from := u.RequestURI()
	var walk func(n *html.Node, nav bool)
	walk = func(n *html.Node, nav bool) {
		if n.Type == html.ElementNode {
			nav = nav || (n.Data == "nav" && hasClass(n, "erp-sidenav"))
			c.element(n, u, route, from, nav, &s)
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch, nav)
		}
	}
	walk(doc, false)
	if !v.fragment && !s.navLink && s.links == 0 {
		c.add(route, kindDeadEnd, "at "+from)
	}
}

// element checks one element of a page at u and queues its link.
func (c *crawler) element(n *html.Node, u *url.URL, route, from string, nav bool, s *pageShows) {
	switch {
	case n.Data == "a":
		c.link(n, u, from, nav, s)
	case n.Data == "form":
		c.form(n, u, route)
	case nav && hasClass(n, "erp-sidenav-item--soon"):
		c.add("nav "+strings.Join(strings.Fields(text(n)), " "), kindNav, "shown, not a link")
	case n.Data == "div" && hasClass(n, "erp-table-wrap") && emptyList(n):
		c.add(route, kindEmpty, "at "+from)
	case n.Data == "tbody" && n.Parent != nil && hasClass(n.Parent, "erp-table") && firstElement(n, "tr") == nil:
		c.add(route, kindEmpty, "a table without rows at "+from)
	}
	if hasClass(n, "erp-empty") {
		c.empties[route] = true
	}
	if n.Data == "tbody" && firstElement(n, "tr") != nil {
		c.rows[route] = true
	}
	if hx := attrOf(n, "hx-get"); hx != "" {
		if t, err := u.Parse(hx); err == nil {
			c.push(visit{u: t, from: from, fragment: true})
		}
	}
	if hx := attrOf(n, "hx-post"); hx != "" && n.Data != "form" {
		c.target(u, route, http.MethodPost, hx)
	}
	if src := attrOf(n, "src"); n.Data == "iframe" && src != "" {
		if t, err := u.Parse(src); err == nil {
			c.push(visit{u: t, from: from})
		}
	}
	if (n.Data == "button" || n.Data == "input") && attrOf(n, "formaction") != "" {
		c.button(n, u, route)
	}
}

// button checks a submit button's own target (formaction, formmethod,
// else its form's method) as form checks a form's.
func (c *crawler) button(n *html.Node, u *url.URL, route string) {
	method := strings.ToUpper(attrOf(n, "formmethod"))
	for p := n.Parent; method == "" && p != nil; p = p.Parent {
		if p.Type == html.ElementNode && p.Data == "form" {
			method = strings.ToUpper(attrOf(p, "method"))
			if method == "" {
				method = http.MethodGet
			}
		}
	}
	// No method: a button outside any form, which a browser ignores.
	if method != http.MethodGet && method != http.MethodPost {
		return
	}
	c.target(u, route, method, attrOf(n, "formaction"))
}

// link queues an anchor's target; a link to the page's own place (#…)
// is no way on.
func (c *crawler) link(n *html.Node, u *url.URL, from string, nav bool, s *pageShows) {
	href, ok := attr(n, "href")
	if !ok || strings.HasPrefix(href, "#") {
		return
	}
	t, err := u.Parse(href)
	if err != nil || !c.sameOrigin(t) {
		return
	}
	s.links++
	s.navLink = s.navLink || nav
	c.push(visit{u: t, from: from, nav: nav})
}

// form checks a form: its action and method are a route of the
// workspace, and a POST carries the session's CSRF token. Its finding is
// the form's own route's (its method and path), seen on the page route.
func (c *crawler) form(n *html.Node, u *url.URL, route string) {
	method, action := strings.ToUpper(attrOf(n, "method")), attrOf(n, "action")
	if method == "" {
		method = http.MethodGet
	}
	if hx := attrOf(n, "hx-post"); hx != "" {
		method, action = http.MethodPost, hx
	}
	if method != http.MethodGet && method != http.MethodPost {
		return // a dialog's form closes it
	}
	t, ok := c.target(u, route, method, action)
	if ok && method == http.MethodPost && !hasCSRF(n) {
		c.add(t, kindForm, fmt.Sprintf("without the %s field, on %s", ds.CSRFField, route))
	}
}

// target checks that method at action, from the page of route at u, is
// a route of the workspace, and returns that route.
func (c *crawler) target(u *url.URL, route, method, action string) (string, bool) {
	t, err := u.Parse(action)
	if err != nil || !c.sameOrigin(t) {
		c.add(method+" "+action, kindForm, "leaves the workspace, on "+route)
		return "", false
	}
	pattern := c.routes.match(method, t)
	if pattern == "" {
		c.add(method+" "+t.Path, kindForm, "no route, on "+route)
		return "", false
	}
	return pattern, true
}

// hasCSRF says whether a form carries the CSRF field.
func hasCSRF(form *html.Node) bool {
	found := false
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "input" && attrOf(n, "name") == ds.CSRFField && attrOf(n, "value") != "" {
			found = true
		}
		for ch := n.FirstChild; ch != nil && !found; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(form)
	return found
}

// emptyList says whether a table's frame holds neither a table nor any
// text: a list with no rows whose empty state says nothing (ds.Table
// draws its Empty in the frame in place of the table).
func emptyList(n *html.Node) bool {
	return firstElement(n, "table") == nil && strings.TrimSpace(text(n)) == ""
}

// firstElement is the first descendant element named name, nil without.
func firstElement(n *html.Node, name string) *html.Node {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type == html.ElementNode && ch.Data == name {
			return ch
		}
		if found := firstElement(ch, name); found != nil {
			return found
		}
	}
	return nil
}

// text is the text within n.
func text(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			b.WriteByte(' ')
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(n)
	return b.String()
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func attrOf(n *html.Node, key string) string {
	v, _ := attr(n, key)
	return v
}

func hasClass(n *html.Node, class string) bool {
	return slices.Contains(strings.Fields(attrOf(n, "class")), class)
}
