package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// agentAdmin is the stack of a configured tenant whose approver reads the
// agents' sessions and manages the AI policy: the tenant's agent has
// worked in a session, called a tool and recommended releasing a supplier
// invoice's hold.
type agentAdmin struct {
	stack
	session, rec string
}

func newAgentAdmin(t *testing.T) agentAdmin {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "agents.session.read", "agents.session.record", "agents.ai_policy.read",
		"agents.ai_policy.manage")
	agent := f.As(f.Tenant.Agent)
	// The platform's default routes name claude-opus-5-5, which a policy
	// may keep only while it has a price: platform reference data, as the
	// agents' own tests record it.
	pgtest.Exec(t, `INSERT INTO ref.model_price (model, effective_from, currency, input, output, cache_write, cache_read, recorded_by)
		VALUES ('claude-opus-5-5', '2026-01-01', 'USD', 400000000, 2000000000, 500000000, 20000000, 'test') ON CONFLICT DO NOTHING`)
	v, _ := agent.Must(201, "POST", "/v1/agent-sessions", `{"purpose": "Review the AP exceptions", "model": "erp-default"}`, "")
	session := apitest.String(t, v, "id")
	agent.Must(201, "POST", "/v1/agent-sessions/"+session+"/tool-calls", `{"tool": "getSupplierInvoice", "input": {"id": "i1"},
		"result_summary": "200 OK"}`, "")
	r, _ := agent.Must(201, "POST", "/v1/recommendations", fmt.Sprintf(`{"session_id": %q, "object_type": "supplier_invoice", "object_id": %q,
		"kind": "release_hold", "content": "Release the hold: the price list says so."}`, session, uuid.NewString()), "")
	return agentAdmin{stack: stackFor(t, f.Tenant, f.Approver), session: session, rec: apitest.String(t, r, "id")}
}

// checkAgentAdminPages checks the sessions' list, a session's page, the
// recommendations' list, a recommendation's page, the AI policy's page
// and its form, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkAgentAdminPages(t *testing.T, c agentAdmin, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	paths := []string{"/agent-sessions", "/agent-sessions/" + c.session, "/recommendations", "/recommendations/" + c.rec, "/ai-policy",
		"/ai-policy/edit"}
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

// TestAgentAdminInTheBrowser: the agent and AI policy pages in English
// and French.
func TestAgentAdminInTheBrowser(t *testing.T) {
	checkAgentAdminPages(t, newAgentAdmin(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestAgentAdminInPseudoLocalesInTheBrowser: the agent and AI policy pages
// in both pseudo-locales.
func TestAgentAdminInPseudoLocalesInTheBrowser(t *testing.T) {
	checkAgentAdminPages(t, newAgentAdmin(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestAgentAdminJobsInTheBrowser: the tenant administrator's jobs as they
// do them, each state checked by axe. At a desktop's width they withhold
// documents from models and set a cap of 500.00 USD, and the policy says
// so. At a phone's width, in French, they let documents through again: the
// form asks them to confirm the wider policy, they do, and it is changed.
func TestAgentAdminJobsInTheBrowser(t *testing.T) {
	c := newAgentAdmin(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/ai-policy"),
		chromedp.WaitVisible(chromedp.CSS("#agentadmin-edit")),
		chromedp.Click(chromedp.CSS("#agentadmin-edit")),
		chromedp.WaitVisible(chromedp.CSS("#agentadmin-form")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-documents').click()`),
		chromedp.SendKeys(chromedp.CSS("#agentadmin-cap"), "500.00"),
		chromedp.Click(chromedp.CSS("#agentadmin-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "done=changed", "The AI policy was changed.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/ai-policy/edit"),
		chromedp.WaitVisible(chromedp.CSS("#agentadmin-form")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-documents').click()`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#agentadmin-save")),
		chromedp.WaitVisible(chromedp.CSS("#agentadmin-confirm")),
	); err != nil {
		t.Fatal(err)
	}
	audit(t, phone, src, "fr-CA", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-confirm').click()`),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#agentadmin-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#agentadmin-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=changed", "La politique d'IA a été modifiée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form held for its confirmation is answered 422, the
		// browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, c.url+"/ai-policy/edit") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
