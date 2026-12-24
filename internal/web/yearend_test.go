package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The year-end screens against the real API (batch 117, lane yearend).
// The year close is made here through the workspace itself, on a
// configuration with the fixture's year tasks; a carry-forward needs the
// next fiscal year and a retained earnings account (fixture.NextYear):
// without them its run is seen refused, with them it is run and read
// (TestCarryForwardRun). The stub tests hold the states no small tenant
// reaches (yearend_stub_test.go).

// yearEndData is what yearEndStack's tenant holds.
type yearEndData struct {
	f          fixture.Env
	accountant pgtest.Actor // works on the year close; holds every role, as the approvers do
	viewer     pgtest.Actor // may read closes and entries alone
	outsider   pgtest.Actor // may read nothing
}

// yearEndStack is the workspace in front of a configured tenant whose
// close template has year tasks: an accountant works on year closes and
// may run carry-forwards, a person may only read them and one may read
// nothing.
func yearEndStack(t *testing.T) (*stack, *yearEndData) {
	t.Helper()
	d := &yearEndData{}
	perms := append([]string{permYearEndRead, permYearEndManage, permYearEndSignOff, permCarryRun}, fixture.ClosePermissions...)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.YearTasks, seed: func(f fixture.Env) {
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
	t.Parallel()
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
	want := []string{yearClosePath(id) + "/assign ", yearClosePath(id) + "/complete AUDIT", yearClosePath(id) + "/check PARKED", yearClosePath(id) + "/sign-off "}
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
	holds(t, "after a completion and a check", p.mainText(), "Tasks done 2 of 3", "Done accountant", "Note Entered in period 13", "Last check Passed",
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
	t.Parallel()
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

// TestCarryForwardRun: the accountant carries company 2000's 2026 forward
// through the workspace against the API, on a tenant whose next fiscal
// year is set up and whose companies have a retained earnings account:
// the year's periods closed, the run is made and listed, and its page
// shows what the API computed from the year's one sale, the bank's
// balance carried and the year's result carried to retained earnings.
// Every route calls only the operations its inventory lists.
func TestCarryForwardRun(t *testing.T) {
	t.Parallel()
	var f fixture.Env
	var accountant pgtest.Actor
	perms := append(slices.Clone(fixture.YearEndPermissions), fixture.ClosePermissions...)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.NextYear, seed: func(env fixture.Env) {
		f, accountant = env, env.Person(t, "accountant")
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-10", "posting_date": "2026-03-10",
			"currency": "EUR", "header_text": "Sale", "lines": [{"account_id": %q, "amount": {"amount": "1000.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-1000.00", "currency": "EUR"}}]}`, f.DE, f.Account(t, "2000", "100000"), f.Account(t, "2000", "400000")), "")
		f.CloseYear(t, f.DE, 2026)
	}})
	b := s.as(accountant)
	rec := recordCalls(t, s)
	l := b.get("/carry-forwards?fiscal_year=2026").page(t)
	rec.take()
	r := postForm(b, l.form(ui.CarryRunPath), ui.CarryRunPath, url.Values{"legal_entity_id": {f.DE.String()}, "fiscal_year": {"2026"}})
	inventoried(t, "POST /carry-forwards/run", rec.take())
	want := "/carry-forwards?" + url.Values{"legal_entity_id": {f.DE.String()}, "fiscal_year": {"2026"}, "done": {"run"}}.Encode()
	if r.status != http.StatusSeeOther || r.location() != want {
		t.Fatalf("the run: got %d to %q, want 303 to %s: %s", r.status, r.location(), want, r.body)
	}
	l = b.get(r.location()).page(t)
	inventoried(t, "GET /carry-forwards", rec.take())
	holds(t, "the list after the run", l.mainText(), "The year is carried forward.", "2000 Acme GmbH 0L", "2026 into 2027 Current Computed from every year",
		"(1,000.00) EUR", "accountant")
	var run uuid.UUID
	pgtest.Scan(t, `SELECT id FROM ledger.carry_forward_run WHERE tenant_id = $1 AND legal_entity_id = $2`, []any{f.Tenant.ID, f.DE}, &run)
	if !linked(l, carryPath(run)) {
		t.Fatalf("the list after the run: no link to the run's page %s", carryPath(run))
	}
	p := b.get(carryPath(run)).page(t)
	inventoried(t, "GET /carry-forwards/{id}", rec.take())
	holds(t, "the run", p.mainText(), "Carry-forward 2026 into 2027 Current", "Company 2000 Acme GmbH", "Basis Computed from every year",
		"Retained earnings account 330000 Retained earnings", "Rows 2", "Run by accountant", "Year's result, local currency (1,000.00) EUR",
		"100000 Bank - Operating Asset Balance 1,000.00 EUR", "330000 Retained earnings", "Year's result (1,000.00) EUR")
	// The year is closed: a second run supersedes the first, which stays
	// readable and says so.
	again := postForm(b, b.get("/carry-forwards").page(t).form(ui.CarryRunPath), ui.CarryRunPath,
		url.Values{"legal_entity_id": {f.DE.String()}, "fiscal_year": {"2026"}})
	status(t, "the second run", again, http.StatusSeeOther)
	holds(t, "the first run after the second", b.get(carryPath(run)).page(t).mainText(), "Carry-forward 2026 into 2027 Superseded")
}
