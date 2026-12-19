package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/records"
)

// recordsCompliance is the stack of a configured tenant whose company 2000
// keeps journal entries for zero years and has the year before the
// fixture's first set up and closed, so that year is past retention and
// may be archived; its approver reads the retention status, manages legal
// holds, runs archiving and reads the journal's entries. past is that
// year, retention the company's status page; with seeded, hold and run
// are the pages of a hold placed and a run completed through the API.
type recordsCompliance struct {
	stack
	f               fixture.Env
	objects         blobstore.Dir
	past, retention string
	hold, run       string
}

func newRecordsCompliance(t *testing.T, seeded bool) recordsCompliance {
	t.Helper()
	zero, past := 0, fixture.Years()[0]-1
	f := fixture.NewWith(t, nil, func(c *config.Config) {
		c.Company("2000").Retention = []config.RetentionRule{{Kind: config.RetentionJournalEntry, Years: &zero}}
		c.NumberRanges = append(c.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_sa", FiscalYear: past, First: 100000,
			Last: 999999})
	}, "tenancy.org.read", "records.retention.read", "records.legal_hold.manage", "records.archive.run", "ledger.entry.read")
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND legal_entity_id = $2
		AND fiscal_year = $3 AND status = 'open'`, f.Tenant.ID, f.DE, past)
	c := recordsCompliance{f: f, objects: blobstore.Dir{Root: t.TempDir()}, past: strconv.Itoa(past), retention: "/retention?legal_entity_id=" + f.DE.String()}
	c.stack = stackWith(t, f.Tenant, f.Approver, func(cfg *app.Config) { cfg.Objects = c.objects })
	if seeded {
		c.hold = "/legal-holds/" + c.create(t, "/v1/legal-holds", fmt.Sprintf(`{"scope": "fiscal_year", "legal_entity_id": %q, "fiscal_year": %d,
			"reason": "Tax audit"}`, f.DE, fixture.Years()[0]))
		c.run = "/archiving-runs/" + c.create(t, "/v1/archiving-runs", fmt.Sprintf(`{"legal_entity_id": %q, "document_kind": "journal_entry",
			"fiscal_year": %d}`, f.DE, past))
		c.archive(t)
	}
	return c
}

// create posts body to the stack's API as the approver, with the stack's
// own provider (the fixture's client no longer signs in), and is the id
// of what it created.
func (c recordsCompliance) create(t *testing.T, path, body string) string {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	code, got := apiDo(t, c.stack, c.f.Approver, req)
	if code != http.StatusCreated {
		t.Fatalf("POST %s: got %d %v, want 201", path, code, got)
	}
	return fmt.Sprint(got["id"])
}

// archive runs the archiver once over the queued runs, as the worker does.
func (c recordsCompliance) archive(t *testing.T) {
	t.Helper()
	a := &records.Archiver{Endpoints: app.Records(app.Config{Now: time.Now, Objects: c.objects}), Requesters: identity.Actors{},
		Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker", Now: time.Now}
	if _, err := a.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// checkRecordsPages checks the lane's every page in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkRecordsPages(t *testing.T, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	c := newRecordsCompliance(t, true)
	paths := []string{c.retention, "/legal-holds", "/legal-holds/new", c.hold, "/archiving-runs", "/archiving-runs/new", c.run}
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestRecordsInTheBrowser: the lane's pages in English and French.
func TestRecordsInTheBrowser(t *testing.T) {
	checkRecordsPages(t, []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestRecordsInPseudoLocalesInTheBrowser: the lane's pages in both
// pseudo-locales.
func TestRecordsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRecordsPages(t, []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRecordsJobsInTheBrowser: the compliance officer's job as they do
// it, each state checked by axe, at a phone's and a desktop's width: at
// the first, the retention status from the navigation, a year past
// retention archived from its row, and the run's page waiting on the
// archiver (polled, never slept on) until it offers the file; at the
// second, the archived year's runs from its row and the run by its row.
func TestRecordsJobsInTheBrowser(t *testing.T) {
	browserCtx := browse(t)
	c := newRecordsCompliance(t, false)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	type step struct {
		do         chromedp.Action[chromedp.Void]
		part, text string
	}
	walk := func(t *testing.T, ctx context.Context, width int64, steps []step) {
		t.Helper()
		for n, st := range steps {
			if err := chromedp.Do(ctx, st.do); err != nil {
				t.Fatalf("step %d at %d: %v", n, width, err)
			}
			waitForText(t, ctx, st.part, st.text)
			audit(t, ctx, src, "en", "ltr", width)
		}
	}
	ctx, errs := tab(t, browserCtx, "", 390)
	walk(t, ctx, 390, []step{
		{chromedp.Navigate(c.url + c.retention), "/retention", "Past retention"},
		{chromedp.Click(chromedp.CSS(`a[href^="/archiving-runs/new?"]`)), "/archiving-runs/new", "Archive the year"},
		{chromedp.Click(chromedp.CSS("#records-run-save")), "/archiving-runs/", "Waiting for the archiver"},
	})
	c.archive(t)
	waitForText(t, ctx, "/archiving-runs/", "Download the file")
	audit(t, ctx, src, "en", "ltr", 390)
	desk, deskErrs := tab(t, browserCtx, "", 1280)
	walk(t, desk, 1280, []step{
		{chromedp.Navigate(c.url + c.retention), "/retention", "Its archiving runs"},
		{chromedp.Click(chromedp.CSS(`a[href^="/archiving-runs?"]`)), "/archiving-runs?", c.past},
		{chromedp.Click(chromedp.CSS(`main tbody a[href^="/archiving-runs/"]`)), "/archiving-runs/", "Download the file"},
	})
	for _, e := range append(errs.errors(), deskErrs.errors()...) {
		t.Errorf("browser: %s", e)
	}
}

// TestRoundTripsOfRecords: a fiscal year's legal hold placed, refused
// first at the field for a year of two digits, then released, refused
// first without a reason; and the year past retention archived, refused
// first at the field for a year that is no number.
func TestRoundTripsOfRecords(t *testing.T) {
	endToEnd(t)
	c := newRecordsCompliance(t, false)
	v := visiting(t, c.stack)
	year := strconv.Itoa(fixture.Years()[0])
	holds := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, h := range apiItems(t, c.stack, c.f.Approver, "/v1/legal-holds") {
			out = append(out, fmt.Sprintf("%v %v %v", h["status"], h["fiscal_year"], h["reason"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /legal-holds/new", page: "/legal-holds/new?legal_entity_id=" + c.f.DE.String(), form: "records-hold-form",
		wrong: map[string]string{"fiscal_year": "25", "reason": "Tax audit"}, field: "fiscal_year", right: map[string]string{"fiscal_year": year},
		read: holds, want: "active " + year + " Tax audit", done: "The legal hold was placed.",
		shown: []string{"Tax audit", "fiscal year " + year}, list: "/legal-holds", listed: []string{"Tax audit"}})
	hold := "/legal-holds/" + fmt.Sprint(apiItems(t, c.stack, c.f.Approver, "/v1/legal-holds")[0]["id"])
	roundTrip(t, v, trip{route: "POST /legal-holds/{id}/release", page: hold, form: "records-release",
		wrong: map[string]string{"comment": ""}, field: "comment", right: map[string]string{"comment": "Audit closed"},
		read: holds, want: "released " + year + " Tax audit", done: "The legal hold was released.",
		shown: []string{"Audit closed"}, list: "/legal-holds?status=released", listed: []string{"Tax audit"}})

	runs := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, r := range apiItems(t, c.stack, c.f.Approver, "/v1/archiving-runs") {
			out = append(out, fmt.Sprintf("%v %v %v", r["status"], r["fiscal_year"], r["document_kind"]))
		}
		return strings.Join(out, ",")
	}
	roundTrip(t, v, trip{route: "POST /archiving-runs/new", page: "/archiving-runs/new?legal_entity_id=" + c.f.DE.String(), form: "records-run-form",
		wrong: map[string]string{"fiscal_year": "x"}, field: "fiscal_year", right: map[string]string{"fiscal_year": c.past},
		read: runs, want: "queued " + c.past + " journal_entry", done: "The archiving run was queued.",
		shown: []string{"Waiting for the archiver", c.past}, list: "/archiving-runs", listed: []string{c.past, "Queued"}})
}
