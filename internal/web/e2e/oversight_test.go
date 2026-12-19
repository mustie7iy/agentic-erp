package e2e

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	auditapi "github.com/mustie7iy/agentic-erp/internal/audit"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// oversight is the stack of a configured tenant whose requester oversees
// the background jobs and the audit evidence, with the API's object
// storage the exports are written to.
type oversight struct {
	stack
	f       fixture.Env
	objects blobstore.Dir
}

func newOversight(t *testing.T) oversight {
	t.Helper()
	perms := []string{"tenancy.org.read", "platform.operation.read", "platform.operation.cancel", "audit.evidence.export", "audit.chain.verify",
		"audit.event.read"}
	// The fixture's own permissions are given once.
	perms = slices.DeleteFunc(perms, func(p string) bool { return slices.Contains(fixture.ApprovalPermissions, p) })
	f := fixture.New(t, perms...)
	objects := blobstore.Dir{Root: t.TempDir()}
	return oversight{f: f, objects: objects,
		stack: stackWith(t, f.Tenant, f.Tenant.Human, func(cfg *app.Config) { cfg.Objects = objects })}
}

// write runs the evidence exporter once, as its worker does, so the
// queued exports are written.
func (c oversight) write(t *testing.T) {
	t.Helper()
	exporter := &auditapi.EvidenceExporter{Endpoints: app.Audit(app.Config{Objects: c.objects}), Requesters: identity.Actors{}, Pool: pgtest.Pool(t),
		AppRole: "erp_app", WorkerRole: "erp_worker"}
	if _, err := exporter.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// running is the page of a job inserted running, as one a worker holds.
func (c oversight) running(t *testing.T) string {
	t.Helper()
	id := uuid.New()
	pgtest.Exec(t, `INSERT INTO platform.operation (tenant_id, id, kind, status, created_by, updated_by) VALUES ($1, $2, 'mrp.run', 'running', $3, $3)`,
		c.f.Tenant.ID, id, c.f.Tenant.Human.ID)
	return "/operations/" + id.String()
}

// previousMonth is the first and last day of the month before today's,
// in UTC: a period the export takes whatever the company's day.
func previousMonth() (string, string) {
	first := time.Now().UTC().AddDate(0, 0, -time.Now().UTC().Day()+1)
	from := first.AddDate(0, -1, 0)
	return from.Format(time.DateOnly), first.AddDate(0, 0, -1).Format(time.DateOnly)
}

// TestRoundTripsOfOversight: the audit chain checked, refused first at
// the field for a first number that is none, landing on its job with the
// verdict; an export of the audit evidence requested, refused first at
// the field for a first day that is none; a running job cancelled (a
// button: nothing typed).
func TestRoundTripsOfOversight(t *testing.T) {
	endToEnd(t)
	c := newOversight(t)
	v := visiting(t, c.stack)
	who := c.f.Tenant.Human
	jobs := func(query string) func(t *testing.T) string {
		return func(t *testing.T) string {
			t.Helper()
			var out []string
			for _, op := range apiItems(t, c.stack, who, "/v1/operations?"+query) {
				out = append(out, fmt.Sprint(op["status"]))
			}
			return strings.Join(out, ",")
		}
	}
	roundTrip(t, v, trip{route: "POST /audit-exports/verify", page: "/audit-exports/verify", form: "oversight-verify-form",
		wrong: map[string]string{"from_seq": "abc"}, field: "from_seq", right: map[string]string{"from_seq": ""},
		read: jobs("kind=audit.verify"), want: "succeeded", done: "The check of the audit chain is started.",
		shown: []string{"Audit chain check", "Verified", "Events checked"}, list: "/operations?kind=audit.verify", listed: []string{"Audit chain check"}})
	from, to := previousMonth()
	exports := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, x := range apiItems(t, c.stack, who, "/v1/audit-evidence-exports") {
			out = append(out, fmt.Sprintf("%v %v %v", x["status"], x["from"], x["to"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /audit-exports/new", page: "/audit-exports/new", form: "oversight-export-form",
		wrong: map[string]string{"from": "yesterday"}, field: "from", right: map[string]string{"from": from, "to": to},
		read: exports, want: "queued " + from + " " + to, done: "The export is requested.",
		shown: []string{"Queued", "Being written"}, list: "/audit-exports", listed: []string{from, to, "Queued"}})
	job := c.running(t)
	roundTrip(t, v, trip{route: "POST /operations/{id}/cancel", page: job, form: "oversight-cancel",
		read: jobs("kind=mrp.run"), want: "cancelled", done: "The job is cancelled.",
		shown: []string{"Planning run", "Cancelled"}, list: "/operations?status=cancelled", listed: []string{"Planning run"}})
}

// TestOversightInTheBrowser: the background jobs and the audit evidence
// in English and French at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero: the jobs' list, a
// running job with its cancellation, a check of the chain with its
// verdict, the exports' list, the export's form, the check's form, and a
// written export with its files.
func TestOversightInTheBrowser(t *testing.T) {
	c := newOversight(t)
	v := visiting(t, c.stack)
	checked := v.follow(formOf(t, v.get("/audit-exports/verify"), "oversight-verify-form").submit(v, nil))
	shows(t, checked, "Verified")
	from, to := previousMonth()
	f := formOf(t, v.get("/audit-exports/new"), "oversight-export-form")
	f.set(t, "from", from)
	f.set(t, "to", to)
	requested := v.follow(f.submit(v, nil))
	shows(t, requested, "Queued")
	c.write(t)
	export := requested.url.Path
	shows(t, v.get(export), "Completed", "manifest.json", "Verified")
	paths := []string{"/operations", c.running(t), checked.url.Path, "/audit-exports", "/audit-exports/new", "/audit-exports/verify", export}
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	for _, l := range []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}} {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}
