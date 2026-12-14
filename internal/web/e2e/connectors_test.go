package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/secrets/vaulttest"
)

// connectors is the stack of a configured tenant whose approver may
// manage connectors, holding an SAP OData connector, and the reference
// a tenant may name for its credentials.
type connectors struct {
	stack
	sap, ref string
}

func newConnectors(t *testing.T) connectors {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "integration.connector.read", "integration.connector.manage")
	ref := vaulttest.TenantRef(f.Tenant.ID, "sap")
	c, _ := f.Must(201, "POST", "/v1/connectors", `{"kind": "sap_odata", "name": "S4", "settings": {"base_url": "https://s4.example.com",
		"client": "100", "page_size": 500}, "secret_ref": "`+ref+`"}`, "")
	return connectors{stack: stackFor(t, f.Tenant, f.Approver), sap: c["id"].(string), ref: ref}
}

// checkConnPages checks the connectors' list, the new connector's choice
// of kind and a kind's form, a connector's page and form, and the
// messages' tabs, in the languages at a desktop's and a phone's width,
// with every check of TestPagesInTheBrowser and axe at zero.
func checkConnPages(t *testing.T, c connectors, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, c.stack)
	page := "/connectors/" + c.sap
	paths := []string{"/connectors", "/connectors/new", "/connectors/new?kind=einvoice_provider", "/connectors/new?kind=email", page, page + "/edit",
		"/integration-messages", "/integration-messages?kind=gts"}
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

// TestConnPagesInTheBrowser: the connector pages in English and French.
func TestConnPagesInTheBrowser(t *testing.T) {
	checkConnPages(t, newConnectors(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestConnPagesInPseudoLocalesInTheBrowser: the connector pages in both
// pseudo-locales.
func TestConnPagesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkConnPages(t, newConnectors(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestConnJobsInTheBrowser: the administrator's jobs as they do them,
// each state checked by axe. At a desktop's width they choose the kind
// of a new connector, a bank's SFTP server, fill in its server, account,
// key and directory and the vault reference of its private key, and
// land on its page, which says it is created. At a phone's width, in
// French, they disable the SAP connector for a reason and land on its
// page, which says so.
func TestConnJobsInTheBrowser(t *testing.T) {
	c := newConnectors(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, c.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(c.url+"/connectors/new"),
		chromedp.WaitVisible(chromedp.CSS("#conn-kind-form")),
		chromedp.SetValue(chromedp.CSS("#conn-new-kind"), "bank_sftp"),
		chromedp.Click(chromedp.CSS("#conn-kind-submit")),
		chromedp.WaitVisible(chromedp.CSS("#conn-form")),
		chromedp.SendKeys(chromedp.CSS("#conn-name"), "House bank"),
		chromedp.SendKeys(chromedp.CSS("#conn-vault-ref"), c.ref),
		chromedp.SendKeys(chromedp.CSS("#conn-set-host"), "sftp.bank.example.com"),
		chromedp.SendKeys(chromedp.CSS("#conn-set-user"), "acme"),
		chromedp.SendKeys(chromedp.CSS("#conn-set-host_key"), "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl"),
		chromedp.SendKeys(chromedp.CSS("#conn-set-directory"), "/outgoing"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#conn-submit').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#conn-submit")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The connector is created and active.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(c.url+"/connectors/"+c.sap),
		chromedp.WaitVisible(chromedp.CSS("details:has(#conn-disable-button) > summary")),
		chromedp.Click(chromedp.CSS("details:has(#conn-disable-button) > summary")),
		chromedp.SendKeys(chromedp.CSS("#conn-disable-reason"), "Changement de fournisseur"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#conn-disable-button').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#conn-disable-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=disabled", "Le connecteur est désactivé.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
