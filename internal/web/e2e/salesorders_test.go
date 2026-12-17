package e2e

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// salesDesk is the stack of a configured tenant whose sales clerk works
// company 2000's orders to customer C1: a draft, a confirmed order of a
// service with nothing delivered, and one blocked for credit.
type salesDesk struct {
	stack
	f                    fixture.Env
	draft, open, blocked uuid.UUID
}

func newSalesDesk(t *testing.T) salesDesk {
	t.Helper()
	return newSalesDeskWith(t, nil)
}

// newSalesDeskWith is newSalesDesk with more made before the stack is
// built (nil: nothing more).
func newSalesDeskWith(t *testing.T, more func(d *salesDesk)) salesDesk {
	t.Helper()
	f := fixture.NewWith(t, nil, nil, "tenancy.org.read", "sales.order.read", "sales.order.write", "sales.order.confirm", "sales.order.credit_release",
		"sales.delivery.confirm", "sales.billing.read", "sales.billing.write", "credit.limit.read", "credit.limit.write", "sales.quotation.read",
		"partner.supplier.read")
	d := salesDesk{f: f}
	customer := f.Customer(t, "C1", "Contoso")
	d.draft = f.SalesOrder(t, f.DE, customer, "EUR", "2026-11-18", "draft", fixture.SalesItem{Net: 10000, Quantity: "2", Delivered: "0"})
	d.open = f.SalesOrder(t, f.DE, customer, "EUR", "2026-11-19", "confirmed", fixture.SalesItem{Key: "SVC", Net: 20000, Quantity: "4", Delivered: "0"})
	d.blocked = f.SalesOrder(t, f.DE, customer, "EUR", "2026-11-20", "draft", fixture.SalesItem{Net: 30000, Delivered: "0"})
	// The credit check blocks an order over its customer's limit as it is
	// confirmed; the block alone is what the pages read.
	pgtest.Exec(t, `UPDATE sales.sales_order SET status = 'confirmed', credit_block = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, f.Tenant.ID, d.blocked)
	if more != nil {
		more(&d)
	}
	d.stack = stackWith(t, f.Tenant, f.Person(t, "clerk"), nil)
	return d
}

func orderPage(id uuid.UUID) string { return "/sales-orders/" + id.String() }

// checkSalesPages checks the orders, an order blocked for credit with
// the customer's exposure, an order to deliver, its changes and the
// credit block worklist, in the languages at a desktop's and a phone's
// width, with every check of TestPagesInTheBrowser and axe at zero.
func checkSalesPages(t *testing.T, d salesDesk, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, d.stack)
	paths := []string{"/sales-orders", orderPage(d.blocked), orderPage(d.open), orderPage(d.open) + "/changes", "/credit-blocks?legal_entity_id=" + d.f.DE.String()}
	for _, l := range langs {
		for _, width := range []int64{1280, 390} {
			for _, path := range paths {
				t.Run(fmt.Sprintf("%s %d %s", l.lang, width, path), func(t *testing.T) {
					checkPage(t, browserCtx, d.stack, src, l.header, l.lang, l.dir, width, path)
				})
			}
		}
	}
}

// TestSalesOrdersInTheBrowser: the sales orders' pages in English and
// French.
func TestSalesOrdersInTheBrowser(t *testing.T) {
	checkSalesPages(t, newSalesDesk(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestSalesOrdersInPseudoLocalesInTheBrowser: the sales orders' pages in
// both pseudo-locales.
func TestSalesOrdersInPseudoLocalesInTheBrowser(t *testing.T) {
	checkSalesPages(t, newSalesDesk(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestSalesOrderJobsInTheBrowser: the clerk's jobs as they do them, each
// state checked by axe. At a desktop's width they confirm the draft and
// confirm a delivery of the service's order. At a phone's, they release
// the blocked order from the worklist's link and then cancel it with a
// reason.
func TestSalesOrderJobsInTheBrowser(t *testing.T) {
	d := newSalesDesk(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, d.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(d.url+orderPage(d.draft)),
		chromedp.WaitVisible(chromedp.CSS("#order-confirm-button")),
		chromedp.Click(chromedp.CSS("#order-confirm-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=confirmed", "The order is confirmed.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(d.url+orderPage(d.open)),
		chromedp.WaitVisible(chromedp.CSS("#deliver-button")),
		chromedp.SetValue(chromedp.CSS("#deliver-date"), "2026-11-20"),
		chromedp.SendKeys(chromedp.CSS("#deliver-quantity-0"), "3"),
		chromedp.Click(chromedp.CSS("#deliver-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=delivered", "The delivery is confirmed.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(d.url+"/credit-blocks?legal_entity_id="+d.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+orderPage(d.blocked)+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+orderPage(d.blocked)+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#order-release-credit-button")),
		chromedp.Click(chromedp.CSS("#order-release-credit-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=released", "The credit block is released")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Click(chromedp.CSS("details:has(#order-cancel-button) > summary")),
		chromedp.SendKeys(chromedp.CSS("#order-cancel-text"), "The customer withdrew the order."),
		chromedp.Click(chromedp.CSS("#order-cancel-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=cancelled", "The order is cancelled.")
	audit(t, phone, src, "en", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
