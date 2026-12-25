package e2e

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/authn/authntest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web"
)

// crawlActor is a person the crawl signs in as: who, in the findings, and
// their subject at the identity provider.
type crawlActor struct{ name, subject string }

// jobRole is a role of the walkthrough's team (scripts/walkthrough.sh's
// job_roles, product owner 2026-12-13): its code and permissions, the
// shared reads (JOB_BASE) included.
type jobRole struct {
	code  string
	perms []string
}

var (
	jobBase = regexp.MustCompile(`(?m)^JOB_BASE='([^']*)'`)
	jobLine = regexp.MustCompile(`^job ([a-z_]+) "[^"]*" (.*)$`)
)

// jobRoles reads the job roles from the walkthrough, the one place the
// roles people hold in the story are written (ADR-0078 As built: no role
// template exists; a tenant's roles are its own, ADR-0010), so the crawl
// signs in as each of them and a role added there is crawled with no
// change here.
func jobRoles(t *testing.T) []jobRole {
	t.Helper()
	b, err := os.ReadFile("../../../scripts/walkthrough.sh")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	base := jobBase.FindStringSubmatch(src)
	start, end := strings.Index(src, "\njob_roles() {\n"), -1
	if start >= 0 {
		end = strings.Index(src[start:], "\n}\n")
	}
	if base == nil || start < 0 || end < 0 {
		t.Fatal("scripts/walkthrough.sh: no JOB_BASE or job_roles() to read the job roles from")
	}
	var roles []jobRole
	for _, line := range strings.Split(strings.ReplaceAll(src[start:start+end], "\\\n", " "), "\n") {
		if m := jobLine.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			roles = append(roles, jobRole{code: m[1], perms: append(strings.Fields(base[1]), strings.Fields(m[2])...)})
		}
	}
	if len(roles) < 10 {
		t.Fatalf("scripts/walkthrough.sh: got %d job roles, want the team's", len(roles))
	}
	return roles
}

// everyPermission is the catalog's every permission but the approval
// ones.
func everyPermission(t *testing.T) []string {
	t.Helper()
	var codes []string
	pgtest.Scan(t, `SELECT array_agg(code ORDER BY code) FROM ref.permission`, nil, &codes)
	// NewWith adds the approval permissions itself.
	return slices.DeleteFunc(codes, func(c string) bool { return slices.Contains(fixture.ApprovalPermissions, c) })
}

// crawlDoc is the configuration the crawl's tenant starts with: the
// fixture's, with what the seeded modules need.
func crawlDoc(doc *config.Config) {
	for _, extend := range []func(*config.Config){fixture.Inventory, fixture.CashItems, fixture.CloseCockpit,
		fixture.GRIRAccounts, fixture.YearTasks} {
		extend(doc)
	}
}

// crawlPeople are the administrator (every permission and every role the
// configuration names), one person per job role holding it alone, in
// every company, and a person with no role and no company.
func crawlPeople(t *testing.T, f fixture.Env) []crawlActor {
	t.Helper()
	people := []crawlActor{{name: "administrator", subject: f.Approver.Subject}}
	for _, r := range jobRoles(t) {
		role, person := uuid.Must(uuid.NewV7()), newPrincipal(t, f, r.code, true)
		pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, $2, $3, $3, 'active', $4, $4)`,
			f.Tenant.ID, role, r.code, f.Tenant.Human.ID)
		pgtest.Exec(t, `INSERT INTO identity.role_permission (tenant_id, id, role_id, permission_code, valid_from, created_by)
			SELECT $1, gen_random_uuid(), $2, p, current_date - 1, $3 FROM (SELECT DISTINCT unnest($4::text[]) AS p) AS perms`, f.Tenant.ID, role, f.Tenant.Human.ID, r.perms)
		pgtest.Exec(t, `INSERT INTO identity.principal_role (tenant_id, id, principal_id, role_id, valid_from, created_by)
			VALUES ($1, gen_random_uuid(), $2, $3, current_date - 1, $2)`, f.Tenant.ID, person.ID, role)
		people = append(people, crawlActor{name: r.code, subject: person.Subject})
	}
	return append(people, crawlActor{name: "no role", subject: newPrincipal(t, f, "no role", false).Subject})
}

// newPrincipal is an active person of the tenant, in every company or in
// none.
func newPrincipal(t *testing.T, f fixture.Env, name string, everyCompany bool) pgtest.Actor {
	t.Helper()
	a := pgtest.Actor{ID: uuid.Must(uuid.NewV7()), Kind: "human"}
	a.Subject = "human|" + a.ID.String()
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by, updated_by)
		VALUES ($1, $2, 'human', $3, $4, $5, $6, 'active', $2, $2)`, f.Tenant.ID, a.ID, pgtest.Issuer(t), a.Subject, name, everyCompany)
	return a
}

