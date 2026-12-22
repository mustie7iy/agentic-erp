package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// orderEntries is the stack of a configured tenant whose sales clerk
// sells for company 2000 (batch 119): customer BP70000001 set up in the
// company on the receivables account 120000, a price of the service
// SERVICE at EUR 90.00 an EA, and a draft order of two hours of it, made
// through the API.
type orderEntries struct {
	stack
	f     fixture.Env
	order string
}

func newOrderEntries(t *testing.T) orderEntries {
	t.Helper()
	receivables := func(doc *config.Config) {
		de := doc.Company("2000")
		de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset,
			CustomerReconciliation: true})
	}
	f := fixture.NewWith(t, nil, receivables, "tenancy.org.read", "partner.supplier.read", "sales.order.read", "sales.order.write", "sales.price.read",
		"sales.price.write", "materials.material.read", "ledger.account.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code,
			created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	f.Must(201, "POST", "/v1/sales-prices", fmt.Sprintf(`{"legal_entity_id": %q, "item_key": "SERVICE", "unit": "EA",
		"unit_price": {"amount": "90.00", "currency": "EUR"}, "valid_from": "2026-01-01"}`, f.DE), "")
	so, _ := f.Must(201, "POST", "/v1/sales-orders", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "currency": "EUR", "items": [
		{"item_key": "SERVICE", "description": "Consulting", "quantity": {"value": "2", "unit": "EA"}, "account_id": %q}]}`,
		f.DE, customer, f.Account(t, "2000", "400000")), "")
	s := orderEntries{f: f, order: so["id"].(string)}
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

const newSalesOrder = "/sales-orders/new"

func (s orderEntries) editPath() string { return "/sales-orders/" + s.order + "/edit" }

// checkOrderEntries checks the new order's form, an order's change, the
// prices and the new price's form, in the languages at a desktop's and a
// phone's width, with every check of TestPagesInTheBrowser and axe at
// zero.
func checkOrderEntries(t *testing.T, s orderEntries, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	ask := url.Values{"asked": {"1"}, "legal_entity_id": {s.f.DE.String()}, "valid_from": {"2026-01-01"}, "item_keys": {"SERVICE"}, "percent": {"10"},
		"reason": {"Yearly price increase"}}
	paths := []string{newSalesOrder + "?legal_entity_id=" + s.f.DE.String(), s.editPath(), "/sales-prices", "/sales-prices/new", "/sales-prices/change",
		"/sales-prices/change?" + ask.Encode(), "/sales-prices/upload"}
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

// TestOrderEntriesInTheBrowser: the order's forms and the prices in
// English and French.
func TestOrderEntriesInTheBrowser(t *testing.T) {
	checkOrderEntries(t, newOrderEntries(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestOrderEntriesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestOrderEntriesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOrderEntries(t, newOrderEntries(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestOrderEntryJobsInTheBrowser: the clerk's job as they do it by
// keyboard, each state checked by axe. At a desktop's width the new
// form opens with its suggestions loaded; they
// type the customer's number, a line of the service without its account
// and save, and are told beside the account, what they typed kept; they
// type the account and save to see the prices, landing on the order's
// change, which shows the price the API took from the records and the
// net value. At a phone's width, in French, they change the draft's
// quantity and are told the same.
func TestOrderEntryJobsInTheBrowser(t *testing.T) {
	s := newOrderEntries(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+newSalesOrder+"?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitReady(chromedp.CSS(`#orderentry-customers option`)),
	); err != nil {
		t.Fatal(err)
	}
	if err := chromedp.Do(desk,
		chromedp.SendKeys(chromedp.CSS("#orderentry-customer"), "BP70000001"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_key"), "SERVICE"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_description"), "Consulting"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_quantity"), "3"),
		chromedp.SendKeys(chromedp.CSS("#line-1-item_unit"), "EA"),
		chromedp.Click(chromedp.CSS("#orderentry-stay")),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, newSalesOrder, "Enter the account")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "orderentry-refused-1280")
	if kept, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#line-1-item_description').value`)); err != nil || kept != "Consulting" {
		t.Errorf("the line after the refusal: got %q (%v), want what was typed", kept, err)
	}
	if err := chromedp.Do(desk, chromedp.SendKeys(chromedp.CSS("#line-1-item_account"), "400000"), chromedp.Click(chromedp.CSS("#orderentry-stay"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/edit?done=saved", "The order was saved.")
	waitForText(t, desk, "/edit?done=saved", "270.00")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "orderentry-saved-1280")

	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.editPath()), chromedp.WaitVisible(chromedp.CSS("#line-1-item_quantity")),
		chromedp.SetValue(chromedp.CSS("#line-1-item_quantity"), "4"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#orderentry-stay').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS("#orderentry-stay")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/edit?done=saved", "La commande a été enregistrée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "orderentry-saved-390")
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused order is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
