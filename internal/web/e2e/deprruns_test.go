package e2e

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/workflows"
)

// depreciating is the stack of a configured tenant whose approver runs
// depreciation: company 2000's press (MACHINES), acquired for EUR
// 1,200.00 on 10 January 2026, and January's run carried out, which
// posted EUR 10.00.
type depreciating struct {
	stack
	f   fixture.Env
	run uuid.UUID
}

// carryOutDepreciation carries the run out as the workflow does, each
// step committed.
func carryOutDepreciation(t *testing.T, f fixture.Env, run uuid.UUID) {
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

func newDepreciating(t *testing.T) depreciating {
	t.Helper()
	f := fixture.NewWith(t, nil, func(doc *config.Config) { fixture.AssetClasses(doc) }, "assets.asset.read", "assets.asset.change",
		"assets.asset.post", "assets.depreciation.run", "ledger.entry.read", "ledger.entry.post", "ledger.account.read", "tenancy.org.read")
	t.Cleanup(func() {
		pgtest.Exec(t, `UPDATE platform.operation SET workflow_id = 'carried out by the test', version = version + 1
			WHERE tenant_id = $1 AND kind = $2 AND workflow_id IS NULL`, f.Tenant.ID, workflows.DepreciateKind)
	})
	a, _ := f.Must(201, "POST", "/v1/assets", fmt.Sprintf(`{"legal_entity_id": %q, "class_code": "MACHINES", "description": "Press"}`, f.DE), "")
	f.Must(201, "POST", "/v1/asset-acquisitions", fmt.Sprintf(`{"asset_id": %q, "offset_account_id": %q, "amount": {"amount": "1200.00", "currency": "EUR"},
		"posting_date": "2026-01-10"}`, a["id"], f.Account(t, "2000", "100000")), "")
	op, _ := f.Must(202, "POST", "/v1/depreciation-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "period": 1}`, f.DE), "")
	s := depreciating{f: f, run: uuid.MustParse(strings.TrimPrefix(op["resource"].(string), "/v1/depreciation-runs/"))}
	carryOutDepreciation(t, f, s.run)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkDeprRunPages checks the runs, the run carried out, the next
// period's preview, the asset history sheet by asset and the order
// expenses, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkDeprRunPages(t *testing.T, s depreciating, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	company := "legal_entity_id=" + s.f.DE.String()
	paths := []string{"/depreciation-runs", "/depreciation-runs/" + s.run.String(), "/depreciation-runs/new?" + company + "&fiscal_year=2026&period=2",
		"/asset-history-sheet?" + company + "&fiscal_year=2026&group_by=asset", "/asset-order-expenses?" + company + "&fiscal_year=2026"}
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

// TestDeprRunsInTheBrowser: the depreciation pages in English and French.
func TestDeprRunsInTheBrowser(t *testing.T) {
	checkDeprRunPages(t, newDepreciating(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestDeprRunsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestDeprRunsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkDeprRunPages(t, newDepreciating(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestDeprRunJobsInTheBrowser: the asset accountant's jobs as they do
// them, each state checked by axe. At a desktop's width they preview
// February's run from the runs' list, start it, and the run's page
// waits, asking for its status, until the run is carried out and shows
// it posted. At a phone's, in French, they ask for a period that is none
// and are told so on the field, then read the asset history sheet by
// asset.
func TestDeprRunJobsInTheBrowser(t *testing.T) {
	s := newDepreciating(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`input[name="` + name + `"]`) }
	scroll := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('#` + id + `').scrollIntoView({block: "center"})`)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/depreciation-runs"),
		chromedp.WaitVisible(chromedp.CSS(`a[href^="/depreciation-runs/new"]`)),
		chromedp.Click(chromedp.CSS(`a[href^="/depreciation-runs/new"]`)),
		chromedp.WaitVisible(input("period")),
		chromedp.SetValue(chromedp.CSS(`select[name="legal_entity_id"]`), s.f.DE.String()),
		chromedp.SetValue(input("fiscal_year"), "2026"),
		chromedp.SetValue(input("period"), "2"),
		scroll("deprrun-preview"), chromedp.Click(chromedp.CSS("#deprrun-preview")),
		chromedp.WaitVisible(chromedp.CSS("#deprrun-start-button")),
	); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "deprrun-preview-1280")
	if err := chromedp.Do(desk, scroll("deprrun-start-button"), chromedp.Click(chromedp.CSS("#deprrun-start-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "updates on its own")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "deprrun-waiting-1280")
	at, err := chromedp.Run(desk, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	carryOutDepreciation(t, s.f, uuid.MustParse(strings.TrimPrefix(at, "/depreciation-runs/")))
	waitFor(t, desk, at, "Depreciation posted")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "deprrun-posted-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/depreciation-runs/new?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(input("period")),
		chromedp.SetValue(input("period"), "17"),
		scroll("deprrun-preview"), chromedp.Click(chromedp.CSS("#deprrun-preview")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "period=17", "Saisissez une période de 1 à 16.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "deprrun-refused-390")
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/asset-history-sheet?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS(`select[name="group_by"]`)),
		chromedp.SetValue(chromedp.CSS(`select[name="group_by"]`), "asset"),
		chromedp.Submit(chromedp.CSS(`select[name="group_by"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "group_by=asset", "Press")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "deprrun-sheet-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
