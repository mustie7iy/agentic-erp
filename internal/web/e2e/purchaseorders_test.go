package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// orders is the stack of a configured tenant whose company 2000 books
// receipts through GR/IR and whose approver reads, creates and releases
// purchase orders: one released with 4 of its 10 EA received and a parked
// invoice of them, a draft below the first release tier and one above it.
type orders struct {
	stack
	received, small, large string
}

func newOrders(t *testing.T) orders {
	t.Helper()
	f := fixture.NewWith(t, nil, fixture.GRIRAccounts, append([]string{"tenancy.org.read", "partner.supplier.read", "procurement.order.create",
		"procurement.order.release", "procurement.receipt.post"}, fixture.InvoicePermissions...)...)
	draft := func(quantity string) string {
		o, _ := f.Must(201, "POST", "/v1/purchase-orders", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "currency": "EUR",
			"order_date": "2026-03-01", "items": [{"description": "Paper", "quantity": {"value": %q, "unit": "EA"},
			"unit_price": {"amount": "12.00", "currency": "EUR"}, "account_id": %q, "tax_code": "V1"}]}`, f.DE, f.Supplier, quantity,
			f.Account(t, "2000", "520000")), "")
		return o["id"].(string)
	}
	o := orders{received: draft("10")}
	_, tag := f.Must(200, "GET", "/v1/purchase-orders/"+o.received, "", "")
	f.Must(200, "POST", "/v1/purchase-orders/"+o.received+":release", "", tag)
	f.Must(201, "POST", "/v1/goods-receipts", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-05", "posting_date": "2026-03-05",
		"items": [{"purchase_order_id": %q, "po_item_no": 1, "quantity": {"value": "4", "unit": "EA"}}]}`, f.DE, o.received), "")
	f.Must(201, "POST", "/v1/supplier-invoices", fmt.Sprintf(`{"legal_entity_id": %q, "supplier_id": %q, "supplier_reference": "INV-7",
		"invoice_date": "2026-03-10", "gross_amount": {"amount": "57.12", "currency": "EUR"}, "tax_amount": {"amount": "9.12", "currency": "EUR"},
		"items": [{"purchase_order_id": %q, "po_item_no": 1, "quantity": {"value": "4", "unit": "EA"}, "amount": {"amount": "48.00", "currency": "EUR"}}]}`,
		f.DE, f.Supplier, o.received), "")
	o.small, o.large = draft("10"), draft("200")
	o.stack = stackFor(t, f.Tenant, f.Approver)
	return o
}

const ordersPath = "/purchasing/orders"

// checkOrderPages checks the orders' list, the released ones, a search
// finding none, a filter that is no date, a released order with its
// receipt, a draft with its decisions, and the match, in the languages at
// a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkOrderPages(t *testing.T, s orders, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{ordersPath, ordersPath + "?status=released", ordersPath + "?document_number=NOBODY", ordersPath + "/" + s.received,
		ordersPath + "/" + s.small, ordersPath + "/" + s.received + "/match"}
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

// TestPurchaseOrdersInTheBrowser: the order pages in English and French.
func TestPurchaseOrdersInTheBrowser(t *testing.T) {
	checkOrderPages(t, newOrders(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestPurchaseOrdersInPseudoLocalesInTheBrowser: the order pages in both
// pseudo-locales.
func TestPurchaseOrdersInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOrderPages(t, newOrders(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestPurchaseOrderJobsInTheBrowser: the jobs as a buyer does them, each
// state checked by axe. At a phone's width they release a draft, try to
// close it without ticking its box, which comes back saying so, then
// tick it and close the order. At a desktop's they release a draft above
// the first tier, which waits for its approval, and cancel it.
func TestPurchaseOrderJobsInTheBrowser(t *testing.T) {
	s := newOrders(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	small, large := ordersPath+"/"+s.small, ordersPath+"/"+s.large
	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+small),
		chromedp.WaitVisible(chromedp.CSS("#po-release-button")),
		chromedp.Click(chromedp.CSS("#po-release-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=release", "The order is released.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Click(chromedp.CSS("#po-close-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, small+"/close", "Tick the box to confirm.")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone,
		chromedp.Click(chromedp.CSS("#po-close-confirm")),
		chromedp.Click(chromedp.CSS("#po-close-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=close", "The order is closed.")
	audit(t, phone, src, "en", "ltr", 390)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+large),
		chromedp.WaitVisible(chromedp.CSS("#po-release-button")),
		chromedp.Click(chromedp.CSS("#po-release-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=pending", "The order waits for the approval of its release.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Click(chromedp.CSS("#po-cancel-confirm")),
		chromedp.Click(chromedp.CSS("#po-cancel-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=cancel", "The order is cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)
	for _, e := range append(dc.errors(), pc.errors()...) {
		// The closing refused for its box is answered 422, the browser's to log.
		if strings.Contains(e, "status of 422") && strings.HasSuffix(e, s.url+small+"/close") {
			continue
		}
		t.Errorf("browser: %s", e)
	}
}
