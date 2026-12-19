package web

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/audit"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// oversightPerms are the permissions of the person who oversees the
// background jobs and the audit evidence: every read and write of the
// lane, and the audit events' read, with which an export carries the
// client addresses.
var oversightPerms = []string{permReadOperations, permCancelOperations, permOversightExport, permOversightVerify, permReadAudit}

// TestOversightJobPages: against the real API, a person who oversees the
// jobs checks the audit chain from the form and lands on the job's page,
// which shows the verdict, and finds the check in the list by its kind;
// a queued job's page asks for its status again and offers its
// cancellation, which leaves it cancelled. Each page calls only the
// operations its inventory lists.
func TestOversightJobPages(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: oversightPerms, seed: func(fixture.Env) {}})
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	holds(t, "the empty list", b.get(ui.OversightJobsPath+"?status=running").page(t).mainText(), "No background job here")
	inventoried(t, "GET /operations", rec.take())
	form := formValues(b.get(ui.OversightVerifyPath).page(t).form(ui.OversightVerifyPath))
	inventoried(t, "GET /audit-exports/verify", rec.take())
	form.Set(ui.FieldOversightFromSeq, "999999")
	wrong := b.do(http.MethodPost, ui.OversightVerifyPath, form)
	status(t, "out of range", wrong, http.StatusUnprocessableEntity)
	holds(t, "out of range", wrong.page(t).mainText(), "The check was not started", "within the audit chain")
	inventoried(t, "POST /audit-exports/verify", rec.take())
	form = formValues(wrong.page(t).form(ui.OversightVerifyPath))
	form.Set(ui.FieldOversightFromSeq, "")
	started := b.do(http.MethodPost, ui.OversightVerifyPath, form)
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=verified") {
		t.Fatalf("started: got %d to %q, want 303 to the job", started.status, started.location())
	}
	inventoried(t, "POST /audit-exports/verify", rec.take())
	job := b.get(started.location())
	holds(t, "the check", job.page(t).mainText(), "The check of the audit chain is started.", "Audit chain check", "Done", "Verified",
		"Events checked")
	inventoried(t, "GET /operations/{id}", rec.take())
	holds(t, "the list", b.get(ui.OversightJobsPath+"?kind=audit.verify").page(t).mainText(), "Audit chain check", "audit.verify")
	rec.take()

	queued := uuid.New()
	pgtest.Exec(t, `INSERT INTO platform.operation (tenant_id, id, kind, status, created_by, updated_by) VALUES ($1, $2, 'mrp.run', 'queued', $3, $3)`,
		s.ten.ID, queued, s.person.ID)
	page := ui.OversightJobPath(queued.String())
	if r := b.get(ui.OversightJobStatusPath(queued.String()), "HX-Request", "true"); r.status != http.StatusNoContent {
		t.Errorf("the poll while queued: got %d, want 204", r.status)
	}
	rec.take()
	cancel := formValues(b.get(page).page(t).form(ui.OversightJobCancelPath(queued.String())))
	rec.take()
	cancelled := b.do(http.MethodPost, ui.OversightJobCancelPath(queued.String()), cancel)
	if cancelled.status != http.StatusSeeOther || cancelled.location() != page+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q, want 303 to the job", cancelled.status, cancelled.location())
	}
	inventoried(t, "POST /operations/{id}/cancel", rec.take())
	holds(t, "the job cancelled", b.get(cancelled.location()).page(t).mainText(), "The job is cancelled.", "Cancelled", "Planning run")
	cancel.Set(ui.FieldIdempotency, uuid.NewString()) // the same key would replay the cancellation
	again := b.do(http.MethodPost, ui.OversightJobCancelPath(queued.String()), cancel)
	status(t, "again", again, http.StatusConflict)
	holds(t, "again", again.page(t).mainText(), "The job was not cancelled", "The job has ended")
}

