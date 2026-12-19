package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/records"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// recordsPast is a fiscal year before the fixture's first, set up for
// company 2000 with closed periods: past retention under a rule of zero
// years, and closed, so it may be archived.
func recordsPast() int { return fixture.Years()[0] - 1 }

// recordsStack is a configured tenant whose company 2000 keeps journal
// entries for zero years and has recordsPast set up and closed; its
// person reads the retention status, manages legal holds and runs
// archiving, and reads the journal's entries; partner is the number of
// the fixture's supplier.
func recordsStack(t *testing.T) (s *stack, partner string) {
	t.Helper()
	zero, past := 0, recordsPast()
	s = newStack(t, stackOptions{permissions: []string{permRecordsRead, permRecordsHold, permRecordsArchive, permReadEntries},
		seed: func(f fixture.Env) {
			got, _ := f.Must(200, "GET", "/v1/business-partners/"+f.Supplier.String(), "", "")
			partner, _ = got["number"].(string)
		}, extend: func(c *config.Config) {
			c.Company("2000").Retention = []config.RetentionRule{{Kind: config.RetentionJournalEntry, Years: &zero}}
			c.NumberRanges = append(c.NumberRanges, config.NumberRange{Company: "2000", DocumentType: "journal_sa", FiscalYear: past, First: 100000,
				Last: 999999})
		}})
	pgtest.Exec(t, `UPDATE ledger.period_status SET status = 'closed', version = version + 1 WHERE tenant_id = $1 AND legal_entity_id = $2
		AND fiscal_year = $3 AND status = 'open'`, s.f.Tenant.ID, s.f.DE, past)
	return s, partner
}

