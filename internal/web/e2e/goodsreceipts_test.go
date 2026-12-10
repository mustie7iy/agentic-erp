package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// receipts is the stack of a configured tenant whose approver receives
// goods in company 2000 (batch 118): the supplier's released order
// 4500000077 of 10 EA of paper and 5 KG of toner, with 4 EA of its paper
// received already as 5000000077.
type receipts struct {
	stack
	order, received uuid.UUID
}

func newReceipts(t *testing.T) receipts {
	t.Helper()
	f := fixture.New(t, append([]string{"tenancy.org.read", "partner.supplier.read", "procurement.receipt.post"}, fixture.InvoicePermissions...)...)
	s := receipts{order: f.Order(t, f.Supplier, "4500000077")}
	f.Receive(t, s.order, 1, "4", "5000000077")
	page, _ := f.Must(200, "GET", "/v1/goods-receipts?purchase_order_id="+s.order.String(), "", "")
	s.received = uuid.MustParse(page["items"].([]any)[0].(map[string]any)["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// receive is the receipt's form for the order, giveBack the return's.
func (s receipts) receive() string  { return "/purchasing/receipts/new?order=" + s.order.String() }
func (s receipts) giveBack() string { return "/purchasing/receipts/return?order=" + s.order.String() }

// checkReceiptPages checks the goods receipts' list, a movement and both
// forms in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkReceiptPages(t *testing.T, s receipts, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/purchasing/receipts?order=" + s.order.String(), "/purchasing/receipts/" + s.received.String(), s.receive(), s.giveBack()}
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

// TestGoodsReceiptsInTheBrowser: the goods receipts' pages in English
// and French.
func TestGoodsReceiptsInTheBrowser(t *testing.T) {
	checkReceiptPages(t, newReceipts(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestGoodsReceiptsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestGoodsReceiptsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkReceiptPages(t, newReceipts(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestGoodsReceiptJobsInTheBrowser: the receiver's jobs as they do them,
// each state checked by axe. At a phone's width, in French, they open
// the receipt's form for the order, which offers the six still open,
// type a hundred and are told it is beyond the tolerance, the quantity
// kept; they type six, and one and a half of the toner in French signs,
// and land on the movement's page, which says so. At a desktop's
// they return two with a reason, land on the return's page and reverse
// it, landing on the reversal's.
func TestGoodsReceiptJobsInTheBrowser(t *testing.T) {
	s := newReceipts(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	submit := func(action string) string {
		return `form[method="post"][action^="` + action + `"] button[type="submit"]`
	}
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.receive()), chromedp.WaitVisible(chromedp.CSS("#gr-quantity-1"))); err != nil {
		t.Fatal(err)
	}
	if offered, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector("#gr-quantity-1").value`)); err != nil || offered != "6" {
		t.Errorf("the quantity offered: got %q (%v), want the order's open quantity", offered, err)
	}
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#gr-posting"), "2026-03-20"), chromedp.SetValue(chromedp.CSS("#gr-doc-date"), "2026-03-20"),
		chromedp.SetValue(chromedp.CSS("#gr-quantity-1"), "100"), chromedp.Click(chromedp.CSS(submit("/purchasing/receipts/new")))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, s.receive(), "tolérance de surlivraison")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "goods-receipt-refused-390")
	if kept, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector("#gr-quantity-1").value`)); err != nil || kept != "100" {
		t.Errorf("the quantity after the refusal: got %q (%v), want it kept", kept, err)
	}
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#gr-quantity-1"), "6"), chromedp.SetValue(chromedp.CSS("#gr-quantity-2"), "1,5"),
		chromedp.Click(chromedp.CSS(submit("/purchasing/receipts/new")))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=posted", "La réception de marchandises est comptabilisée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "goods-receipt-posted-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk, chromedp.Navigate(s.url+s.giveBack()), chromedp.WaitVisible(chromedp.CSS("#gr-reason")),
		chromedp.SetValue(chromedp.CSS("#gr-posting"), "2026-03-21"), chromedp.SetValue(chromedp.CSS("#gr-doc-date"), "2026-03-21"),
		chromedp.SetValue(chromedp.CSS("#gr-quantity-1"), "2"), chromedp.SetValue(chromedp.CSS("#gr-reason"), "Damaged in transit"),
		chromedp.Click(chromedp.CSS(submit("/purchasing/receipts/return")))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=returned", "The return to the supplier is posted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "goods-return-posted-1280")
	if err := chromedp.Do(desk, chromedp.WaitVisible(chromedp.CSS("#gr-reverse")), chromedp.Click(chromedp.CSS(`#gr-reverse button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=reversed", "The movement is reversed: this is its reversal.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "goods-return-reversed-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#gr-reverse').length`)); err != nil || forms != 0 {
		t.Errorf("a reversal: got %d reversals offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 409") { // the refused receipt is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
