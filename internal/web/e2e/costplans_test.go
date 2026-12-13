package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// costPlans is the stack of a configured tenant whose approver plans:
// cost centers 1000 and 2000 of company 2000, and the open versions PLAN,
// with a line of cost center 1000, and FC.
type costPlans struct {
	stack
	f        fixture.Env
	plan, fc string
	company  string
}

func newCostPlans(t *testing.T) costPlans {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "ledger.account.read", "controlling.plan.read", "controlling.plan.write",
		"controlling.plan.lock")
	c := f.CostCenters(t, nil)
	expense := f.Account(t, "2000", "610000")
	plan := f.Plan(t, "PLAN", f.DE, 2026, "seed-plan", fixture.PlanLine(c.Admin, false, expense, 1, "100.00", "EUR"),
		fixture.PlanLine(c.Profit, true, expense, 2, "-20.00", "EUR"))
	fc := f.Plan(t, "FC", f.DE, 2026, "seed-fc", fixture.PlanLine(c.Sales, false, expense, 1, "40.00", "EUR"))
	return costPlans{stack: stackFor(t, f.Tenant, f.Approver), f: f, plan: plan.String(), fc: fc.String(), company: f.DE.String()}
}

// checkCostPlanPages checks the versions' list, a version's page, the
// new version's form, the copy's form, the lines' list, the batch form's
// choice of a company and its form, and the file's form, in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkCostPlanPages(t *testing.T, c costPlans, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	paths := []string{"/plan-categories", "/plan-categories/" + c.plan, "/plan-categories/new", "/plan-categories/" + c.plan + "/copy",
		"/plan-lines", "/plan-lines/new", "/plan-lines/new?legal_entity_id=" + c.company + "&plan_category_id=" + c.plan, "/plan-lines/upload"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, c.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestCostPlansInTheBrowser: the plan pages in English and French.
func TestCostPlansInTheBrowser(t *testing.T) {
	checkCostPlanPages(t, newCostPlans(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCostPlansInPseudoLocalesInTheBrowser: the plan pages in both
// pseudo-locales.
func TestCostPlansInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCostPlanPages(t, newCostPlans(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCostPlanJobsInTheBrowser: the controller's jobs as they do them,
// each state checked by axe. At a desktop's width they plan cost center
// 2000 in PLAN, typing a period the year does not have first, are told
// so with what they typed kept, then plan period 2 and land on the
// batch's lines. At a phone's width, in French, they lock PLAN and see
// it locked.
func TestCostPlanJobsInTheBrowser(t *testing.T) {
	c := newCostPlans(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/plan-lines/new?legal_entity_id="+c.company+"&plan_category_id="+c.plan),
		chromedp.WaitVisible(chromedp.CSS("#costplan-batch-form")),
		chromedp.SendKeys(chromedp.CSS("#costplan-line-1-line_cost_center"), "2000"),
		chromedp.SendKeys(chromedp.CSS("#costplan-line-1-line_account"), "610000"),
		chromedp.SendKeys(chromedp.CSS("#costplan-line-1-line_period"), "17"),
		chromedp.SendKeys(chromedp.CSS("#costplan-line-1-line_amount"), "250.00"),
		chromedp.Click(chromedp.CSS("#costplan-batch-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/plan-lines/new", "Type a period from 1 to 16.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SetValue(chromedp.CSS("#costplan-line-1-line_period"), "2"),
		chromedp.Click(chromedp.CSS("#costplan-batch-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=applied", "The batch was applied")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/plan-categories/"+c.plan),
		chromedp.WaitVisible(chromedp.CSS("#costplan-lock-button")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#costplan-lock-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#costplan-lock-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=lock", "La version a été verrouillée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused before the API is asked is answered 422, the
		// browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, c.url+"/plan-lines/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
