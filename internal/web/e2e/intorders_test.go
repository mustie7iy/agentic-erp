package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// intOrders is the stack of a tenant whose controller keeps internal
// orders in company 2000 (batch 121): IO-1, released under cost center
// 1000 with a budget of 5,000.00 EUR (2,000.00 of it in 2026) and cost
// center 2000 its receiver; IO-2, created and not released yet.
type intOrders struct {
	stack
	released, created string
}

func newIntOrders(t *testing.T) intOrders {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "ledger.entry.read", "controlling.order.read", "controlling.order.write",
		"controlling.order.release", "controlling.order.settle", "controlling.order.budget")
	c := f.CostCenters(t, nil)
	io1, io2 := f.InternalOrder(t, "IO-1", c.Admin, "released"), f.InternalOrder(t, "IO-2", c.Admin, "created")
	order := "/v1/internal-orders/" + io1.String()
	_, tag := f.Must(200, "GET", order+"/budget", "", "")
	f.Must(200, "PATCH", order+"/budget", `{"budget":{"amount":"5000.00","currency":"EUR"},"availability_control":{"warn_percent":90,"refuse_percent":100},
		"annual_budgets":[{"fiscal_year":2026,"budget":{"amount":"2000.00","currency":"EUR"}}]}`, tag)
	_, tag = f.Must(200, "GET", order+"/settlement-rule", "", "")
	f.Must(200, "PATCH", order+"/settlement-rule", fmt.Sprintf(`{"receiver_cost_center_id":%q}`, c.Sales), tag)
	return intOrders{stack: stackFor(t, f.Tenant, f.Tenant.Human), released: "/internal-orders/" + io1.String(),
		created: "/internal-orders/" + io2.String()}
}

// checkIntOrderPages checks the internal orders' list, the new order's
// form, both orders' pages and the released order's four forms in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkIntOrderPages(t *testing.T, s intOrders, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/internal-orders", "/internal-orders/new", s.released, s.created, s.released + "/budget", s.released + "/budget-change",
		s.released + "/budget-transfer", s.released + "/settlement-rule"}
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

// TestIntOrdersInTheBrowser: the internal orders' pages in English and
// French.
func TestIntOrdersInTheBrowser(t *testing.T) {
	checkIntOrderPages(t, newIntOrders(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestIntOrdersInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestIntOrdersInPseudoLocalesInTheBrowser(t *testing.T) {
	checkIntOrderPages(t, newIntOrders(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestIntOrderJobsInTheBrowser: the controller's jobs as they do them,
// each state checked by axe. At a phone's width, in French, they open
// the released orders, go to IO-1 and supplement its budget, landing on
// its page that says so; at a desktop's they release IO-2 and then
// close it, the page saying each, with no action offered once closed.
func TestIntOrderJobsInTheBrowser(t *testing.T) {
	s := newIntOrders(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	link := fmt.Sprintf(`a[href=%q]`, s.released)
	change := fmt.Sprintf(`a[href=%q]`, s.released+"/budget-change")
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/internal-orders"), chromedp.WaitVisible(chromedp.CSS(link)), chromedp.Click(chromedp.CSS(link)),
		chromedp.WaitVisible(chromedp.CSS(change)), chromedp.Click(chromedp.CSS(change)), chromedp.WaitVisible(chromedp.CSS("#intorder-amount")),
		chromedp.SetValue(chromedp.CSS("#intorder-kind"), "supplement"), chromedp.SetValue(chromedp.CSS("#intorder-amount"), "250,50"),
		chromedp.Click(chromedp.CSS(`#intorder-form button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=changed", "Le budget est modifié.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "intorder-changed-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+s.created), chromedp.WaitVisible(chromedp.CSS(`#intorder-release button[type="submit"]`)),
		chromedp.Click(chromedp.CSS(`#intorder-release button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=released", "The order is released")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.WaitVisible(chromedp.CSS("details:has(#intorder-close-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#intorder-close-button) > summary")), chromedp.Click(chromedp.CSS("#intorder-close-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=closed", "The order is closed.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "intorder-closed-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#intorder-release, #intorder-close-button').length`)); err != nil ||
		forms != 0 {
		t.Errorf("a closed order: got %d actions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
