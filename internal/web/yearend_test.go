package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The year-end screens against the real API (batch 117, lane yearend). No
// fixture holds a year close or a carry-forward: the year close is made
// here through the workspace itself, on a configuration whose year tasks
// this file adds; a carry-forward needs a second fiscal year set up,
// which the fixture has none of, so its run is seen refused here and its
// pages are held by the stub tests (yearend_stub_test.go).

// yearEndData is what yearEndStack's tenant holds.
type yearEndData struct {
	f          fixture.Env
	accountant pgtest.Actor // works on the year close; holds every role, as the approvers do
	viewer     pgtest.Actor // may read closes and entries alone
	outsider   pgtest.Actor // may read nothing
}

// yearEndTasksOf gives every company the year tasks of a small checklist:
// the auditors' adjustments, the equity review that waits for them, and
// the check that nothing of the year is left parked.
func yearEndTasksOf(doc *config.Config) {
	doc.Close.YearTasks = []config.CloseTask{
		{Code: "AUDIT", Name: "Auditors' adjustments entered", Kind: config.CloseManual, DueDay: 20},
		{Code: "EQUITY", Name: "Retained earnings reviewed", Kind: config.CloseManual, DueDay: 25, DependsOn: []string{"AUDIT"}},
		{Code: "PARKED", Name: "No entry of the year left parked", Kind: config.CloseCheck, Check: "no_parked_entries", DueDay: 20},
	}
}

