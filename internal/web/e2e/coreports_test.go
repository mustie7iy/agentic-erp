package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// coReports is the stack of a configured tenant whose approver reads
// company 2000's management reports: cost center 1000 planned at
// 1,000.00 in PLAN and 1,200.00 in FORECAST on account 520000 in March
// 2026, and 300.00 posted on it on 10 March.
type coReports struct {
	stack
	f              fixture.Env
	plan, forecast uuid.UUID
}

func newCoReports(t *testing.T) coReports {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "ledger.entry.read", "ledger.entry.post", "ledger.account.read",
		"controlling.margin.read", "controlling.profitability.read", "sales.billing.read", "partner.supplier.read")
	c := f.CostCenters(t, nil)
	office := f.Account(t, "2000", "520000")
	s := coReports{f: f}
	s.plan = f.Plan(t, "PLAN", f.DE, 2026, "B1", fixture.PlanLine(c.Admin, false, office, 3, "1000.00", "EUR"))
	s.forecast = f.Plan(t, "FORECAST", f.DE, 2026, "B1", fixture.PlanLine(c.Admin, false, office, 3, "1200.00", "EUR"))
	f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-10", "posting_date": "2026-03-10",
		"currency": "EUR", "lines": [{"account_id": %q, "cost_center_id": %q, "amount": {"amount": "300.00", "currency": "EUR"}},
		{"account_id": %q, "amount": {"amount": "-300.00", "currency": "EUR"}}]}`, f.DE, office, c.Admin, f.Account(t, "2000", "100000")), "")
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// query names company 2000's year 2026.
func (s coReports) query() string { return "?legal_entity_id=" + s.f.DE.String() + "&fiscal_year=2026" }

// checkCoReportPages checks every management report with its chart and
// its filters, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkCoReportPages(t *testing.T, s coReports, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	versions := "&plan_category_id=" + s.plan.String() + "&compare_plan_category_id=" + s.forecast.String()
	paths := []string{"/plan-actual" + s.query() + "&plan_category_id=" + s.plan.String(), "/plan-actual/profit-centers" + s.query(),
		"/plan-comparison" + s.query() + versions, "/plan-comparison/accounts" + s.query() + versions, "/center-balances" + s.query(),
		"/center-balances/profit-centers" + s.query(), "/margin-report" + s.query(), "/profitability" + s.query(),
		"/segment-margin" + s.query(), "/margin-levels" + s.query(), "/margin-report/segments" + s.query(), "/margin-report/nodes" + s.query()}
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

// TestCoReportInTheBrowser: the management reports in English and French.
func TestCoReportInTheBrowser(t *testing.T) {
	checkCoReportPages(t, newCoReports(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestCoReportInPseudoLocalesInTheBrowser: the management reports in both
// pseudo-locales.
func TestCoReportInPseudoLocalesInTheBrowser(t *testing.T) {
	checkCoReportPages(t, newCoReports(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestCoReportJobsInTheBrowser: the controller's job as they do it, each
// state checked by axe, at a phone's and a desktop's width: plan against
// actual of 2026 by cost center, its center's view by profit center by
// the tab, the comparison of the two versions from the navigation, and
// the center's balances.
func TestCoReportJobsInTheBrowser(t *testing.T) {
	s := newCoReports(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	for _, width := range []int64{390, 1280} {
		ctx, errs := tab(t, browserCtx, "", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/plan-actual"+s.query()+"&plan_category_id="+s.plan.String())); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/plan-actual?", "Variance by center and account in EUR")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`a[href^="/plan-actual/profit-centers?"]`))); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/plan-actual/profit-centers?", "By profit center")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/plan-comparison"+s.query()+"&plan_category_id="+s.plan.String()+
			"&compare_plan_category_id="+s.forecast.String())); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/plan-comparison?", "Totals by account")
		audit(t, ctx, src, "en", "ltr", width)
		if err := chromedp.Do(ctx, chromedp.Navigate(s.url+"/center-balances"+s.query())); err != nil {
			t.Fatal(err)
		}
		waitForText(t, ctx, "/center-balances?", "300.00")
		audit(t, ctx, src, "en", "ltr", width)
		for _, e := range errs.errors() {
			t.Errorf("browser at %d: %s", width, e)
		}
	}
}