// seedCrawl gives the tenant something in each module's lists, through
// the fixture's helpers, which the other tests of the suite use too.
func seedCrawl(t *testing.T, f fixture.Env) {
	t.Helper()
	f.Requisition(t)
	po := f.Order(t, f.Supplier, "4500000001")
	f.Receive(t, po, 1, "5", "5000000001")
	f.SupplierInvoice(t, f.Supplier, "INV-1", "157.80", "22.80", fixture.POItem(po, 1, "10", "EA", "120.00"), fixture.POItem(po, 2, "5", "KG", "15.00"))
	f.SupplierInvoice(t, f.Vendor, "C-1", "119.00", "19.00", f.AccountItem(t, "Consulting, March", "100.00"))
	f.Payable(t, f.Supplier, "INV-2", "100.00", "19.00", "119.00")
	f.Park(t, "2026-03-15", "Office supplies", [2]string{"520000", "100.00"}, [2]string{"100000", "-100.00"})
	f.EntryTemplate(t, f.Approver, "Quarterly insurance", "")
	f.PeriodClose(t, f.DE, 2026, 3)
	centers := f.Centers(t)
	f.InternalOrder(t, "IO-1", centers.Cost, "released")
	customer := f.Customer(t, "C1", "Contoso")
	f.SalesOrder(t, f.DE, customer, "EUR", "2026-11-18", "draft", fixture.SalesItem{Net: 10000, Quantity: "2", Delivered: "0"})
	order := f.SalesOrder(t, f.DE, customer, "EUR", "2026-03-10", "confirmed", fixture.SalesItem{Net: 1999, Quantity: "3"})
	f.BillingDocument(t, order, "2026-03-12", false) // posted, it would name an invoice and an entry the fixture does not write
	plant, location := f.Plant(t, f.DE, "P100")
	f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
		Price: "2.50", Currency: "EUR", Quantity: "10"})
	// A provision matrix in each company, whose page offers the form that
	// changes it (lane scr147, V020).
	for _, company := range []uuid.UUID{f.US, f.DE} {
		f.Must(201, "POST", "/v1/credit-loss-matrices", fmt.Sprintf(`{"legal_entity_id": %q, "aging_days": [30], "rates": ["0.300", "1.500", "6.000"]}`,
			company), "")
	}
	seedVariance(t, f)
}

// seedVariance gives each company a daily snapshot that expected a
// supplier payment of 100.00 in its currency in the week the forecast
// variance shows by default, so that the variance has a row whose links
// lead to its documents and to a comment on it. The default week ends on
// the company's date, which is a day either side of the database's near
// midnight: the snapshots of the three days that week may compare with
// are written.
func seedVariance(t *testing.T, f fixture.Env) {
	t.Helper()
	pgtest.Exec(t, `INSERT INTO cash.snapshot (tenant_id, id, legal_entity_id, kind, snapshot_date, time_zone, horizon_end, config_version, taken_by)
		SELECT le.tenant_id, gen_random_uuid(), le.id, 'daily', current_date - d, 'UTC', current_date - d + 365, 1, $2
		FROM tenancy.legal_entity le, generate_series(12, 14) d WHERE le.tenant_id = $1`, f.Tenant.ID, f.Tenant.Human.ID)
	pgtest.Exec(t, `INSERT INTO cash.snapshot_flow (tenant_id, snapshot_id, line_no, flow_no, value_date, currency, source, certainty, liquidity_item, amount,
			flow_count)
		SELECT s.tenant_id, s.id, 1, 1, s.snapshot_date + 9, le.local_currency, 'payable', 'expected', 'OP_SUPPLIERS', -10000, 1
		FROM cash.snapshot s JOIN tenancy.legal_entity le ON le.tenant_id = s.tenant_id AND le.id = s.legal_entity_id WHERE s.tenant_id = $1`,
		f.Tenant.ID)
}

// crawlWorld is the crawl's stack: a configured tenant with data and its
// people, the workspace's API calls recorded by the person who made them.
type crawlWorld struct {
	stack
	people []crawlActor
	calls  *callLog
}

func newCrawlWorld(t *testing.T) crawlWorld {
	t.Helper()
	f := fixture.NewWith(t, nil, crawlDoc, everyPermission(t)...)
	seedCrawl(t, f)
	w := crawlWorld{people: crawlPeople(t, f)}
	w.stack = stackFor(t, f.Tenant, f.Approver)
	w.calls = recordAPI(t, w.stack)
	return w
}

