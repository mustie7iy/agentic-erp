package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestAskableAgentsAreTheAPIs: the agents the form offers are the API's
// allow-list (app.Askable), each with the same parameters in kind and
// requirement, and every parameter has its words.
func TestAskableAgentsAreTheAPIs(t *testing.T) {
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(askableAgents))
	for _, a := range askableAgents {
		names = append(names, a.name)
		api, ok := catalog[a.name]
		if !ok {
			t.Errorf("%s: got an agent the API does not offer, want none", a.name)
			continue
		}
		if got, want := len(a.params), len(api.Params); got != want {
			t.Errorf("%s: got %d parameters, want %d", a.name, got, want)
			continue
		}
		for i, p := range api.Params {
			got := a.params[i]
			if got.name != p.Name || int(got.kind) != int(p.Kind) || got.required != p.Required {
				t.Errorf("%s: got parameter %+v, want %+v", a.name, got, p)
			}
			if agentRunParamLabels[got.name] == "" {
				t.Errorf("%s: got no words for %s, want them", a.name, got.name)
			}
		}
	}
	slices.Sort(names)
	if got, want := strings.Join(names, " "), strings.Join(catalog.Names(), " "); got != want {
		t.Errorf("got agents %s, want %s", got, want)
	}
}

// TestExceptionsReadsAreTheAPIs: an invoice's page offers the exceptions
// agent by the permissions the API requires of a person asking for it.
func TestExceptionsReadsAreTheAPIs(t *testing.T) {
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(slices.Values(exceptionsReads)), catalog[exceptionsAgent].Requires(); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// askPage is an invoice's page for its agent's button.
func askPage(b *browser, id uuid.UUID) url.Values {
	b.s.t.Helper()
	return formValues(formTo(b.get(invoicePath(id)).page(b.s.t), ui.NewAgentRunPath))
}

// TestAskAboutAnInvoice: against the real API, a held invoice's page
// offers to ask the exceptions agent, to a person who may, and leads to
// the run, whose page leads back to the invoice; a parked invoice and one
// with a recommendation open do not offer it. A page left open says why
// the agent no longer looks into the invoice, with the way back to it.
func TestAskAboutAnInvoice(t *testing.T) {
	t.Parallel()
	s, d := invoicesStack(t)
	for _, perm := range []string{permAgentRunRequest, permReadSuppliers} {
		s.f.Tenant.Grant(t, perm, s.f.Approver)
	}
	b := s.browser()
	b.signIn()
	offered := func(id uuid.UUID) bool { return strings.Contains(b.get(invoicePath(id)).body, "act-ask-agent") }
	if offered(d.variance) {
		t.Error("a recommendation open: got the agent offered, want none")
	}
	if offered(d.account) {
		t.Error("a parked invoice: got the agent offered, want none")
	}
	pgtest.Exec(t, `UPDATE agents.recommendation SET outcome = 'ignored', decided_by = $2, version = version + 1 WHERE id = $1`, d.rec, s.f.Approver.ID)
	if strings.Contains(s.as(d.viewer).get(invoicePath(d.variance)).body, "act-ask-agent") {
		t.Error("a person who may not ask: got the agent offered, want none")
	}
	// Asking needs the permissions the agent reads with (one of them here;
	// TestExceptionsReadsAreTheAPIs holds the list), and following the run
	// agents.session.read.
	for _, perm := range []string{permReadSuppliers, permReadRecommendations} {
		s.f.Tenant.Revoke(t, perm, s.f.Approver)
		if offered(d.variance) {
			t.Errorf("a person who may ask, without %s: got the agent offered, want none", perm)
		}
		s.f.Tenant.Grant(t, perm, s.f.Approver)
	}
	form, late := askPage(b, d.variance), askPage(b, d.variance)
	asked := b.do(http.MethodPost, ui.NewAgentRunPath, form)
	if asked.status != http.StatusSeeOther || !strings.HasSuffix(asked.location(), "?done=asked") {
		t.Fatalf("asked: got %d to %q, want 303 to the run", asked.status, asked.location())
	}
	run := b.get(asked.location()).page(t)
	holds(t, "the run", run.mainText(), "The run is asked for.", "Supplier invoice exceptions", "Supplier invoice Open the invoice")
	holds(t, "the run", run.raw, `href="`+invoicePath(d.variance)+`"`)

	open := s.f.Recommend(t, d.variance, "other", "Look at the price.")
	said := b.do(http.MethodPost, ui.NewAgentRunPath, late)
	status(t, "a recommendation open", said, http.StatusUnprocessableEntity)
	holds(t, "a recommendation open", said.page(t).mainText(), "The run was not asked for", "An agent's recommendation on this invoice is still open.", "Open the invoice")
	pgtest.Exec(t, `UPDATE agents.recommendation SET outcome = 'ignored', decided_by = $2, version = version + 1 WHERE id = $1`, open, s.f.Approver.ID)
	late.Set("parameters.invoice", d.account.String())
	late.Set("idempotency_key", uuid.NewString())
	said = b.do(http.MethodPost, ui.NewAgentRunPath, late)
	holds(t, "not on hold", said.page(t).mainText(), "The invoice is not on hold, so the agent has nothing to look into.", "Open the invoice")
	late.Set("parameters.invoice", uuid.NewString())
	late.Set("idempotency_key", uuid.NewString())
	said = b.do(http.MethodPost, ui.NewAgentRunPath, late)
	holds(t, "unknown", said.page(t).mainText(), "There is no such supplier invoice in a company you may act in.")
	if strings.Contains(said.page(t).mainText(), "Open the invoice") {
		t.Error("unknown: got a way to an invoice, want none")
	}
}

// TestAgentRunPages: against the real API, a person who may read and
// ask for runs finds no run yet, chooses the bid comparison, is told at
// the field an id that is none, asks with one and lands on the queued
// run's page; asking again is refused with the way to the queued run;
// cancelling it leaves it cancelled in the list. Each page calls only the
// operations its inventory lists.
func TestAgentRunPages(t *testing.T) {
	t.Parallel()
	catalog, err := app.Askable()
	if err != nil {
		t.Fatal(err)
	}
	perms := append(catalog["bid-compare"].Requires(), permAgentRunRequest, permReadRecommendations)
	// The stack's usual permissions are given once.
	perms = slices.DeleteFunc(perms, func(p string) bool {
		return slices.Contains(fixture.ApprovalPermissions, p) || strings.HasPrefix(p, "procurement.requisition.") ||
			strings.HasPrefix(p, "partner.supplier.") || p == "tenancy.org.read"
	})
	s := newStack(t, stackOptions{permissions: perms, seed: func(fixture.Env) {}})
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	empty := b.get(ui.AgentRunsPath)
	status(t, "the list", empty, http.StatusOK)
	holds(t, "the list", empty.page(t).mainText(), "No agent run here")
	inventoried(t, "GET /agent-runs", rec.take())
	holds(t, "the choice", b.get(ui.NewAgentRunPath).page(t).mainText(), "Bid comparison")
	inventoried(t, "GET /agent-runs/new", rec.take())
	form := formValues(b.get(ui.NewAgentRunPath + "?agent=bid-compare").page(t).form(ui.NewAgentRunPath))
	rec.take()
	form.Set("parameters.rfq", "not-an-id")
	wrong := b.do(http.MethodPost, ui.NewAgentRunPath, form)
	status(t, "wrong", wrong, http.StatusUnprocessableEntity)
	holds(t, "wrong", wrong.page(t).raw, "Enter an id of 36 characters", `value="not-an-id"`)
	rec.take()
	rfq := uuid.NewString()
	form = formValues(wrong.page(t).form(ui.NewAgentRunPath))
	form.Set("parameters.rfq", rfq)
	asked := b.do(http.MethodPost, ui.NewAgentRunPath, form)
	if asked.status != http.StatusSeeOther || !strings.HasSuffix(asked.location(), "?done=asked") {
		t.Fatalf("asked: got %d to %q, want 303 to the run", asked.status, asked.location())
	}
	inventoried(t, "POST /agent-runs/new", rec.take())
	runPath := strings.TrimSuffix(asked.location(), "?done=asked")
	run := b.get(asked.location())
	holds(t, "the run", run.page(t).mainText(), "The run is asked for.", "Bid comparison", rfq, "Queued", "Waiting for a runner")
	inventoried(t, "GET /agent-runs/{id}", rec.take())
	form.Set("idempotency_key", uuid.NewString())
	again := b.do(http.MethodPost, ui.NewAgentRunPath, form)
	status(t, "again", again, http.StatusConflict)
	holds(t, "again", again.page(t).raw, "already queued", `href="`+runPath+`"`)
	inventoried(t, "POST /agent-runs/new", rec.take())
	cancel := formValues(run.page(t).form(runPath + "/cancel"))
	cancelled := b.do(http.MethodPost, runPath+"/cancel", cancel)
	if cancelled.status != http.StatusSeeOther || cancelled.location() != runPath+"?done=cancelled" {
		t.Fatalf("cancelled: got %d to %q, want 303 to the run", cancelled.status, cancelled.location())
	}
	inventoried(t, "POST /agent-runs/{id}/cancel", rec.take())
	holds(t, "the run cancelled", b.get(cancelled.location()).page(t).mainText(), "The run is cancelled.", "Cancelled by")
	cancel.Set("idempotency_key", uuid.NewString()) // the same key would replay the cancellation
	stale := b.do(http.MethodPost, runPath+"/cancel", cancel)
	status(t, "stale", stale, http.StatusPreconditionFailed)
	holds(t, "stale", stale.page(t).mainText(), "The run was not cancelled", "Only a queued run is cancelled.")
	holds(t, "the list", b.get(ui.AgentRunsPath+"?requested_by=me&agent=bid-compare").page(t).mainText(), "Bid comparison", "Cancelled", rfq)
}
