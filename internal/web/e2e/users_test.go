package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// users is the stack of a configured tenant whose approver may manage
// access, with an agent made through the API (never the signed-in
// person, whose own access the tests leave as it is) granted company
// 2000 open-ended.
type users struct {
	stack
	agent, access, company string
}

func newUsers(t *testing.T) users {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "identity.access.read", "identity.access.manage", "tenancy.org.read")
	agent, _ := f.Must(201, "POST", "/v1/principals", `{"kind": "agent", "display_name": "Clerk bot", "agent_profile": {"autonomy_level": 0,
		"model": "erp-default", "description": "Matches invoices"}}`, "")
	id := agent["id"].(string)
	access, _ := f.Must(201, "POST", "/v1/company-access", fmt.Sprintf(`{"principal_id": %q, "legal_entity_id": %q}`, id, f.DE), "")
	return users{stack: stackFor(t, f.Tenant, f.Approver), agent: id, access: access["id"].(string), company: f.DE.String()}
}

// checkUserPages checks the users' list, the agents' tab, the agent's
// page, the forms of a new user, a change, a role's and a company's
// grant and a company access's end, in the languages at a desktop's and
// a phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkUserPages(t *testing.T, u users, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, u.stack)
	agent := "/users/" + u.agent
	paths := []string{"/users", "/users?kind=agent&status=all", agent, "/users/new", agent + "/edit", agent + "/roles/new",
		agent + "/companies/new", "/company-access/" + u.access + "/end"}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, u.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestUserPagesInTheBrowser: the users' pages in English and French.
func TestUserPagesInTheBrowser(t *testing.T) {
	checkUserPages(t, newUsers(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestUserPagesInPseudoLocalesInTheBrowser: the users' pages in both
// pseudo-locales.
func TestUserPagesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkUserPages(t, newUsers(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestUserJobsInTheBrowser: the tenant administrator's jobs as they do
// them, each state checked by axe. At a desktop's width they end the
// agent's company access, granted today, from tomorrow and land on its
// page, which says so.
// At a phone's width, in French, they block the agent with a reason in
// its danger form.
func TestUserJobsInTheBrowser(t *testing.T) {
	u := newUsers(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, u.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(u.url+"/company-access/"+u.access+"/end"),
		chromedp.WaitVisible(chromedp.CSS("#user-end-form")),
		chromedp.SetValue(chromedp.CSS("#user-end-until"), time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)),
		chromedp.Click(chromedp.CSS("#user-end-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=company_ended", "The company access's end was set.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(u.url+"/users/"+u.agent),
		chromedp.WaitVisible(chromedp.CSS("details:has(#user-block-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#user-block-button) > summary")),
		chromedp.SendKeys(chromedp.CSS("#user-reason"), "Remplacé par un autre agent"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#user-block-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#user-block-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=blocked", "L'utilisateur a été bloqué.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		if strings.TrimSpace(e) != "" {
			t.Errorf("browser: %s", e)
		}
	}
}
