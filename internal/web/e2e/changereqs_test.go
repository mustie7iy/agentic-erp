package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// changeReqData is the stack of a configured tenant whose approver
// proposes configuration changes and captures regression suites (batch
// 123), with a draft made through the API on the active version proposing
// nothing yet and an empty suite; the approver also holds the extra
// permissions (the round trips' activation).
type changeReqData struct {
	stack
	draft, suite string
}

func newChangeReqs(t *testing.T, extra ...string) changeReqData {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, append([]string{"tenancy.org.read", "config.change.read", "config.change.propose", "config.version.read",
		"config.regression.manage", "platform.operation.read"}, extra...)...)
	approver := f.Client
	approver.As = f.Approver
	versions, _ := approver.Must(200, "GET", "/v1/config-versions?is_active=true&page_size=1", "", "")
	base := versions["items"].([]any)[0].(map[string]any)["number"]
	draft, _ := approver.Must(201, "POST", "/v1/change-requests",
		fmt.Sprintf(`{"title": "Review the approval limits", "rationale": "Year-end review", "base_version": %v, "proposed": {}}`, base), "")
	suite, _ := approver.Must(201, "POST", "/v1/regression-suites", `{"name": "Before the review", "window_days": 30, "allow_empty": true}`, "")
	return changeReqData{stack: stackFor(t, f.Tenant, f.Approver), draft: draft["id"].(string), suite: suite["id"].(string)}
}

// checkChangeReqs checks the lists, the new and edit forms, a draft's
// page and a suite's with its capture form, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkChangeReqs(t *testing.T, s changeReqData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	draft := "/change-requests/" + s.draft
	paths := []string{"/change-requests", "/change-requests?status=withdrawn", "/change-requests/new", draft, draft + "/edit", "/regression-suites",
		"/regression-suites/new", "/regression-suites/" + s.suite}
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

// TestChangeRequestsInTheBrowser: the change requests' pages in English
// and French.
func TestChangeRequestsInTheBrowser(t *testing.T) {
	checkChangeReqs(t, newChangeReqs(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestChangeRequestsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestChangeRequestsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkChangeReqs(t, newChangeReqs(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestChangeReqJobsInTheBrowser: the administrator's job as they do it,
// each state checked by axe. At a desktop's width they open the draft
// from the list and simulate it, and see the simulation wait; at a
// phone's width, in French, they propose a new change from the active
// configuration and are told on its page that the draft was made.
func TestChangeReqJobsInTheBrowser(t *testing.T) {
	s := newChangeReqs(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	draft := `main table a[href="/change-requests/` + s.draft + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/change-requests"), chromedp.WaitReady(chromedp.CSS(draft)), chromedp.Click(chromedp.CSS(draft)),
		chromedp.WaitVisible(chromedp.CSS("#changereq-simulate-button")), chromedp.Click(chromedp.CSS("#changereq-simulate-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/simulations/", "The simulation is running")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "change-request-simulation-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/change-requests/new"),
		chromedp.WaitVisible(chromedp.CSS("#changereq-title")),
		chromedp.SendKeys(chromedp.CSS("#changereq-title"), "Revoir les limites"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#changereq-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#changereq-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "Le brouillon a été créé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "change-request-created-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
