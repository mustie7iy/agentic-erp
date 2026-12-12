package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// mrpData is what the planning stack seeded: company 2000's plant P100
// with 10 EA of a bracket, below the reorder point the test plans it at.
type mrpData struct {
	f        fixture.Env
	plant    uuid.UUID
	material string
	outsider pgtest.Actor
}

// mrpStack is the workspace in front of a configured tenant whose
// approver plans materials, starts runs and reads what they propose; an
// outsider may only list companies and materials.
func mrpStack(t *testing.T) (*stack, *mrpData) {
	t.Helper()
	d := &mrpData{}
	perms := slices.Concat([]string{permMrpPlanRead, permMrpPlanWrite, permMrpRunStart, permReadAccounts, permReadStock}, fixture.InventoryPermissions)
	s := newStack(t, stackOptions{permissions: perms, extend: fixture.Inventory, seed: func(f fixture.Env) {
		d.f = f
		plant, location := f.Plant(t, f.DE, "P100")
		d.plant = plant
		_, d.material = f.Stock(t, f.DE, plant, location, fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average",
			Price: "2.50", Currency: "EUR", Quantity: "10"})
		d.outsider = roleHolder(t, f, "outsider", permReadCompanies, permReadMaterials)
	}})
	return s, d
}

// carryOutMrp carries the run out as the in-process planner does, this
// run alone: another package's runs in the same database stay queued.
func carryOutMrp(t *testing.T, f fixture.Env, run uuid.UUID) {
	t.Helper()
	var op uuid.UUID
	pgtest.Scan(t, `SELECT operation_id FROM mrp.run WHERE tenant_id = $1 AND id = $2`, []any{f.Tenant.ID, run}, &op)
	w := &workflows.Planner{Mrps: &workflows.Mrps{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker", Runs: app.MRP(app.Config{}),
		Actors: identity.Actors{}}}
	if err := w.Plan(context.Background(), workflows.MrpInput{TenantID: f.Tenant.ID, RunID: run, OperationID: op}); err != nil {
		t.Fatalf("carry the run out: %v", err)
	}
}

