package e2e

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// savedRepData is the stack of a configured tenant whose approver saves,
// runs, schedules and shares reports (batch 122), all of it made through
// the API: the approver's revenue by company, shared with the tenant's
// requester, and the requester's own shared with the approver. (The
// fixture's API keeps no object storage, so neither is scheduled and no
// run is kept: the stubbed and the stack's tests draw those.)
type savedRepData struct {
	stack
	own, shared string
}

func newSavedReports(t *testing.T) savedRepData {
	t.Helper()
	perms := slices.Concat([]string{"tenancy.org.read", "analytics.report.read", "analytics.report.write", "analytics.query.run", "identity.access.read",
		"partner.supplier.read"},
		fixture.JournalPermissions)
	f := fixture.NewWith(t, nil, nil, perms...)
	report := func(title string) string {
		return fmt.Sprintf(`{"spec": {"title": %q, "question": "What is our revenue by company?", "tables": [{"title": %q, "query_id": "main"}]},
			"queries": {"main": {"measures": ["revenue"], "by": ["company"], "order_by": "revenue", "desc": true, "limit": 10}}}`, title, title)
	}
	approver := f.Client
	approver.As = f.Approver
	own, _ := approver.Must(201, "POST", "/v1/reports", report("Revenue by company"), "")
	d := savedRepData{own: own["id"].(string)}
	approver.Must(201, "POST", "/v1/reports/"+d.own+"/shares", fmt.Sprintf(`{"principal_id": %q}`, f.Tenant.Human.ID), "")
	shared, _ := f.Must(201, "POST", "/v1/reports", report("Revenue of the requester"), "")
	d.shared = shared["id"].(string)
	f.Must(201, "POST", "/v1/reports/"+d.shared+"/shares", fmt.Sprintf(`{"principal_id": %q}`, f.Approver.ID), "")
	d.stack = stackFor(t, f.Tenant, f.Approver)
	return d
}

// checkSavedReports checks the lists, the new report's form from the
// explorer's query, the owner's and a viewer's page of a report, its
// schedule's and share's forms and the runs, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkSavedReports(t *testing.T, s savedRepData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	own := "/saved-reports/" + s.own
	paths := []string{"/saved-reports", "/saved-reports?view=shared", "/saved-reports/new?metric=revenue&dimension=company", own, own + "/schedule",
		own + "/shares/new", "/saved-reports/" + s.shared, "/report-runs", "/report-runs?report_id=" + s.own}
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

// TestSavedReportsInTheBrowser: the saved reports' pages in English and
// French.
func TestSavedReportsInTheBrowser(t *testing.T) {
	checkSavedReports(t, newSavedReports(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSavedReportsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestSavedReportsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSavedReports(t, newSavedReports(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSavedRepJobsInTheBrowser: the controller's job as they do it, each
// state checked by axe. At a desktop's width they open their report from
// the list and run it on current data; at a phone's width, in French,
// they save a new report of the revenue from the explorer's query and
// are told on its page that it was saved.
func TestSavedRepJobsInTheBrowser(t *testing.T) {
	s := newSavedReports(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	report := `main table a[href="/saved-reports/` + s.own + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/saved-reports"), chromedp.WaitReady(chromedp.CSS(report)), chromedp.Click(chromedp.CSS(report)),
		chromedp.WaitVisible(chromedp.CSS("#savedrep-run-button")), chromedp.Click(chromedp.CSS("#savedrep-run-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/saved-reports/"+s.own+"/run", "Nothing of this run is kept")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "saved-reports-run-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/saved-reports/new?metric=revenue&dimension=company"),
		chromedp.WaitVisible(chromedp.CSS("#savedrep-title")),
		chromedp.SendKeys(chromedp.CSS("#savedrep-title"), "Revenus par société"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#savedrep-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#savedrep-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Le rapport a été enregistré.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "saved-reports-created-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
