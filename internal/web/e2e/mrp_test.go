package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/identity"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// planning is the stack of a configured tenant whose approver plans
// materials: company 2000's plant P100 holds 10 EA of a bracket planned
// by reorder point 30 EA, and a run of the plant carried out, which
// proposed a requisition; with a second material at the plant not
// planned yet.
type planning struct {
	stack
	f                  fixture.Env
	plant, plan, run   uuid.UUID
	bracket, unplanned string
}

// startMrp starts a run of the plant through the API and, with plan,
// carries it out as the in-process planner does, this run alone.
func (s planning) startMrp(t *testing.T, plan bool) uuid.UUID {
	t.Helper()
	o, _ := s.f.Must(202, "POST", "/v1/mrp-runs", fmt.Sprintf(`{"plant_id": %q}`, s.plant), "")
	run := uuid.MustParse(strings.TrimPrefix(o["resource"].(string), "/v1/mrp-runs/"))
	if plan {
		carryOutMrp(t, s.f, run)
	}
	return run
}

// carryOutMrp carries the run out as the in-process planner does.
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

func newPlanning(t *testing.T) planning {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.Inventory, append([]string{"tenancy.org.read", "inventory.stock.read", "ledger.account.read",
		"procurement.requisition.read", "procurement.requisition.create", "mrp.plan.read", "mrp.plan.write", "mrp.run.start"},
		fixture.InventoryPermissions...)...)
	s := planning{f: f}
	plant, location := f.Plant(t, f.DE, "P100")
	s.plant = plant
	item := fixture.StockItem{Description: "Bracket", Unit: "EA", Group: "BRACKETS", Control: "moving_average", Price: "2.50", Currency: "EUR", Quantity: "10"}
	var material string
	material, s.bracket = f.Stock(t, f.DE, plant, location, item)
	item.Description = "Hinge"
	_, s.unplanned = f.Stock(t, f.DE, plant, location, item)
	p, _ := f.Must(201, "POST", "/v1/material-plans", fmt.Sprintf(`{"plant_id": %q, "material_id": %q, "mrp_type": "reorder_point",
		"reorder_point": "30", "lot_size": "lot_for_lot", "account_id": %q}`, plant, material, f.Account(t, "2000", "150000")), "")
	s.plan = uuid.MustParse(p["id"].(string))
	s.run = s.startMrp(t, true)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkPlanningPages checks the plans, the plan, its change's form, the
// new plan's form, the runs, the run carried out and the run's form, in
// the languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkPlanningPages(t *testing.T, s planning, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	plan := "/planning/plans/" + s.plan.String()
	paths := []string{"/planning/plans", plan, plan + "/edit", "/planning/plans/new?plant_id=" + s.plant.String(), "/planning/runs",
		"/planning/runs/" + s.run.String(), "/planning/runs/new?plant_id=" + s.plant.String()}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, s.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestPlanningInTheBrowser: the planning pages in English and French.
func TestPlanningInTheBrowser(t *testing.T) {
	checkPlanningPages(t, newPlanning(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestPlanningInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestPlanningInPseudoLocalesInTheBrowser(t *testing.T) {
	checkPlanningPages(t, newPlanning(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestPlanningJobsInTheBrowser: the planner's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they plan the
// hinge from the list's form without its account and are told so on the
// field, what they typed kept; they name the account and land on the
// plan's page, which says so. At a desktop's they start a run of the
// plant from the plan's page: the run's page waits, asking for its
// status, and once the run is carried out shows what it planned.
func TestPlanningJobsInTheBrowser(t *testing.T) {
	s := newPlanning(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`input[name="` + name + `"]`) }
	save := chromedp.CSS("#mrp-plan-save")
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/planning/plans"),
		chromedp.WaitVisible(chromedp.CSS(`a[href="/planning/plans/new"]`)),
		chromedp.Navigate(s.url+"/planning/plans/new?plant_id="+s.plant.String()),
		chromedp.WaitVisible(input("material")),
		chromedp.SetValue(input("material"), s.unplanned),
		chromedp.SetValue(input("reorder_point"), "12,5"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#mrp-plan-save').scrollIntoView({block: "center"})`),
		chromedp.Click(save),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/planning/plans/new", "Saisissez le numéro du compte.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "mrp-plan-refused-390")
	if typed, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector('input[name="reorder_point"]').value`)); err != nil || typed != "12,5" {
		t.Errorf("what was typed after the refusal: got %q (%v), want it kept", typed, err)
	}
	if err := chromedp.Do(phone,
		chromedp.SetValue(input("account"), "150000"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#mrp-plan-save').scrollIntoView({block: "center"})`),
		chromedp.Click(save),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Les données de planification sont enregistrées.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "mrp-plan-created-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/planning/plans/"+s.plan.String()),
		chromedp.WaitVisible(chromedp.CSS("#mrp-plan-run")),
		chromedp.Click(chromedp.CSS("#mrp-plan-run")),
		chromedp.WaitVisible(chromedp.CSS("#mrp-run-start")),
		chromedp.Click(chromedp.CSS("#mrp-run-start")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "updates on its own")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "mrp-run-waiting-1280")
	at, err := chromedp.Run(desk, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	carryOutMrp(t, s.f, uuid.MustParse(strings.TrimPrefix(at, "/planning/runs/")))
	waitFor(t, desk, at, "Requisitions proposed")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "mrp-run-completed-1280")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
