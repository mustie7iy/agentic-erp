package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// suppliers is the stack of a configured tenant whose approver reads,
// requests and changes suppliers: the fixture's supplier with a bank
// account, and its vendor, blocked when blocked.
type suppliers struct {
	stack
	f fixture.Env
}

func newSuppliers(t *testing.T, blocked bool) suppliers {
	t.Helper()
	f := fixture.NewWith(t, nil, func(*config.Config) {}, "tenancy.org.read", "partner.supplier.read", "partner.supplier.create", "partner.supplier.change",
		"ledger.account.read")
	f.BankAccount(t, f.Supplier, "DE89370400440532013000", "Supplier GmbH")
	if blocked {
		vendor := "/v1/business-partners/" + f.Vendor.String()
		_, tag := f.Must(200, "GET", vendor, "", "")
		f.Must(200, "POST", vendor+":block", `{"reason": "Fraud alert"}`, tag)
	}
	return suppliers{stack: stackFor(t, f.Tenant, f.Approver), f: f}
}

func supplierPage(s suppliers, vendor bool) string {
	if vendor {
		return "/suppliers/" + s.f.Vendor.String()
	}
	return "/suppliers/" + s.f.Supplier.String()
}

// checkSupplierPages checks the suppliers' list, the blocked ones, a
// search finding none, the new supplier's form, a supplier with its bank
// account and a blocked one with its change, in the languages at a
// desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkSupplierPages(t *testing.T, s suppliers, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/suppliers", "/suppliers?status=blocked", "/suppliers?name_prefix=Nobody", "/suppliers/new", supplierPage(s, false),
		supplierPage(s, true)}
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

// TestSuppliersInTheBrowser: the supplier pages in English and French.
func TestSuppliersInTheBrowser(t *testing.T) {
	checkSupplierPages(t, newSuppliers(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSuppliersInPseudoLocalesInTheBrowser: the supplier pages in both
// pseudo-locales.
func TestSuppliersInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSupplierPages(t, newSuppliers(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSupplierJobsInTheBrowser: the jobs as a person does them, each
// state checked by axe. At a phone's width they send the new supplier's
// form with a reconciliation account the chart does not hold, which comes
// back with its error, then with the right one and a bank account, and reach the supplier waiting for
// approval. At a desktop's they block the vendor with a reason and ask
// for its unblocking, which waits for approval.
func TestSupplierJobsInTheBrowser(t *testing.T) {
	s := newSuppliers(t, false)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	set := func(name, value string) chromedp.Action[chromedp.Void] {
		return chromedp.SetValue(chromedp.CSS(fmt.Sprintf(`#supplier-form [name=%q]`, name)), value)
	}
	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/suppliers/new"),
		chromedp.WaitVisible(chromedp.CSS("#supplier-form")),
		set("name", "Tyrell"),
		set("legal_entity_id", s.f.DE.String()),
		set("reconciliation_account", "999999"),
		set("payment_term_code", "NT30"),
		set("country_code", "DE"),
		set("reason", "Onboarding"),
		chromedp.Click(chromedp.CSS(`#supplier-form button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/suppliers/new", "Check these fields")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		set("reconciliation_account", "211000"),
		set("bank_account_scheme", "iban"),
		set("bank_account_number", "DE89 3704 0044 0532 0130 00"),
		set("bank_country_code", "DE"),
		set("bank_holder_name", "Tyrell"),
		set("bank_valid_from", "2099-01-01"),
		chromedp.Click(chromedp.CSS(`#supplier-form button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "The supplier was requested.")
	audit(t, phone, src, "en", "ltr", 390)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+supplierPage(s, true)),
		chromedp.Click(chromedp.CSS("details:has(#supplier-block-button) > summary")),
		chromedp.WaitVisible(chromedp.CSS("#supplier-block-text")),
		chromedp.SendKeys(chromedp.CSS("#supplier-block-text"), "Fraud alert"),
		chromedp.Click(chromedp.CSS("#supplier-block-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=block", "The supplier is blocked.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Click(chromedp.CSS("details:has(#supplier-unblock-button) > summary")),
		chromedp.SendKeys(chromedp.CSS("#supplier-unblock-text"), "Cleared by the bank"),
		chromedp.Click(chromedp.CSS("#supplier-unblock-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=unblock", "The unblocking was requested.")
	audit(t, desk, src, "en", "ltr", 1280)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The form refused on its field is answered 422, the browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, s.url+"/suppliers/new") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