// TestOversightExportPages: against the real API, the person requests an
// export of the stack's company over a period, told first at the field a
// day that is none, lands on the export's page, queued; once the exporter
// has written it, the page shows what it holds, the chain verified and
// its files, each downloaded as the API hands it out and never cached;
// the list shows it by its company. Each page calls only the operations
// its inventory lists.
func TestOversightExportPages(t *testing.T) {
	t.Parallel()
	s := newStack(t, stackOptions{permissions: oversightPerms, seed: func(fixture.Env) {}})
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	holds(t, "the empty list", b.get(ui.OversightExportsPath).page(t).mainText(), "No audit evidence export here", "Request an export",
		"Check the audit chain")
	inventoried(t, "GET /audit-exports", rec.take())
	drawn := b.get(ui.NewOversightExportPath).page(t)
	inventoried(t, "GET /audit-exports/new", rec.take())
	form := formValues(drawn.form(ui.NewOversightExportPath))
	if form.Get(ui.FieldOversightCompanies) == "" || form.Get(ui.FieldFrom) == "" || form.Get(ui.FieldTo) == "" {
		t.Fatalf("the form: got %v, want a company chosen and its previous month", form)
	}
	form.Set(ui.FieldFrom, "yesterday")
	wrong := b.do(http.MethodPost, ui.NewOversightExportPath, form)
	status(t, "wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "wrong", wrong.page(t).raw, "Enter a day as YYYY-MM-DD.", `value="yesterday"`)
	rec.take()
	form = formValues(wrong.page(t).form(ui.NewOversightExportPath))
	form.Set(ui.FieldFrom, form.Get(ui.FieldTo))
	requested := b.do(http.MethodPost, ui.NewOversightExportPath, form)
	if requested.status != http.StatusSeeOther || !strings.HasSuffix(requested.location(), "?done=requested") {
		t.Fatalf("requested: got %d to %q, want 303 to the export", requested.status, requested.location())
	}
	inventoried(t, "POST /audit-exports/new", rec.take())
	export := strings.TrimSuffix(requested.location(), "?done=requested")
	holds(t, "queued", b.get(requested.location()).page(t).mainText(), "The export is requested.", "Queued", "Being written")
	inventoried(t, "GET /audit-exports/{id}", rec.take())
	exporter := &audit.EvidenceExporter{Endpoints: app.Audit(app.Config{Objects: s.objects}), Requesters: identity.Actors{}, Pool: pgtest.Pool(t),
		AppRole: "erp_app", WorkerRole: "erp_worker"}
	if _, err := exporter.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	poll := b.get(export+"?part=status", "HX-Request", "true")
	if got := poll.header.Get("HX-Redirect"); got != export {
		t.Errorf("the poll once written: got HX-Redirect %q, want %q", got, export)
	}
	rec.take()
	done := b.get(export).page(t)
	holds(t, "completed", done.mainText(), "Completed", "Verified", "manifest.json", "audit_events.jsonl", "journal_entries.jsonl",
		"The audit events hold people's client addresses")
	rec.take()
	for _, name := range []string{"manifest.json", "audit_events.jsonl"} {
		r := b.get(ui.OversightExportFilePath(strings.TrimPrefix(export, ui.OversightExportsPath+"/"), name))
		status(t, name, r, http.StatusOK)
		if r.header.Get("Cache-Control") != "no-store" || !strings.HasPrefix(r.header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s: got Cache-Control %q and Content-Disposition %q, want no-store and an attachment", name, r.header.Get("Cache-Control"),
				r.header.Get("Content-Disposition"))
		}
		inventoried(t, "GET /audit-exports/{id}/files/{name}", rec.take())
	}
	holds(t, "the list", b.get(ui.OversightExportsPath+"?status=completed&legal_entity_id="+s.f.US.String()).page(t).mainText(), "Completed")
	inventoried(t, "GET /audit-exports", rec.take())
	status(t, "no such file", b.get(export+"/files/nothing.jsonl"), http.StatusNotFound)
}
