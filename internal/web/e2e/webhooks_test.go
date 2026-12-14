package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// hookData is the stack of a tenant whose person manages webhooks
// (batch 123): one subscription made through the API, to a public
// address written as an IP literal (no DNS), pinged once, so its page
// lists a delivery.
type hookData struct {
	stack
	sub, delivery string
}

func newHooks(t *testing.T) hookData {
	t.Helper()
	ten := pgtest.NewTenant(t, "tenancy.org.read", "integration.webhook.read", "integration.webhook.manage")
	c := apitest.Client{T: t, API: apitest.New(t), Tenant: ten, As: ten.Human}
	made, tag := c.Must(201, "POST", "/v1/webhook-subscriptions",
		`{"url":"https://93.184.216.34/erp","description":"Supplier portal","event_types":["ledger.*","com.example.erp.tenancy.org_unit_created.v1"]}`, "")
	d := hookData{sub: made["id"].(string)}
	ping, _ := c.Must(200, "POST", "/v1/webhook-subscriptions/"+d.sub+":ping", "", tag)
	d.delivery = ping["id"].(string)
	d.stack = stackFor(t, ten, ten.Human)
	return d
}

// checkHooks checks the list, the new and edit forms, a subscription's
// page and a delivery's, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkHooks(t *testing.T, s hookData, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	sub := "/webhooks/" + s.sub
	paths := []string{"/webhooks", "/webhooks?status=deleted", "/webhooks/new", sub, sub + "/edit", sub + "/deliveries/" + s.delivery}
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

// TestHooksInTheBrowser: the webhooks' pages in English and French.
func TestHooksInTheBrowser(t *testing.T) {
	checkHooks(t, newHooks(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestHooksInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestHooksInPseudoLocalesInTheBrowser(t *testing.T) {
	checkHooks(t, newHooks(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestHookJobsInTheBrowser: the administrator's jobs as they do them,
// each state checked by axe. At a desktop's width they open the webhook
// from the list and send it a ping, and land on the ping's delivery; at a
// phone's width, in French, they make a webhook for the ledger's events
// and are shown its signing key once (no screenshot of that page: it
// shows the key).
func TestHookJobsInTheBrowser(t *testing.T) {
	s := newHooks(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	link := `main table a[href="/webhooks/` + s.sub + `"]`
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+"/webhooks"), chromedp.WaitReady(chromedp.CSS(link)), chromedp.Click(chromedp.CSS(link)),
		chromedp.WaitVisible(chromedp.CSS("#hook-ping-button")), chromedp.Click(chromedp.CSS("#hook-ping-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=ping", "The ping was queued")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "webhooks-ping-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/webhooks/new"),
		chromedp.WaitVisible(chromedp.CSS("#hook-url")),
		chromedp.SendKeys(chromedp.CSS("#hook-url"), "https://93.184.216.34/grand-livre"),
		chromedp.SendKeys(chromedp.CSS("#hook-description"), "Grand livre"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#hook-ev-ledger').closest('details').open = true`),
		chromedp.Click(chromedp.CSS("#hook-ev-ledger")),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#hook-save').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#hook-save")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/webhooks/new", "Copiez la clé de signature maintenant")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(pc.errors(), dc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