// yearEndStack is the workspace in front of a configured tenant whose
// close template has year tasks: an accountant works on year closes and
// may run carry-forwards, a person may only read them and one may read
// nothing.
func yearEndStack(t *testing.T) (*stack, *yearEndData) {
	t.Helper()
	d := &yearEndData{}
	perms := append([]string{permYearEndRead, permYearEndManage, permYearEndSignOff, permCarryRun}, fixture.ClosePermissions...)
	s := newStack(t, stackOptions{permissions: perms, extend: yearEndTasksOf, seed: func(f fixture.Env) {
		d.f = f
		d.accountant = f.Person(t, "accountant")
		d.viewer = roleHolder(t, f, "viewer", permYearEndRead, permReadEntries)
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// actOnYearClose posts the form of the verb on the task (the sign-off's
// with no task) as the close's page offers it, with the fields given
// besides its own.
func actOnYearClose(b *browser, id uuid.UUID, task, verb string, fields url.Values) response {
	b.s.t.Helper()
	f := taskForm(b.get(yearClosePath(id)).page(b.s.t), id, task, verb)
	if f == nil {
		b.s.t.Fatalf("year close %s: no %s form for %q", id, verb, task)
	}
	return postForm(b, f, yearClosePath(id)+"/"+verb, fields)
}

// TestYearEndJob is the accountant's job at the year's end, through the
// workspace against the API: start company 2000's year close of 2026,
// whose checklist is the year tasks; complete a task with a note, run a
// check, reopen the task with a reason and complete it again; the
// sign-off is refused to the person who completed a task, and to another
// while a manual task is open; a second close of the year is refused.
// Every route calls only the operations its inventory lists.
func TestYearEndJob(t *testing.T) {
	s, d := yearEndStack(t)
	b := s.as(d.accountant)
	rec := recordCalls(t, s)
	l := b.get("/year-end").page(t)
	holds(t, "the list before", l.mainText(), "No year close matches.", "Start a year close", "Balance carry-forwards")
	inventoried(t, "GET /year-end", rec.take())

	start := func() response {
		return postForm(b, b.get("/year-end").page(t).form(ui.YearEndStartPath), ui.YearEndStartPath,
			url.Values{"legal_entity_id": {d.f.DE.String()}, "fiscal_year": {"2026"}})
	}
	rec.take()
	r := start()
	inventoried(t, "POST /year-end/start", rec.take())
	rest, ok := strings.CutPrefix(strings.TrimSuffix(r.location(), "?done=created"), "/year-end/")
	id, err := uuid.Parse(rest)
	if r.status != http.StatusSeeOther || !ok || err != nil {
		t.Fatalf("the start: got %d to %q, want 303 to the close's page: %s", r.status, r.location(), r.body)
	}
	p := b.get(r.location()).page(t)
	inventoried(t, "GET /year-end/{id}", rec.take())
	holds(t, "the close", p.mainText(), "Year close 2026 Open", "The year close is open.", "Company 2000 Acme GmbH", "Year ends 2026-12-31", "Tasks done 0 of 3",
		"1 AUDIT Auditors' adjustments entered Manual", "2 EQUITY Retained earnings reviewed Manual", "Open Waits for AUDIT",
		"3 PARKED No entry of the year left parked Check", "0L", "(leading ledger)", "12 Regular Open", "13 Special Closed")
	want := []string{yearClosePath(id) + "/complete AUDIT", yearClosePath(id) + "/check PARKED", yearClosePath(id) + "/sign-off "}
	if got := formsTo(p, yearClosePath(id)+"/"); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the actions offered: got %v, want %v", got, want)
	}

	done := func(what string, r response, notice string) {
		t.Helper()
		if want := yearClosePath(id) + "?done=" + notice; r.status != http.StatusSeeOther || r.location() != want {
			t.Fatalf("%s: got %d to %q, want %s: %s", what, r.status, r.location(), want, r.body)
		}
	}
	done("the completion", actOnYearClose(b, id, "AUDIT", ui.YearTaskComplete, url.Values{"comment": {"Entered in period 13"}}), "completed")
	inventoried(t, "POST /year-end/{id}/complete", rec.take())
	done("the check", actOnYearClose(b, id, "PARKED", ui.YearTaskCheck, nil), "checked")
	inventoried(t, "POST /year-end/{id}/check", rec.take())
	p = b.get(yearClosePath(id)).page(t)
	holds(t, "after a completion and a check", p.mainText(), "Tasks done 2 of 3", "Done – accountant", "Note Entered in period 13", "Last check Passed",
		"Checked by accountant")
	r = actOnYearClose(b, id, "AUDIT", ui.YearTaskReopen, nil)
	status(t, "a reopening without a reason", r, http.StatusUnprocessableEntity)
	rec.take()
	done("the reopening", actOnYearClose(b, id, "AUDIT", ui.YearTaskReopen, url.Values{"comment": {"An adjustment is missing"}}), "reopened")
	inventoried(t, "POST /year-end/{id}/reopen", rec.take())
	holds(t, "after the reopening", b.get(yearClosePath(id)).page(t).mainText(), "Tasks done 1 of 3")
	done("the completion again", actOnYearClose(b, id, "AUDIT", ui.YearTaskComplete, nil), "completed")

	// The sign-off is refused while a manual task is open; with every
	// task done, to who completed one, and to another person while a
	// regular period of the year is not locked. Each leaves the close open.
	rec.take()
	r = actOnYearClose(b, id, "", ui.YearEndSignOff, url.Values{"comment": {"Closed"}})
	inventoried(t, "POST /year-end/{id}/sign-off", rec.take())
	status(t, "a sign-off with a task open", r, http.StatusConflict)
	holds(t, "a sign-off with a task open", r.page(t).mainText(), "The year close was not changed", "A manual task is still open.", "closing.tasks_open",
		"Closed")
	done("the last completion", actOnYearClose(b, id, "EQUITY", ui.YearTaskComplete, nil), "completed")
	r = actOnYearClose(b, id, "", ui.YearEndSignOff, nil)
	status(t, "the preparer's sign-off", r, http.StatusConflict)
	holds(t, "the preparer's sign-off", r.page(t).mainText(), "Another person signs it off.", "closing.signer_is_preparer")
	r = actOnYearClose(s.as(d.f.Approver), id, "", ui.YearEndSignOff, nil)
	status(t, "a sign-off with periods not locked", r, http.StatusConflict)
	holds(t, "a sign-off with periods not locked", r.page(t).mainText(), "A regular period of the year is not locked in a covered ledger.",
		"Year close 2026 Open")

	r = start()
	status(t, "a second close of the year", r, http.StatusConflict)
	holds(t, "a second close of the year", r.page(t).mainText(), "The year close was not started", "The company already has a year close of this fiscal year.")
	l = b.get("/year-end?status=open&legal_entity_id=" + d.f.DE.String()).page(t)
	holds(t, "the list after", l.mainText(), "2000 Acme GmbH 2026 2026-12-31 Open 3 of 3")
	if !linked(l, yearClosePath(id)) {
		t.Error("the list after: no link to the close's page")
	}
	if got := b.get("/year-end?status=signed_off").page(t).mainText(); !strings.Contains(got, "No year close matches.") {
		t.Errorf("the closes signed off: got %q, want none", got)
	}

	// A reader sees the close and is offered nothing; a person without
	// the permission is told so; a close that is none is not found.
	p = s.as(d.viewer).get(yearClosePath(id)).page(t)
	holds(t, "a reader", p.mainText(), "Year close 2026 Open", "You may read this year close.")
	if got := formsTo(p, yearClosePath(id)+"/"); len(got) != 0 {
		t.Errorf("a reader: got the actions %v, want none", got)
	}
	out := s.as(d.outsider)
	status(t, "the list without the permission", out.get("/year-end"), http.StatusForbidden)
	status(t, "the close without the permission", out.get(yearClosePath(id)), http.StatusForbidden)
	status(t, "a close that is none", b.get(yearClosePath(uuid.New())), http.StatusNotFound)
}

// TestCarryForwardsAgainstTheAPI: the carry-forward runs' list of a
// tenant without runs, and the run of 2026 refused by the API (the
// fixture's tenant has no retained earnings account and no next year),
// said on the list with what was sent; a run that is none is not found.
// Every route calls only the operations its inventory lists.
func TestCarryForwardsAgainstTheAPI(t *testing.T) {
	s, d := yearEndStack(t)
	b := s.as(d.accountant)
	rec := recordCalls(t, s)
	l := b.get("/carry-forwards?fiscal_year=2026").page(t)
	inventoried(t, "GET /carry-forwards", rec.take())
	holds(t, "the list", l.mainText(), "Balance carry-forwards", "No carry-forward run matches.", "Carry a fiscal year forward")
	r := postForm(b, l.form(ui.CarryRunPath), ui.CarryRunPath, url.Values{"legal_entity_id": {d.f.DE.String()}, "fiscal_year": {"2026"}})
	inventoried(t, "POST /carry-forwards/run", rec.take())
	if r.status != http.StatusConflict && r.status != http.StatusUnprocessableEntity {
		t.Fatalf("the run: got %d, want the API's refusal: %s", r.status, r.body)
	}
	p := r.page(t)
	holds(t, "the run refused", p.mainText(), "The year was not carried forward", "No carry-forward run matches.")
	if got := field(p.form(ui.CarryRunPath), "fiscal_year"); got != "2026" || p.selected("carry-run-company") != d.f.DE.String() {
		t.Errorf("the form after the refusal: got year %q and company %q, want what was sent", got, p.selected("carry-run-company"))
	}
	status(t, "a run that is none", b.get(carryPath(uuid.New())), http.StatusNotFound)
	inventoried(t, "GET /carry-forwards/{id}", rec.take())
	status(t, "the list without the permission", s.as(d.outsider).get("/carry-forwards"), http.StatusForbidden)
	// A reader of entries sees the list and is not offered the run.
	if got := s.as(d.viewer).get("/carry-forwards").page(t).all("form", "erp-form"); len(got) != 0 {
		t.Errorf("a reader: got %d forms, want no run offered", len(got))
	}
}
