package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// requisitions is the stack of a configured tenant whose approver raises
// requisitions in company 2000, all of it made through the API: another
// person's requisition of ten laptops waiting for approval, and the
// approver's own draft of two monitors at EUR 150.00.
type requisitions struct {
	stack
	f              fixture.Env
	pending, draft uuid.UUID
}

func newRequisitions(t *testing.T) requisitions {
	t.Helper()
	f := fixture.New(t, "tenancy.org.read", "procurement.requisition.read", "procurement.requisition.create", "partner.supplier.read",
		"ledger.account.read", "ledger.cost_center.read", "procurement.order.create")
	s := requisitions{f: f}
	f.Requisition(t)
	open, _ := f.Must(200, "GET", "/v1/requisitions", "", "")
	s.pending = uuid.MustParse(open["items"].([]any)[0].(map[string]any)["id"].(string))
	req, _ := f.As(f.Approver).Must(201, "POST", "/v1/requisitions", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "supplier_id": %q,
		"needed_by": "2026-12-01", "items": [{"description": "Monitor", "quantity": {"value": "2", "unit": "EA"},
		"unit_price": {"amount": "150.00", "currency": "EUR"}, "account_id": %q}]}`, f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
	s.draft = uuid.MustParse(req["id"].(string))
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func requisitionPage(id uuid.UUID) string { return "/purchasing/requisitions/" + id.String() }

// newPath is the new requisition's form in company 2000.
func (s requisitions) newPath() string {
	return "/purchasing/requisitions/new?legal_entity_id=" + s.f.DE.String()
}

// checkRequisitionPages checks the requisitions' list, another person's
// requisition waiting for approval, the person's own draft, its change's
// form and the new requisition's form, in the languages at a desktop's
// and a phone's width, with every check of TestPagesInTheBrowser and axe
// at zero.
func checkRequisitionPages(t *testing.T, s requisitions, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/purchasing/requisitions", requisitionPage(s.pending), requisitionPage(s.draft), requisitionPage(s.draft) + "/edit", s.newPath()}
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

// TestRequisitionsInTheBrowser: the requisition pages in English and
// French.
func TestRequisitionsInTheBrowser(t *testing.T) {
	checkRequisitionPages(t, newRequisitions(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestRequisitionsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestRequisitionsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRequisitionPages(t, newRequisitions(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRequisitionJobsInTheBrowser: the requester's jobs as they do them,
// each state checked by axe. At a phone's width, in French, they open the
// form from the list, send an item without its account and are told so
// on the line, what they typed kept; they name the account and land on
// the draft's page, which says so. At a desktop's they open their other
// draft, change its quantity, submit it and cancel it, each said on the
// page they land on, which then offers nothing more.
func TestRequisitionJobsInTheBrowser(t *testing.T) {
	s := newRequisitions(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	input := func(name string) chromedp.CSS { return chromedp.CSS(`input[name="` + name + `"]`) }
	send := chromedp.CSS("#requisition-send-button")
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/purchasing/requisitions"),
		chromedp.WaitVisible(chromedp.CSS(`a[href="/purchasing/requisitions/new"]`)),
		chromedp.Navigate(s.url+s.newPath()),
		chromedp.WaitVisible(input("pr_description")),
		chromedp.SetValue(input("pr_description"), "Chaises"),
		chromedp.SetValue(input("pr_quantity"), "12"),
		chromedp.SetValue(input("pr_unit"), "EA"),
		chromedp.SetValue(input("pr_price"), "80,00"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#requisition-send-button').scrollIntoView({block: "center"})`),
		chromedp.Click(send),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/purchasing/requisitions/new", "Saisissez le numéro du compte à imputer.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "requisition-refused-390")
	if typed, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector('input[name="pr_description"]').value`)); err != nil || typed != "Chaises" {
		t.Errorf("what was typed after the refusal: got %q (%v), want it kept", typed, err)
	}
	if err := chromedp.Do(phone,
		chromedp.SetValue(input("pr_account"), "520000"),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#requisition-send-button').scrollIntoView({block: "center"})`),
		chromedp.Click(send),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "La demande d'achat est enregistrée comme brouillon.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "requisition-created-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	draft := requisitionPage(s.draft)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+draft),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+draft+`/edit"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+draft+`/edit"]`)),
		chromedp.WaitVisible(input("pr_quantity")),
		chromedp.SetValue(input("pr_quantity"), "4"),
		chromedp.Click(send),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, draft+"?done=changed", "The requisition is changed.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "requisition-draft-1280")
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#requisition-submit-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=", "The requisition is submitted")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS("#requisition-cancel-button"))); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, draft+"?done=cancelled", "The requisition is cancelled.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "requisition-cancelled-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#requisition-submit, #requisition-cancel').length`)); err != nil || forms != 0 {
		t.Errorf("a cancelled requisition: got %d decisions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
