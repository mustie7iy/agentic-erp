package e2e

import (
	"context"
	"fmt"
	"log/slog"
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

// settling is the stack of a configured tenant whose approver settles
// internal orders: company 2000's order FAIR-26, ruled to cost center
// 2000, charged EUR 10.00 in May and 7.00 in June, and NO-RULE without a
// rule, charged 10.00 in May; a run of the company up to May carried
// out, which settled FAIR-26 and refused NO-RULE.
type settling struct {
	stack
	f         fixture.Env
	fair, run uuid.UUID
}

// carryOutSettlement carries the run out as the in-process settler does,
// this run alone.
func carryOutSettlement(t *testing.T, f fixture.Env, run uuid.UUID) {
	t.Helper()
	var op uuid.UUID
	pgtest.Scan(t, `SELECT operation_id FROM controlling.settlement_run WHERE tenant_id = $1 AND id = $2`, []any{f.Tenant.ID, run}, &op)
	w := &workflows.Settler{Settlements: &workflows.Settlements{Pool: pgtest.Pool(t), AppRole: "erp_app", WorkerRole: "erp_worker",
		Runs: app.Controlling(app.Config{}), Actors: identity.Actors{}}, Log: slog.New(slog.DiscardHandler)}
	if err := w.Settle(context.Background(), workflows.SettlementInput{TenantID: f.Tenant.ID, RunID: run, OperationID: op}); err != nil {
		t.Fatalf("carry the run out: %v", err)
	}
}

func newSettling(t *testing.T) settling {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "controlling.order.read", "controlling.order.write", "controlling.order.release", "controlling.order.settle",
		"ledger.entry.read", "ledger.entry.post", "tenancy.org.read")
	t.Cleanup(func() {
		pgtest.Exec(t, `UPDATE platform.operation SET workflow_id = 'carried out by the test', version = version + 1
			WHERE tenant_id = $1 AND kind IN ($2, $3) AND workflow_id IS NULL`, f.Tenant.ID, workflows.SettleKind, workflows.ReverseSettlementKind)
	})
	s := settling{f: f}
	c := f.CostCenters(t, nil)
	office, bank := f.Account(t, "2000", "520000"), f.Account(t, "2000", "100000")
	charge := func(order any, day, amount string) {
		f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": %q, "posting_date": %q, "currency": "EUR",
			"lines": [{"account_id": %q, "amount": {"amount": %q, "currency": "EUR"}, "internal_order_id": %q},
			{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, f.DE, day, day, office, amount, order, bank, amount), "")
	}
	for _, code := range []string{"FAIR-26", "NO-RULE"} {
		o, _ := f.Must(201, "POST", "/v1/internal-orders", fmt.Sprintf(`{"legal_entity_id": %q, "code": %q, "name": "Order %s",
			"responsible_cost_center_id": %q}`, f.DE, code, code, c.Admin), "")
		path := "/v1/internal-orders/" + o["id"].(string)
		f.Must(200, "POST", path+":release", "", `"1"`)
		charge(o["id"], "2026-05-10", "10.00")
		if code == "FAIR-26" {
			s.fair = uuid.MustParse(o["id"].(string))
			f.Must(200, "PATCH", path+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id": %q}`, c.Sales), `"2"`)
			charge(o["id"], "2026-06-10", "7.00")
		}
	}
	op, _ := f.Must(202, "POST", "/v1/internal-order-settlement-runs", fmt.Sprintf(`{"legal_entity_id": %q, "fiscal_year": 2026, "fiscal_period": 5}`, f.DE), "")
	s.run = uuid.MustParse(strings.TrimPrefix(op["resource"].(string), "/v1/internal-order-settlement-runs/"))
	carryOutSettlement(t, f, s.run)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// checkSettlementPages checks the order's settlements, its settlement's
// form, the runs, the run carried out and the new run's preview, in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkSettlementPages(t *testing.T, s settling, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	order := "/internal-orders/" + s.fair.String()
	paths := []string{order + "/settlements", order + "/settle", "/settlement-runs", "/settlement-runs/" + s.run.String(),
		"/settlement-runs/new?legal_entity_id=" + s.f.DE.String() + "&fiscal_year=2026&period=6"}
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

// TestSettlementsInTheBrowser: the settlement pages in English and French.
func TestSettlementsInTheBrowser(t *testing.T) {
	checkSettlementPages(t, newSettling(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSettlementsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestSettlementsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSettlementPages(t, newSettling(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSettleJobsInTheBrowser: the controller's jobs as they do them, each
// state checked by axe. At a desktop's width they preview the company's
// run up to June from the runs' list, start it, and the run's page waits,
// asking for its status, until the run is carried out and shows FAIR-26
// settled. At a phone's, in French, they settle FAIR-26 from its
// settlements up to a period that is none and are told so on the field;
// up to June, they are told nothing was left to settle, since the run
// settled it.
func TestSettleJobsInTheBrowser(t *testing.T) {
	s := newSettling(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`input[name="` + name + `"]`) }
	scroll := func(id string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`document.querySelector('#` + id + `').scrollIntoView({block: "center"})`)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/settlement-runs"),
		chromedp.WaitVisible(chromedp.CSS(`a[href^="/settlement-runs/new"]`)),
		chromedp.Click(chromedp.CSS(`a[href^="/settlement-runs/new"]`)),
		chromedp.WaitVisible(input("period")),
		chromedp.SetValue(chromedp.CSS(`select[name="legal_entity_id"]`), s.f.DE.String()),
		chromedp.SetValue(input("fiscal_year"), "2026"),
		chromedp.SetValue(input("period"), "6"),
		scroll("settle-run-preview"), chromedp.Click(chromedp.CSS("#settle-run-preview")),
		chromedp.WaitVisible(chromedp.CSS("#settle-run-start-button")),
	); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "settle-run-preview-1280")
	if err := chromedp.Do(desk, scroll("settle-run-start-button"), chromedp.Click(chromedp.CSS("#settle-run-start-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=started", "updates on its own")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "settle-run-waiting-1280")
	at, err := chromedp.Run(desk, chromedp.Evaluate[string](`location.pathname`))
	if err != nil {
		t.Fatal(err)
	}
	carryOutSettlement(t, s.f, uuid.MustParse(strings.TrimPrefix(at, "/settlement-runs/")))
	waitFor(t, desk, at, "Orders settled")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "settle-run-completed-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/internal-orders/"+s.fair.String()+"/settlements"),
		chromedp.WaitVisible(chromedp.CSS("#settle-order")),
		scroll("settle-order"), chromedp.Click(chromedp.CSS("#settle-order")),
		chromedp.WaitVisible(input("period")),
		chromedp.SetValue(input("fiscal_year"), "2026"),
		chromedp.SetValue(input("period"), "17"),
		scroll("settle-submit"), chromedp.Click(chromedp.CSS("#settle-submit")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/settle", "Saisissez une période de 1 à 16.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "settle-refused-390")
	if err := chromedp.Do(phone, chromedp.SetValue(input("period"), "6"), scroll("settle-submit"), chromedp.Click(chromedp.CSS("#settle-submit"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=nothing", "Il ne restait rien à imputer")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "settle-nothing-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
