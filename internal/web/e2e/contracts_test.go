package e2e

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// contracts is the stack of a configured tenant whose approver manages
// purchasing contracts in company 2000 and calls schedule lines off
// (batch 118), all of it made through the API: an active scheduling
// agreement with the supplier for office chairs at EUR 412.50, with two
// schedule lines due in January 2027, and a draft contract. The approver
// holds the permissions extra names besides.
type contracts struct {
	stack
	f                fixture.Env
	supplier         string // the supplier's number
	agreement, draft uuid.UUID
}

func newContracts(t *testing.T, extra ...string) contracts {
	t.Helper()
	f := fixture.New(t, append([]string{"tenancy.org.read", "partner.supplier.read", "ledger.account.read", "procurement.contract.read",
		"procurement.contract.manage", "procurement.order.create", "procurement.order.read"}, extra...)...)
	s := contracts{f: f}
	bp, _ := f.Must(200, "GET", "/v1/business-partners/"+f.Supplier.String(), "", "")
	s.supplier = bp["number"].(string)
	contract := func(kind string) (uuid.UUID, string) {
		made, tag := f.Must(201, "POST", "/v1/contracts", fmt.Sprintf(`{"kind": %q, "legal_entity_id": %q, "supplier_id": %q,
			"currency": "EUR", "valid_from": "2026-01-01", "valid_to": "2035-12-31", "target_value": {"amount": "100000.00", "currency": "EUR"},
			"items": [{"material_key": "CHAIR-01", "description": "Office chairs", "unit_price": {"amount": "412.50", "currency": "EUR"}, "uom_code": "EA",
			"account_id": %q}]}`, kind, f.DE, f.Supplier, f.Account(t, "2000", "520000")), "")
		return uuid.MustParse(made["id"].(string)), tag
	}
	var tag string
	s.agreement, tag = contract("scheduling_agreement")
	f.Must(200, "POST", "/v1/contracts/"+s.agreement.String()+":release", "", tag)
	for _, quantity := range []string{"40", "10"} {
		f.Must(201, "POST", "/v1/contracts/"+s.agreement.String()+"/schedule-lines", fmt.Sprintf(`{"contract_item_no": 1, "delivery_date": "2027-01-15",
			"quantity": {"value": %q, "unit": "EA"}}`, quantity), "")
	}
	s.draft, _ = contract("contract")
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func contractPage(id uuid.UUID) string { return "/purchasing/contracts/" + id.String() }

// checkContractPages checks the contracts' list, the scheduling
// agreement with its schedule, the draft and the new contract's form, in
// the languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkContractPages(t *testing.T, s contracts, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/purchasing/contracts?legal_entity_id=" + s.f.DE.String(), contractPage(s.agreement), contractPage(s.draft), "/purchasing/contracts/new",
		contractPage(s.agreement) + "/lines/2", contractPage(s.draft) + "/edit"}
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

// TestContractsInTheBrowser: the contract pages in English and French.
func TestContractsInTheBrowser(t *testing.T) {
	checkContractPages(t, newContracts(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestContractsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestContractsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkContractPages(t, newContracts(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestContractJobsInTheBrowser: the buyer's jobs as they do them, each
// state checked by axe. At a phone's width, in French, they open the
// scheduling agreement and call its first schedule line off, and the
// page says so and names the order; then they try to terminate the
// agreement with a reason of spaces alone and are told to give one. At a
// desktop's they fill the new contract's form with a validity that ends
// before it begins and are told so by the API with what they typed kept;
// they correct the day, land on the draft's page, release it and
// terminate it with a reason, after which nothing more is offered.
func TestContractJobsInTheBrowser(t *testing.T) {
	s := newContracts(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	type steps = []chromedp.Action[chromedp.Void]
	// press brings a button to the middle of the window, as a person
	// scrolls to it, and clicks it.
	press := func(sel string) steps {
		return steps{chromedp.WaitVisible(chromedp.CSS(sel)),
			chromedp.Evaluate[chromedp.Void](`document.querySelector('` + sel + `').scrollIntoView({block: "center"})`),
			chromedp.Click(chromedp.CSS(sel))}
	}
	set := func(id, value string) steps { return steps{chromedp.SetValue(chromedp.CSS(id), value)} }
	do := func(ctx context.Context, all ...steps) {
		t.Helper()
		if err := chromedp.Do(ctx, slices.Concat(all...)...); err != nil {
			t.Fatal(err)
		}
	}
	terminate := `#contract-terminate button[type="submit"]`
	do(phone, steps{chromedp.Navigate(s.url + contractPage(s.agreement))}, press("#contract-call-off-1"))
	waitForText(t, phone, "?done=called_off", "La ligne est appelée")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "contract-called-off-390")
	if left, err := chromedp.Run(phone, chromedp.Evaluate[int](`document.querySelectorAll('[id^="contract-call-off-"]').length`)); err != nil || left != 1 {
		t.Errorf("after the call-off: got %d lines to call off (%v), want the other one alone", left, err)
	}
	do(phone, set("#contract-terminate-text", "  "), press(terminate))
	waitFor(t, phone, contractPage(s.agreement)+"/terminate", "Entrez le motif.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "contract-reason-needed-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	do(desk, steps{chromedp.Navigate(s.url + "/purchasing/contracts")}, press(`a[href="/purchasing/contracts/new"]`),
		steps{chromedp.WaitVisible(chromedp.CSS("#contract-supplier"))},
		set("#contract-supplier", s.supplier), set("#contract-currency", "EUR"), set("#contract-valid-from", "2026-01-01"),
		set("#contract-valid-to", "2025-12-31"), set("#contract-target", "50000.00"),
		set("#contract-item-1-item_key", "DESK-01"), set("#contract-item-1-item_description", "Desks"), set("#contract-item-1-item_price", "900.00"),
		set("#contract-item-1-item_unit", "EA"), set("#contract-item-1-item_account", "520000"), press("#contract-send-button"))
	waitFor(t, desk, "/purchasing/contracts/new", "The validity is refused")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "contract-refused-1280")
	if kept, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector('#contract-item-1-item_key').value`)); err != nil || kept != "DESK-01" {
		t.Errorf("the item after the refusal: got %q (%v), want it kept", kept, err)
	}
	do(desk, set("#contract-valid-to", "2035-12-31"), press("#contract-send-button"))
	waitForText(t, desk, "?done=created", "The contract is created as a draft.")
	audit(t, desk, src, "en", "ltr", 1280)
	do(desk, press(`#contract-release button[type="submit"]`))
	waitForText(t, desk, "?done=released", "The contract is released and active.")
	do(desk, set("#contract-terminate-text", "The supplier closed its plant."), press(terminate))
	waitForText(t, desk, "?done=terminated", "The contract is terminated.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "contract-terminated-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#contract-release, #contract-terminate').length`)); err != nil || forms != 0 {
		t.Errorf("a terminated contract: got %d decisions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refusals are the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
