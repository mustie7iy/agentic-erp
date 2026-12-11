package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// orderChanges is the stack of a configured tenant whose approver changes
// released purchase orders of company 2000 (batch 118): an order whose
// change, of 100 EA of paper, waits for approval; one with a drafted
// change that lowers its toner to 4 KG, made through the API; and one
// without a change.
type orderChanges struct {
	stack
	waiting, change string // the order whose change waits, and that change
	drafted, draft  string // the order with a draft, and the draft
	plain           string // the order without a change
}

func newOrderChanges(t *testing.T) orderChanges {
	t.Helper()
	f := fixture.New(t, "tenancy.org.read", "procurement.order.read", "procurement.order.create", "ledger.account.read", "ledger.cost_center.read")
	supplier := f.NewSupplier(t, "70001")
	asked, _ := f.Must(200, "GET", "/v1/approval-requests/"+f.OrderChange(t, supplier, "4500000901").String(), "", "")
	parts := strings.Split(asked["object_resource"].(string), "/") // /v1/purchase-orders/{id}/changes/{change_id}
	s := orderChanges{waiting: parts[3], change: parts[5], drafted: f.Order(t, supplier, "4500000902").String(), plain: f.Order(t, supplier, "4500000903").String()}
	account := f.Account(t, "2000", "520000")
	ch, _ := f.Must(201, "POST", "/v1/purchase-orders/"+s.drafted+"/changes", fmt.Sprintf(`{"reason": "Less toner this quarter", "items": [
		{"description": "Paper", "quantity": {"value": "10", "unit": "EA"}, "unit_price": {"amount": "12.00", "currency": "EUR"}, "account_id": %q, "tax_code": "V1"},
		{"description": "Toner", "quantity": {"value": "4", "unit": "KG"}, "unit_price": {"amount": "3.00", "currency": "EUR"}, "account_id": %q}]}`,
		account, account), "")
	s.draft = ch["id"].(string)
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func orderChangesPage(order string) string { return "/purchasing/orders/" + order + "/changes" }

// checkOrderChangePages checks an order's list of changes, a change
// waiting for approval, a draft, the draft's form and the form of a new
// change, in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkOrderChangePages(t *testing.T, s orderChanges, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{orderChangesPage(s.waiting), orderChangesPage(s.waiting) + "/" + s.change, orderChangesPage(s.drafted) + "/" + s.draft,
		orderChangesPage(s.drafted) + "/" + s.draft + "/edit", orderChangesPage(s.plain), orderChangesPage(s.plain) + "/new"}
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

// TestOrderChangesInTheBrowser: the pages of an order's changes in
// English and French.
func TestOrderChangesInTheBrowser(t *testing.T) {
	checkOrderChangePages(t, newOrderChanges(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestOrderChangesInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestOrderChangesInPseudoLocalesInTheBrowser(t *testing.T) {
	checkOrderChangePages(t, newOrderChanges(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestOrderChangeJobsInTheBrowser: the buyer's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they open the
// draft's form, type a quantity of none and are told so on its line, what
// they typed kept; they type 3 and land on the change's page, which says
// it is saved and shows the total the API computed. At a desktop's they
// submit it, and it is applied at once; then they propose a change of
// the order without one from its list, and cancel the draft.
func TestOrderChangeJobsInTheBrowser(t *testing.T) {
	s := newOrderChanges(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	page := orderChangesPage(s.drafted) + "/" + s.draft
	const toner, send = `#poci2-1`, `#pochange-send` // the quantity is the second of an item's fields
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+page+"/edit"),
		chromedp.WaitVisible(chromedp.CSS(toner)),
		chromedp.SetValue(chromedp.CSS(toner), "0"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('`+send+`').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS(send)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, page+"/edit", "Entrez la quantité en chiffres, supérieure à zéro")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "pochange-refused-390")
	if typed, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector('`+toner+`').value`)); err != nil || typed != "0" {
		t.Errorf("the quantity after the refusal: got %q (%v), want what was typed kept", typed, err)
	}
	if err := chromedp.Do(phone,
		chromedp.SetValue(chromedp.CSS(toner), "3"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('`+send+`').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS(send)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, page+"?done=saved", "La modification est enregistrée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "pochange-saved-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+page),
		chromedp.WaitVisible(chromedp.CSS(`#pochange-submit button[type="submit"]`)),
		chromedp.Click(chromedp.CSS(`#pochange-submit button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, page+"?done=submitted", "The change is submitted.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "pochange-applied-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#pochange-submit, #pochange-cancel').length`)); err != nil || forms != 0 {
		t.Errorf("an applied change: got %d decisions offered (%v), want none", forms, err)
	}
	form := orderChangesPage(s.plain) + "/new"
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+orderChangesPage(s.plain)),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+form+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+form+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#pochange-reason")),
		chromedp.SetValue(chromedp.CSS("#pochange-reason"), "Paper is dearer"),
		chromedp.SetValue(chromedp.CSS("#poci1-2"), "12.50"),
		chromedp.Click(chromedp.CSS(send)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The change is drafted.")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS(`#pochange-cancel button[type="submit"]`))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=cancelled", "The change is cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