// callLog notes the API operation of every call the workspace makes, by
// the contract's own routes (gen.Server.FindRoute), under the subject of
// the token it carries: the crawls of several people run at once.
type callLog struct {
	next   http.RoundTripper
	router *gen.Server
	mu     sync.Mutex
	calls  map[string][]string
}

func (l *callLog) RoundTrip(req *http.Request) (*http.Response, error) {
	if route, ok := l.router.FindRoute(req.Method, req.URL.Path); ok {
		sub := tokenSubject(req.Header.Get("Authorization"))
		l.mu.Lock()
		l.calls[sub] = append(l.calls[sub], route.OperationID())
		l.mu.Unlock()
	}
	return l.next.RoundTrip(req)
}

// take is the operations subject's pages called since the last take.
func (l *callLog) take(subject string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	ids := l.calls[subject]
	delete(l.calls, subject)
	return ids
}

// tokenSubject is the subject a bearer token names, read and not checked:
// the API checks it.
func tokenSubject(authorization string) string {
	parts := strings.Split(strings.TrimPrefix(authorization, "Bearer "), ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Sub string `json:"sub"`
	}
	if err != nil || json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return claims.Sub
}

// namesRoutes lets every call through the router built only to name
// routes.
type namesRoutes struct{}

func (namesRoutes) HandleOidc(ctx context.Context, _ gen.OperationName, _ gen.Oidc) (context.Context, error) {
	return ctx, nil
}

// recordAPI points the stack's workspace at its API through a call log,
// at a listener of its own on the same API.
func recordAPI(t *testing.T, s stack) *callLog {
	t.Helper()
	router, err := gen.NewServer(gen.UnimplementedHandler{}, namesRoutes{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.api.Handler)
	t.Cleanup(srv.Close)
	l := &callLog{next: http.DefaultTransport, router: router, calls: map[string][]string{}}
	api, err := web.NewAPI(srv.URL, &http.Client{Timeout: 30 * time.Second, Transport: l})
	if err != nil {
		t.Fatal(err)
	}
	s.web.API = api
	return l
}

// personClient is a client of its own cookies, trusting what template
// trusts, that follows no redirect.
func personClient(template *http.Client) *http.Client {
	jar, _ := cookiejar.New(nil) // with no options it cannot fail
	hc := new(http.Client)
	*hc = *template
	hc.Jar = jar
	hc.Timeout = time.Minute
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return hc
}

// signInOverHTTP signs hc in as a person does in a browser: the login
// code's page, the identity provider (where the try-out's stand-in shows
// a page to pick the person, who is subject), the callback, the continue
// page, the home page.
func signInOverHTTP(ctx context.Context, hc *http.Client, base *url.URL, code, subject string) error {
	u := base.ResolveReference(&url.URL{Path: "/login/" + code, RawQuery: "return=/"})
	for range 12 {
		res, body, err := fetch(ctx, hc, u, false)
		if err != nil {
			return err
		}
		switch {
		case res.StatusCode >= 300 && res.StatusCode < 400:
			if u, err = u.Parse(res.Header.Get("Location")); err != nil {
				return fmt.Errorf("crawl: sign-in redirect: %w", err)
			}
		case res.StatusCode == http.StatusOK && u.Host == base.Host && u.Path == "/":
			return nil
		case res.StatusCode == http.StatusOK && continueTo(body) != "":
			if u, err = u.Parse(continueTo(body)); err != nil {
				return fmt.Errorf("crawl: continue page: %w", err)
			}
		case res.StatusCode == http.StatusOK && strings.Contains(string(body), `name="person"`):
			q := u.Query()
			q.Set("person", subject)
			u.RawQuery = q.Encode()
		default:
			return fmt.Errorf("crawl: sign-in as %s stopped at %s: %d", subject, u.Redacted(), res.StatusCode)
		}
	}
	return fmt.Errorf("crawl: sign-in as %s: no home page after 12 steps", subject)
}

// continueTo is where a continue page goes on to, "" for another page.
func continueTo(body []byte) string {
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return ""
	}
	target := ""
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "meta" && attrOf(n, "http-equiv") == "refresh" {
			target = strings.TrimPrefix(attrOf(n, "content"), "0;url=")
		}
		for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
			walk(ch)
		}
	}
	walk(doc)
	return target
}

// crawlRun is the people's crawls: what each found and reached.
type crawlRun struct {
	crawls []*crawler
	took   time.Duration
}

