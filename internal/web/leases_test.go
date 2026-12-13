package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// leaseCount is how many journal entries the tenant holds and how many
// lease runs.
func leaseCount(t *testing.T, s *stack) (entries, runs int) {
	t.Helper()
	pgtest.Scan(t, `SELECT (SELECT count(*) FROM ledger.journal_entry WHERE tenant_id = $1), (SELECT count(*) FROM leases.run WHERE tenant_id = $1)`,
		[]any{s.ten.ID}, &entries, &runs)
	return entries, runs
}

// TestLeases: against the real API, a person who may do everything with
// lease contracts enters one in company 2000 with the fixture's supplier
// as lessor and cost center CC-LEASE, its rate typed with a decimal
// point; corrects the draft's term; reads its payments and schedule;
// activates it, the form sent twice posting once; corrects the active
// contract's cost center with a reason; runs January 2026 for the
// company, again posting once; and reads the run, the lists and the
// split at January's end. Each route calls only what its inventory lists.
func TestLeases(t *testing.T) {
	t.Parallel()
	var company string
	permissions := []string{permLeaseRead, permLeaseWrite, permLeaseActivate, permLeaseRunPost, permReadEntries, permReadCenters}
	s := newStack(t, stackOptions{permissions: permissions, extend: func(doc *config.Config) { fixture.LeaseAccounts(doc, true) },
		seed: func(f fixture.Env) {
			company = f.DE.String()
			f.CostCenterFrom(t, f.DE, "CC-LEASE", "2026-01-01", nil)
			f.CostCenterFrom(t, f.DE, "CC-OTHER", "2026-01-01", nil)
		}})
	b := s.browser()
	b.signIn()
	rec := recordCalls(t, s)
	get := func(what, path, route string) page {
		t.Helper()
		r := b.get(path)
		status(t, what, r, http.StatusOK)
		inventoried(t, "GET "+route, rec.take())
		weigh(t, what, r)
		return r.page(t)
	}
	send := func(what, route string, form *html.Node, more url.Values, done string) string {
		t.Helper()
		v := formValues(form)
		for k, vs := range more {
			v[k] = vs
		}
		r := b.do(http.MethodPost, attrOf(form, "action"), v)
		if r.status != http.StatusSeeOther || !strings.HasSuffix(r.location(), "?done="+done) {
			t.Fatalf("%s: got %d to %q, want 303 saying %s", what, r.status, r.location(), done)
		}
		inventoried(t, "POST "+route, rec.take())
		return r.location()
	}

	nf := get("the new contract's form", ui.NewLeaseFor(url.Values{"legal_entity_id": {company}}), ui.NewLeasePath)
	created := send("entered", ui.NewLeasePath, nf.form(ui.NewLeasePath), url.Values{"lessor": {"bp90000001"}, "commencement_date": {"2026-01-01"},
		"term_months": {"12"}, "payment_amount": {"1000.00"}, "payment_frequency": {"monthly"}, "payment_timing": {"advance"},
		"annual_discount_rate_percent": {"4.5"}, "cost_center": {"cc-lease"}}, "created")
	lease := strings.TrimSuffix(created, "?done=created")
	op := get("the draft", created, "/leases/{id}")
	holds(t, "the draft", op.mainText(), "The lease contract is entered as a draft.", "BP90000001", "CC-LEASE", "Draft", "12", "1,000.00", "4.5",
		"Activate the contract")

	ef := get("the draft's correction", lease+"/edit", "/leases/{id}/edit")
	corrected := send("the draft corrected", "/leases/{id}/edit", ef.form(lease+"/edit"), url.Values{"term_months": {"24"}}, "corrected")
	op = get("the corrected draft", corrected, "/leases/{id}")
	holds(t, "the corrected draft", op.mainText(), "The contract is corrected.", "24")
	sched := get("the schedule", ui.LeaseFor(strings.TrimPrefix(lease, ui.LeasesPath+"/"), url.Values{"tab": {"schedule"}}), "/leases/{id}")
	holds(t, "the schedule", sched.mainText(), "Liability at start", "Right of use at end", "Totals")

	act := formByID(t, op, "lease-activate")
	before, _ := leaseCount(t, s)
	first := send("activated", "/leases/{id}/activate", act, nil, "activated")
	if again := send("activated again", "/leases/{id}/activate", act, nil, "activated"); again != first {
		t.Errorf("activated again: got %q, want %q", again, first)
	}
	if after, _ := leaseCount(t, s); after != before+1 {
		t.Errorf("the activation sent twice: got %d entries more, want 1", after-before)
	}
	op = get("active", first, "/leases/{id}")
	holds(t, "active", op.mainText(), "The contract is active: its activation is posted.", "Active", "What the activation posted", "Lease liability")

	ef = get("the active contract's correction", lease+"/edit", "/leases/{id}/edit")
	send("the active contract corrected", "/leases/{id}/edit", ef.form(lease+"/edit"), url.Values{"cost_center": {"cc-other"},
		"reason": {"Moved to the other team."}}, "corrected")

	rf := get("the run's form", ui.NewLeaseRunFor(url.Values{"legal_entity_id": {company}}), ui.NewLeaseRunPath)
	form := formByID(t, rf, "lease-run-form")
	more := url.Values{"fiscal_year": {"2026"}, "period": {"1"}}
	run := send("posted", ui.NewLeaseRunPath, form, more, "posted")
	if again := send("posted again", ui.NewLeaseRunPath, form, more, "posted"); again != run {
		t.Errorf("posted again: got %q, want %q", again, run)
	}
	if _, runs := leaseCount(t, s); runs != 1 {
		t.Errorf("the run sent twice: got %d runs, want 1", runs)
	}
	rp := get("the run", run, "/lease-runs/{id}")
	holds(t, "the run", rp.mainText(), "The lease run is posted.", "Period 1 of 2026", "CC-OTHER", "1 to 1")

	runs := get("the runs", ui.LeaseRunsFor(url.Values{"legal_entity_id": {company}}), ui.LeaseRunsPath)
	holds(t, "the runs", runs.mainText(), "2000", "Period 1 of 2026")
	list := get("the list", ui.LeasesFor(url.Values{"legal_entity_id": {company}, "lessor": {"bp90000001"}}), ui.LeasesPath)
	holds(t, "the list", list.mainText(), "BP90000001", "Active", "Monthly")
	split := get("the split", ui.LeaseSplitFor(url.Values{"legal_entity_id": {company}, "key_date": {"2026-01-31"}}), ui.LeaseSplitPath)
	holds(t, "the split", split.mainText(), "Current until", "260000 Lease liabilities", "CC-OTHER")
}
