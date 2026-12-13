package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// deprRunData is what the depreciation stack seeded: company 2000's press
// (MACHINES, straight line over ten years), acquired for EUR 1,200.00 on
// 10 January 2026 against the bank account, and an outsider who may only
// read assets.
type deprRunData struct {
	f        fixture.Env
	outsider pgtest.Actor
}

// deprRunStack is the workspace in front of a configured tenant with the
// asset classes of fixture.AssetClasses, whose approver reads assets,
// ledgers and entries and starts depreciation runs. The test carries its
// runs out: at the end their Operations still without a workflow are
// marked as taken.
func deprRunStack(t *testing.T) (*stack, *deprRunData) {
	t.Helper()
	d := &deprRunData{}
	perms := []string{permReadAssets, "assets.asset.change", permPostAssets, permDeprRunStart, permReadEntries, "ledger.entry.post", permReadAccounts}
	s := newStack(t, stackOptions{permissions: perms, extend: func(doc *config.Config) { fixture.AssetClasses(doc) }, seed: func(f fixture.Env) {
		d.f = f
		a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Press"}`, f.DE), "")
		f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q, "amount": {"amount": "1200.00",
			"currency": "EUR"}, "posting_date": "2026-01-10"}`, a["id"], f.Account(t, "2000", "100000")), "")
		d.outsider = roleHolder(t, f, "outsider", permReadAssets, permReadCompanies)
		t.Cleanup(func() {
			pgtest.Exec(t, `UPDATE platform.operation SET workflow_id = 'carried out by the test', version = version + 1
				WHERE tenant_id = $1 AND kind = $2 AND workflow_id IS NULL`, f.Tenant.ID, workflows.DepreciateKind)
		})
	}})
	return s, d
}

// deprRunCarryOut carries the run out as the workflow does: it plans the
// run, posts its batches and finishes it, each step committed.
func deprRunCarryOut(t *testing.T, f fixture.Env, run uuid.UUID) {
	t.Helper()
	h := app.Assets(app.Config{})
	step := func(fn func(ctx context.Context) error) {
		if err := apitest.Committed(t, f.Tenant, f.Tenant.Human, fn); err != nil {
			t.Fatalf("run %s: %v", run, err)
		}
	}
	var batches []int32
	step(func(ctx context.Context) error {
		var err error
		batches, err = h.PlanDepreciationRun(ctx, run)
		return err
	})
	for _, b := range batches {
		step(func(ctx context.Context) error { return h.PostDepreciationBatch(ctx, run, b) })
	}
	step(func(ctx context.Context) error { return h.FinishDepreciationRun(ctx, run) })
}

// deprRunCount is how many depreciation runs the tenant holds.
func deprRunCount(t *testing.T, f fixture.Env) int {
	t.Helper()
	var n int
	pgtest.Scan(t, `SELECT count(*) FROM assets.depreciation_run WHERE tenant_id = $1`, []any{f.Tenant.ID}, &n)
	return n
}

// TestDeprRunPages: against the real API, an asset accountant previews
// January 2026's depreciation of company 2000 and sees the press, starts
// the run, sends the same form again and one run is started, watches it
// wait, and once carried out sees it posted with its entry; then finds it
// in the runs' list, reads the asset history sheet, downloads it and
// reads the order expenses. Each page calls only the operations its
// inventory lists and stays far below a page's weight. An outsider is
// barred from the new run.
func TestDeprRunPages(t *testing.T) {
	t.Parallel()
	s, d := deprRunStack(t)
	rec := recordCalls(t, s)
	b := s.browser()
	b.signIn()
	company := d.f.DE.String()

	runPath := deprRunStartedIn(t, b, rec, d)
	if got := deprRunCount(t, d.f); got != 1 {
		t.Errorf("the start sent twice: got %d runs, want 1", got)
	}
	run := uuid.MustParse(strings.TrimPrefix(runPath, ui.DepreciationRunsPath+"/"))
	deprRunCarryOut(t, d.f, run)
	ended := b.get(ui.DepreciationRunStatusPath(run.String()), "HX-Request", "true")
	if got := ended.header.Get("HX-Redirect"); got != runPath {
		t.Errorf("polled once ended: got HX-Redirect %q, want %q", got, runPath)
	}
	rec.take()
	done := b.get(runPath)
	holds(t, "the run posted", done.page(t).mainText(), "Posted", "10.00")
	if !strings.Contains(done.body, `href="/journal/entries/`) {
		t.Error("the run posted: got no link to its entry")
	}
	inventoried(t, "GET /depreciation-runs/{id}", rec.take())
	weigh(t, "the run", done)

	runs := b.get(ui.DepreciationRunsPath + "?legal_entity_id=" + company + "&fiscal_year=2026")
	holds(t, "the runs", runs.page(t).mainText(), "2000", "Posted", "Period 1 of 2026")
	inventoried(t, "GET /depreciation-runs", rec.take())
	weigh(t, "the runs", runs)

	q := url.Values{ui.FieldCompany: {company}, ui.FieldYear: {"2026"}}
	sheet := b.get(ui.AssetHistorySheetFor(q))
	status(t, "the sheet", sheet, http.StatusOK)
	holds(t, "the sheet", sheet.page(t).mainText(), "MACHINES", "1,200.00", "10.00")
	inventoried(t, "GET /asset-history-sheet", rec.take())
	weigh(t, "the sheet", sheet)
	dl := b.get(ui.AssetHistorySheetCSVFor(q))
	holds(t, "the download", dl.body, `"MACHINES"`, "1200.00", "-10.00")
	inventoried(t, "GET /asset-history-sheet.csv", rec.take())
	expenses := b.get(ui.AssetOrderExpensesFor(q))
	status(t, "the order expenses", expenses, http.StatusOK)
	holds(t, "the order expenses", expenses.page(t).mainText(), "Nothing was expensed")
	inventoried(t, "GET /asset-order-expenses", rec.take())

	outsider := s.as(d.outsider)
	status(t, "the outsider at the new run", outsider.get(ui.NewDepreciationRunPath), http.StatusForbidden)
	status(t, "the outsider's run sent", outsider.do(http.MethodPost, ui.NewDepreciationRunPath, url.Values{"csrf_token": {outsider.csrf()},
		"idempotency_key": {uuid.NewString()}}), http.StatusForbidden)
}

// deprRunStartedIn previews January's run of company 2000, starts it, sends
// the start again and is led to the same run, sees it wait, and returns
// the run's page.
func deprRunStartedIn(t *testing.T, b *browser, rec *recorded, d *deprRunData) string {
	t.Helper()
	preview := b.get(ui.NewDepreciationRunFor(url.Values{ui.FieldCompany: {d.f.DE.String()}, ui.FieldYear: {"2026"}, ui.FieldPeriod: {"1"}}))
	status(t, "the preview", preview, http.StatusOK)
	holds(t, "the preview", preview.page(t).mainText(), "What the run would post", "Press", "MACHINES", "10.00", "620000")
	inventoried(t, "GET /depreciation-runs/new", rec.take())
	weigh(t, "the preview", preview)
	start := formValues(formByID(t, preview.page(t), "deprrun-start"))
	started := b.do(http.MethodPost, ui.NewDepreciationRunPath, start)
	if started.status != http.StatusSeeOther || !strings.HasSuffix(started.location(), "?done=started") {
		t.Fatalf("started: got %d to %q, want 303 to the run", started.status, started.location())
	}
	inventoried(t, "POST /depreciation-runs/new", rec.take())
	again := b.do(http.MethodPost, ui.NewDepreciationRunPath, start)
	if again.location() != started.location() {
		t.Errorf("the start sent again: got to %q, want the same run %q", again.location(), started.location())
	}
	rec.take()
	runPath := strings.TrimSuffix(started.location(), "?done=started")
	waiting := b.get(started.location())
	holds(t, "the run waiting", waiting.page(t).mainText(), "The depreciation run is started.", "updates on its own")
	inventoried(t, "GET /depreciation-runs/{id}", rec.take())
	poll := b.get(ui.DepreciationRunStatusPath(strings.TrimPrefix(runPath, ui.DepreciationRunsPath+"/")), "HX-Request", "true")
	status(t, "polled while it waits", poll, http.StatusNoContent)
	rec.take()
	return runPath
}
