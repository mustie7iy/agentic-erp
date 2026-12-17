package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// rfqs is the stack of a configured tenant whose approver manages and
// awards requests for quotation in company 2000 (batch 118), all of it
// made through the API: a published request of two items with a
// quotation of each of its two suppliers, one in euros and a dearer one
// in dollars, compared at an average rate of 0.92; and the suppliers'
// numbers, for the form of a new request.
type rfqs struct {
	stack
	f             fixture.Env
	first, second string // the suppliers' numbers
	published     string // the request's id
	dearer        string // the dollar quotation's id, ranked second
}

// publishedDue is the published request's due date.
const publishedDue = "2099-12-31"

func newRfqs(t *testing.T) rfqs {
	t.Helper()
	return newRfqsWith(t, nil)
}

// newRfqsWith is newRfqs with more made through the API before the stack
// is built (nil: nothing more), while the fixture's people still sign in
// to the API.
func newRfqsWith(t *testing.T, more func(s *rfqs)) rfqs {
	t.Helper()
	f := fixture.New(t, "tenancy.org.read", "partner.supplier.read", "ledger.account.read", "ledger.rate.maintain", "procurement.rfq.read",
		"procurement.rfq.manage", "procurement.rfq.award", "procurement.order.create", "procurement.contract.read")
	s := rfqs{f: f}
	number := func(id string) string {
		bp, _ := f.Must(200, "GET", "/v1/business-partners/"+id, "", "")
		return bp["number"].(string)
	}
	s.first, s.second = number(f.Supplier.String()), number(f.Vendor.String())
	f.Must(201, "POST", "/v1/exchange-rates", `{"rate_type":"average","from_currency":"USD","to_currency":"EUR","valid_from":"2026-01-01","rate":"0.92","source":"ECB"}`, "")
	account := f.Account(t, "2000", "520000")
	made, tag := f.Must(201, "POST", "/v1/rfqs", fmt.Sprintf(`{"legal_entity_id": %q, "currency": "EUR", "due_date": %q, "supplier_ids": [%q, %q],
		"items": [{"material_key": "CHAIR-ERGO-01", "description": "Office chairs, ergonomic", "quantity": {"value": "40", "unit": "EA"}, "account_id": %q,
		"delivery_date": "2099-12-31"}, {"material_key": "DESK-01", "description": "Desks, height-adjustable", "quantity": {"value": "10", "unit": "EA"}, "account_id": %q}]}`,
		f.DE, publishedDue, f.Supplier, f.Vendor, account, account), "")
	s.published = made["id"].(string)
	f.Must(200, "POST", "/v1/rfqs/"+s.published+":publish", "", tag)
	quote := func(supplier fmt.Stringer, reference, currency, chairs, desks string) string {
		q, _ := f.Must(201, "POST", "/v1/rfqs/"+s.published+"/quotations", fmt.Sprintf(`{"supplier_id": %q, "supplier_reference": %q, "valid_until": "2099-12-31",
			"currency": %q, "items": [{"rfq_item_no": 1, "unit_price": {"amount": %q, "currency": %q}}, {"rfq_item_no": 2, "unit_price": {"amount": %q, "currency": %q}}]}`,
			supplier, reference, currency, chairs, currency, desks, currency), "")
		return q["id"].(string)
	}
	quote(f.Supplier, "Q-2026-0457", "EUR", "100.00", "100.00")
	s.dearer = quote(f.Vendor, "CAB-77", "USD", "110.00", "120.00")
	if more != nil {
		more(&s)
	}
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

func (s rfqs) page() string       { return "/purchasing/rfqs/" + s.published }
func (s rfqs) comparison() string { return s.page() + "/comparison" }

// checkRfqPages checks the requests' list, the form of a new request, a
// published request, the form of a quotation and the comparison with its
// award, in the languages at a desktop's and a phone's width, with every
// check of TestPagesInTheBrowser and axe at zero.
func checkRfqPages(t *testing.T, s rfqs, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/purchasing/rfqs", "/purchasing/rfqs/new?legal_entity_id=" + s.f.DE.String(), s.page(), s.page() + "/quotations/new", s.comparison()}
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

// TestRfqsInTheBrowser: the requests for quotation's pages in English
// and French.
func TestRfqsInTheBrowser(t *testing.T) {
	checkRfqPages(t, newRfqs(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestRfqsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestRfqsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkRfqPages(t, newRfqs(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestRfqJobsInTheBrowser: the buyer's jobs as they do them, each state
// checked by axe. At a phone's width, in French, they fill the form of a
// new request without its items and are told to enter one, what they
// typed kept; they add the item, land on the draft's page, which says
// so, and publish it. At a desktop's they compare the quotations of the
// published request, award it to the second rank without a reason and
// are told one is needed, give it and land on the request's page, which
// names the contract the award created and offers nothing more.
func TestRfqJobsInTheBrowser(t *testing.T) {
	s := newRfqs(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	send := chromedp.CSS(`#rfq-form button[name="op"][value="send"]`)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone,
		chromedp.Navigate(s.url+"/purchasing/rfqs/new?legal_entity_id="+s.f.DE.String()),
		chromedp.WaitVisible(chromedp.CSS("#rfq-suppliers")),
		chromedp.SetValue(chromedp.CSS("#rfq-currency"), "EUR"),
		chromedp.SetValue(chromedp.CSS("#rfq-due"), "2099-12-31"),
		chromedp.SetValue(chromedp.CSS("#rfq-suppliers"), s.first+"\n"+s.second),
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#rfq-form button[name="op"][value="send"]').scrollIntoView({block: "center"})`),
		chromedp.Click(send),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/purchasing/rfqs/new", "Saisissez au moins un poste.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "rfq-new-refused-390")
	if kept, err := chromedp.Run(phone, chromedp.Evaluate[string](`document.querySelector("#rfq-suppliers").value`)); err != nil || !strings.Contains(kept, s.second) {
		t.Errorf("the suppliers after the refusal: got %q (%v), want them kept", kept, err)
	}
	for id, value := range map[string]string{"rfq-item_key-1": "LAMP-01", "rfq-item_description-1": "Lampes de bureau", "rfq-item_quantity-1": "25",
		"rfq-item_unit-1": "EA", "rfq-item_account-1": "520000"} {
		if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#"+id), value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := chromedp.Do(phone,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#rfq-form button[name="op"][value="send"]').scrollIntoView({block: "center"})`),
		chromedp.Click(send),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=created", "La demande est créée en brouillon.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "rfq-draft-390")
	if err := chromedp.Do(phone,
		chromedp.Evaluate[chromedp.Void](`document.querySelector('#rfq-publish button[type="submit"]').scrollIntoView({block: "center"})`),
		chromedp.Click(chromedp.CSS(`#rfq-publish button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=publish", "La demande est publiée.")
	audit(t, phone, src, "fr-CA", "ltr", 390)

	award := chromedp.CSS(`#rfq-award button[type="submit"]`)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+s.page()),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+s.comparison()+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+s.comparison()+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#rfq-award-quotation")),
		chromedp.SetValue(chromedp.CSS("#rfq-award-quotation"), s.dearer),
		chromedp.SetValue(chromedp.CSS("#rfq-award-to"), "contract"),
		chromedp.SetValue(chromedp.CSS("#rfq-award-from"), "2099-01-01"),
		chromedp.SetValue(chromedp.CSS("#rfq-award-until"), "2099-12-31"),
		chromedp.Click(award),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, s.page()+"/award", "give the reason it wins")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "rfq-award-refused-1280")
	if kept, err := chromedp.Run(desk, chromedp.Evaluate[string](`document.querySelector("#rfq-award-quotation").value`)); err != nil || kept != s.dearer {
		t.Errorf("the quotation chosen after the refusal: got %q (%v), want it kept", kept, err)
	}
	if err := chromedp.Do(desk, chromedp.SetValue(chromedp.CSS("#rfq-award-reason"), "Delivers four weeks sooner"), chromedp.Click(award)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, s.page()+"?done=awarded", "The request is awarded.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "rfq-awarded-1280")
	state, err := chromedp.Run(desk, chromedp.Evaluate[string](
		`document.querySelectorAll("#rfq-close, #rfq-cancel, #rfq-publish").length + " " + document.querySelectorAll('#rfq-outcome a[href^="/purchasing/contracts/"]').length`))
	if err != nil || state != "0 1" {
		t.Errorf("an awarded request: got %q decisions and links to its contract (%v), want none and one", state, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused form and award are the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