// TestMrpPages: against the real API, a planner plans the bracket at
// P100 through the form, finds the plan in the list and on its page with
// the plant's stock, changes it, starts a run of the plant that waits on
// its page, and once carried out sees what it planned and the
// requisition it proposed; each page calls only the operations its
// inventory lists and stays far below a page's weight. An outsider is
// refused by the API, and barred from the forms.
func TestMrpPages(t *testing.T) {
	t.Parallel()
	s, d := mrpStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	weigh := func(what string, r response) {
		t.Helper()
		if len(r.body) > 100_000 {
			t.Errorf("%s: got a page of %d bytes, want at most 100,000", what, len(r.body))
		}
	}

	form := b.get(ui.NewMaterialPlanPath + "?plant_id=" + d.plant.String())
	status(t, "the new plan's form", form, http.StatusOK)
	inventoried(t, "GET /planning/plans/new", rec.take())
	v := formValues(form.page(t).form(ui.NewMaterialPlanPath))
	v.Set("plant_id", d.plant.String())
	v.Set("material", d.material)
	v.Set("reorder_point", "30")
	v.Set("account", "150000")
	created := b.do(http.MethodPost, ui.NewMaterialPlanPath, v)
	if created.status != http.StatusSeeOther || !strings.HasSuffix(created.location(), "?done=created") {
		t.Fatalf("created: got %d to %q, want 303 to the plan", created.status, created.location())
	}
	inventoried(t, "POST /planning/plans/new", rec.take())
	planPath := strings.TrimSuffix(created.location(), "?done=created")

	list := b.get(ui.MaterialPlansPath + "?plant_id=" + d.plant.String() + "&material=" + d.material)
	status(t, "the list", list, http.StatusOK)
	holds(t, "the list", list.page(t).mainText(), d.material, "Bracket", "P100", "Reorder point", "30 EA", "Lot for lot")
	inventoried(t, "GET /planning/plans", rec.take())
	weigh("the list", list)

	plan := b.get(created.location())
	status(t, "the plan", plan, http.StatusOK)
	holds(t, "the plan", plan.page(t).mainText(), "The material plan is saved.", d.material, "150000", "Stock at the plant", "10 EA")
	inventoried(t, "GET /planning/plans/{id}", rec.take())
	weigh("the plan", plan)

	edit := planPath + "/edit"
	ev := formValues(b.get(edit).page(t).form(edit))
	inventoried(t, "GET /planning/plans/{id}/edit", rec.take())
	ev.Set("replenishment_lead_time_days", "5")
	changed := b.do(http.MethodPost, edit, ev)
	if changed.status != http.StatusSeeOther || changed.location() != planPath+"?done=changed" {
		t.Fatalf("changed: got %d to %q, want 303 to the plan", changed.status, changed.location())
	}
	inventoried(t, "POST /planning/plans/{id}/edit", rec.take())
	holds(t, "the plan changed", b.get(planPath).page(t).mainText(), "5 days")
	rec.take()

	start := ui.NewPlanningRunFor(d.plant.String())
	rf := b.get(start)
	status(t, "the run's form", rf, http.StatusOK)
	inventoried(t, "GET /planning/runs/new", rec.take())
	started := b.do(http.MethodPost, ui.NewPlanningRunPath, formValues(rf.page(t).form(ui.NewPlanningRunPath)))
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=started") {
		t.Fatalf("started: got %d to %q, want 303 to the run", started.status, started.location())
	}
	inventoried(t, "POST /planning/runs/new", rec.take())
	runPath := strings.TrimSuffix(started.location(), "?done=started")
	run := uuid.MustParse(strings.TrimPrefix(runPath, ui.PlanningRunsPath+"/"))

	waiting := b.get(started.location())
	holds(t, "the run waiting", waiting.page(t).mainText(), "The planning run is started.", "Waiting", "updates on its own")
	inventoried(t, "GET /planning/runs/{id}", rec.take())
	poll := b.get(ui.MrpRunStatusPath(run.String()), "HX-Request", "true")
	status(t, "polled while it waits", poll, http.StatusNoContent)

	carryOutMrp(t, d.f, run)
	ended := b.get(ui.MrpRunStatusPath(run.String()), "HX-Request", "true")
	if got := ended.header.Get("HX-Redirect"); got != runPath {
		t.Errorf("polled once ended: got HX-Redirect %q, want %q", got, runPath)
	}
	rec.take()
	done := b.get(runPath)
	status(t, "the run", done, http.StatusOK)
	holds(t, "the run", done.page(t).mainText(), "Completed", d.material, "Bracket", "Requisitions proposed 1")
	if !strings.Contains(done.body, `href="/purchasing/requisitions/`) {
		t.Error("the run: got no link to the requisition it proposed")
	}
	inventoried(t, "GET /planning/runs/{id}", rec.take())
	weigh("the run", done)

	runs := b.get(ui.PlanningRunsPath + "?status=completed&plant_id=" + d.plant.String())
	status(t, "the runs", runs, http.StatusOK)
	holds(t, "the runs", runs.page(t).mainText(), "P100", "Completed")
	inventoried(t, "GET /planning/runs", rec.take())
	weigh("the runs", runs)

	outsider := s.as(d.outsider)
	r := outsider.get(ui.MaterialPlansPath)
	status(t, "the outsider's list", r, http.StatusForbidden)
	r = outsider.get(runPath)
	status(t, "the outsider's run", r, http.StatusForbidden)
	for _, path := range []string{ui.NewMaterialPlanPath, edit, ui.NewPlanningRunPath} {
		status(t, "the outsider at "+path, outsider.get(path), http.StatusForbidden)
	}
	status(t, "the outsider's plan sent", outsider.do(http.MethodPost, ui.NewMaterialPlanPath, url.Values{"csrf_token": {outsider.csrf()},
		"idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
}