// crawlEveryone crawls as each person, parallel people at once. newCrawl
// signs a person in and is called for one person at a time, in the
// order of people: the tests' provider signs in whom it was told last.
func crawlEveryone(ctx context.Context, people []crawlActor, parallel int, newCrawl func(crawlActor) (*crawler, error)) (crawlRun, error) {
	start := time.Now()
	run := crawlRun{crawls: make([]*crawler, len(people))}
	errs := make([]error, len(people))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, p := range people {
		slots <- struct{}{}
		c, err := newCrawl(p)
		if err != nil {
			wg.Wait() // the crawls already started finish first
			return run, err
		}
		run.crawls[i] = c
		wg.Add(1)
		go func() {
			defer func() { <-slots; wg.Done() }()
			c.run(ctx)
			errs[i] = ctx.Err()
		}()
	}
	wg.Wait()
	run.took = time.Since(start)
	for _, err := range errs {
		if err != nil {
			return run, fmt.Errorf("crawl: %w", err)
		}
	}
	return run, nil
}

// findings are the run's findings, the orphans included, by key.
func (r crawlRun) findings() map[string]finding {
	all := map[string]finding{}
	reached := map[string]bool{}
	for _, c := range r.crawls {
		maps.Copy(all, c.found)
		maps.Copy(reached, c.reached)
	}
	for _, p := range screens() {
		if !reached[p] {
			f := finding{Route: p, Actor: "everyone", Kind: kindOrphan, Note: "no person reaches it by links"}
			all[f.key()] = f
		}
	}
	return all
}

// summary is a line per person: the pages they were shown.
func (r crawlRun) summary() string {
	var b strings.Builder
	for _, c := range r.crawls {
		fmt.Fprintf(&b, "%s: %d pages, %d API calls, %d redirects off the workspace, %d findings\n", c.actor, c.pages, c.called, c.offSite, len(c.found))
	}
	fmt.Fprintf(&b, "wall time %s\n", r.took.Round(time.Second))
	return b.String()
}

// report writes the run's findings, sorted, to the file ERP_CRAWL_REPORT
// names, when it is set: the full list a person reads.
func report(t *testing.T, r crawlRun, all map[string]finding) {
	t.Helper()
	path := os.Getenv("ERP_CRAWL_REPORT")
	if path == "" {
		return
	}
	var b strings.Builder
	b.WriteString(r.summary())
	for _, k := range slices.Sorted(maps.Keys(all)) {
		b.WriteString(all[k].literal() + "\n")
	}
	fmt.Fprintf(&b, "\n%s's pages that showed an empty state and never a row (no data):\n", r.crawls[0].actor)
	for _, route := range slices.Sorted(maps.Keys(r.crawls[0].empties)) {
		if !r.crawls[0].rows[route] {
			b.WriteString(route + "\n")
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestCrawl signs in as every role of the walkthrough's team, the
// administrator and a person with no role, over plain HTTP against the
// real API and PostgreSQL with data in each module, and follows every
// link each is shown from the home page (crawl_test.go). It fails on a
// finding of a kind crawl_test.go names that the known list
// (crawl_known_test.go) does not hold, and on a known one that no longer
// occurs: the list only shrinks.
func TestCrawl(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end: crawls every screen as every role")
	}
	w := newCrawlWorld(t)
	base, err := url.Parse(w.url)
	if err != nil {
		t.Fatal(err)
	}
	r := newRoutes()
	run, err := crawlEveryone(t.Context(), w.people, 4, func(p crawlActor) (*crawler, error) {
		hc := personClient(w.client)
		w.is.SignIn(authntest.User{Tenant: w.ten.ID, Subject: p.subject})
		err := signInOverHTTP(t.Context(), hc, base, loginCode, p.subject)
		c := newCrawler(p.name, hc, base, r)
		c.calls = func() []string { return w.calls.take(p.subject) }
		return c, err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(run.summary())
	if run.crawls[0].called == 0 {
		t.Error("the administrator's pages: got no API call recorded, want the pages' calls held to Screens")
	}
	all := run.findings()
	report(t, run, all)
	holdToKnown(t, all)
}

// holdToKnown fails on a finding not on the known list and on a known one
// that no longer occurs.
func holdToKnown(t *testing.T, all map[string]finding) {
	t.Helper()
	known := map[string]bool{}
	for _, k := range knownFindings {
		known[k.key()] = true
		if _, ok := all[k.key()]; !ok {
			t.Errorf("known finding no longer occurs, remove it from knownFindings: %s", k.literal())
		}
	}
	for _, k := range slices.Sorted(maps.Keys(all)) {
		if !known[k] {
			t.Errorf("new finding: %s", all[k].literal())
		}
	}
}