// recordsArchive runs the archiver once, as the server wires it.
func recordsArchive(t *testing.T, s *stack) {
	t.Helper()
	a := &records.Archiver{Endpoints: app.Records(app.Config{Now: time.Now, Objects: s.objects}), Requesters: identity.Actors{},
		Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker", Now: time.Now}
	if _, err := a.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// TestRecords: against the real API, the compliance officer reads the
// company's retention status, follows a year past retention to start its
// archiving run, waits on the run's page while it is queued (polled,
// never slept on), sees it completed by the archiver and downloads its
// file uncached; asks again and is led to the same run; places a hold on
// the current year, releases it (refused first without a reason) and
// holds a business partner typed by number. Each route calls only the
// operations its inventory lists.
func TestRecords(t *testing.T) {
	t.Parallel()
	s, partner := recordsStack(t)
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(route, path string, wants ...string) page {
		t.Helper()
		r := b.get(path)
		status(t, path, r, http.StatusOK)
		p := r.page(t)
		holds(t, path, p.mainText(), wants...)
		inventoried(t, route, rec.take())
		return p
	}
	post := func(route, action string, v url.Values, done string) string {
		t.Helper()
		r := b.do(http.MethodPost, action, v)
		if r.status != http.StatusSeeOther || !strings.Contains(r.location(), "done="+done) {
			t.Fatalf("%s: got %d to %q, want 303 saying %s: %s", route, r.status, r.location(), done, r.body)
		}
		inventoried(t, route, rec.take())
		return r.location()
	}
	de, past := s.f.DE.String(), strconv.Itoa(recordsPast())
	retention := ui.RetentionFor(url.Values{ui.FieldCompany: {de}})
	status := get("GET /retention", retention, "0 years after the fiscal year ends", past)
	archive := ui.NewArchivingRunFor(url.Values{ui.FieldCompany: {de}, ui.FieldYear: {past}, ui.FieldRecordsKind: {"journal_entry"}})
	if !linksOf(status)[archive] {
		t.Fatalf("the retention status: no link to archive %s: %s", past, status.mainText())
	}

	form := get("GET /archiving-runs/new", archive, "Archive the year").form(ui.NewArchivingRunPath)
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, ui.FieldIdempotency: {field(form, ui.FieldIdempotency)}, ui.FieldCompany: {de},
		ui.FieldRecordsKind: {"journal_entry"}, ui.FieldYear: {past}}
	run := post("POST /archiving-runs/new", ui.NewArchivingRunPath, v, "queued")
	runPath, _, _ := strings.Cut(run, "?")
	get("GET /archiving-runs/{id}", run, "Waiting for the archiver", "The archiving run was queued.")
	poll := b.get(runPath+"?"+ui.RecordsView+"="+ui.RecordsViewStatus, "HX-Request", "true")
	if poll.status != http.StatusNoContent {
		t.Errorf("polled while queued: got %d, want 204", poll.status)
	}
	rec.take()
	recordsArchive(t, s)
	poll = b.get(runPath+"?"+ui.RecordsView+"="+ui.RecordsViewStatus, "HX-Request", "true")
	if poll.status != http.StatusOK || poll.header.Get("HX-Redirect") != runPath {
		t.Errorf("polled once completed: got %d to %q, want 200 sending the page again", poll.status, poll.header.Get("HX-Redirect"))
	}
	rec.take()
	id := strings.TrimPrefix(runPath, ui.ArchivingRunsPath+"/")
	doc := get("GET /archiving-runs/{id}", runPath, "Completed", "Download the file", id+".jsonl")
	if !linksOf(doc)[ui.ArchivingRunFilePath(id, 0)] {
		t.Error("a completed run: no download")
	}
	file := b.get(ui.ArchivingRunFilePath(id, 0))
	if file.status != http.StatusOK || file.header.Get("Content-Type") != "application/x-ndjson" || file.header.Get("Cache-Control") != "no-store" ||
		!strings.Contains(file.header.Get("Content-Disposition"), id+".jsonl") {
		t.Errorf("the file: got %d %v, want the archive uncached", file.status, file.header)
	}
	inventoried(t, "GET /archiving-runs/{id}/file", rec.take())
	get("GET /archiving-runs", ui.ArchivingRunsFor(url.Values{ui.FieldStatus: {"completed"}, ui.FieldYear: {past}}), past, "Completed")
	again := get("GET /archiving-runs/new", archive).form(ui.NewArchivingRunPath)
	v.Set(ui.FieldIdempotency, field(again, ui.FieldIdempotency))
	if got := post("POST /archiving-runs/new", ui.NewArchivingRunPath, v, "existing"); !strings.HasPrefix(got, runPath+"?") {
		t.Errorf("asked again: got %q, want the run %s", got, runPath)
	}
	get("GET /retention", retention, "Its archiving runs")

	recordsHolds(t, s, partner, b, rec, get, post)
}

// recordsHolds is TestRecords's holds: the current year held and
// released, a business partner held.
func recordsHolds(t *testing.T, s *stack, partner string, b *browser, rec *recorded, get func(string, string, ...string) page,
	post func(string, string, url.Values, string) string) {
	t.Helper()
	de, year := s.f.DE.String(), strconv.Itoa(fixture.Years()[0])
	newHold := ui.NewLegalHoldFor(url.Values{ui.FieldRecordsScope: {"fiscal_year"}, ui.FieldCompany: {de}, ui.FieldYear: {year}})
	form := get("GET /legal-holds/new", newHold, "Place the hold").form(ui.NewLegalHoldPath)
	v := url.Values{"csrf_token": {field(form, "csrf_token")}, ui.FieldIdempotency: {field(form, ui.FieldIdempotency)},
		ui.FieldRecordsScope: {"fiscal_year"}, ui.FieldCompany: {de}, ui.FieldYear: {year}, ui.FieldRecordsReason: {"Tax audit"}}
	hold := post("POST /legal-holds/new", ui.NewLegalHoldPath, v, "placed")
	holdPath, _, _ := strings.Cut(hold, "?")
	doc := get("GET /legal-holds/{id}", hold, "The legal hold was placed.", "Tax audit", "fiscal year "+year, "Release the hold")
	release := holdPath + "/" + ui.RecordsRelease
	rv := values(doc.form(release), "")
	r := b.do(http.MethodPost, release, rv)
	status(t, "released without a reason", r, http.StatusUnprocessableEntity)
	if got := field(r.page(t).form(release), ui.FieldIdempotency); got != rv.Get(ui.FieldIdempotency) {
		t.Errorf("refused by the screen: got key %q, want the one sent kept", got)
	}
	rec.take()
	rv.Set("comment", "Audit closed")
	get("GET /legal-holds/{id}", post("POST /legal-holds/{id}/release", release, rv, "released"), "The legal hold was released.", "Audit closed",
		"Released")
	get("GET /legal-holds", ui.LegalHoldsFor(url.Values{ui.FieldStatus: {"released"}}), "Tax audit")

	form = get("GET /legal-holds/new", ui.NewLegalHoldPath).form(ui.NewLegalHoldPath)
	v = url.Values{"csrf_token": {field(form, "csrf_token")}, ui.FieldIdempotency: {field(form, ui.FieldIdempotency)},
		ui.FieldRecordsScope: {"business_partner"}, ui.FieldRecordsPartner: {partner}, ui.FieldRecordsReason: {"Dispute"}}
	get("GET /legal-holds/{id}", post("POST /legal-holds/new", ui.NewLegalHoldPath, v, "placed"), "Dispute", partner)
	get("GET /legal-holds", ui.LegalHoldsPath, "Dispute", "Active")
}
