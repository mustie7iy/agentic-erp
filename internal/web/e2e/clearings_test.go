package e2e

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// clearings is the stack of a configured tenant whose approver clears
// open items in company 2000 and parks entries from templates (batch
// 117), all of it made through the API: the supplier's posted invoice of
// EUR 119.00 with two debits posted to its payables account, of 119.00
// and of 50.00; the vendor's invoice of EUR 59.50 cleared against its
// debit already; and two entry templates the approver saved.
type clearings struct {
	stack
	f                      fixture.Env
	supplier               string // the supplier's number
	invoice, payment, part string // the supplier's open items' values in the form
	cleared                uuid.UUID
	rent, insurance        uuid.UUID
}

func newClearings(t *testing.T) clearings {
	t.Helper()
	f := fixture.New(t, append([]string{"tenancy.org.read", "partner.supplier.read", "ledger.clearing.post", "ledger.entry.park", "ledger.entry.post"},
		fixture.InvoicePermissions...)...)
	s := clearings{f: f}
	f.Payable(t, f.Supplier, "INV-1", "100.00", "19.00", "119.00")
	f.Payable(t, f.Vendor, "INV-2", "50.00", "9.50", "59.50")
	items := func() []map[string]any {
		page, _ := f.Must(200, "GET", "/v1/open-items?legal_entity_id="+f.DE.String(), "", "")
		var out []map[string]any
		for _, it := range page["items"].([]any) {
			out = append(out, it.(map[string]any))
		}
		return out
	}
	value := func(it map[string]any) string {
		return fmt.Sprintf("%v:%v:%v", it["fiscal_year"], it["journal_entry_id"], it["line_no"])
	}
	// item is the open item of the amount, a debit posted for the item
	// from first when it is not among the open items yet.
	item := func(from map[string]any, amount string) map[string]any {
		if from != nil {
			f.Must(201, "POST", "/v1/journal-entries", fmt.Sprintf(`{"legal_entity_id": %q, "document_date": "2026-03-12", "posting_date": "2026-03-12",
				"currency": "EUR", "header_text": "Paid by hand", "lines": [{"account_id": %q, "partner_id": %q, "amount": {"amount": %q, "currency": "EUR"}},
				{"account_id": %q, "amount": {"amount": "-%s", "currency": "EUR"}}]}`, f.DE, from["account_id"], from["partner_id"], amount,
				f.Account(t, "2000", "100000"), amount), "")
		}
		for _, it := range items() {
			if it["amount"].(map[string]any)["amount"] == amount {
				return it
			}
		}
		t.Fatalf("the item of %s: not among the open items", amount)
		return nil
	}
	invoice, vendors := item(nil, "-119.00"), item(nil, "-59.50")
	bp, _ := f.Must(200, "GET", fmt.Sprintf("/v1/business-partners/%v", invoice["partner_id"]), "", "")
	s.supplier, s.invoice = bp["number"].(string), value(invoice)
	s.payment, s.part = value(item(invoice, "119.00")), value(item(invoice, "50.00"))
	ref := func(it map[string]any) string {
		return fmt.Sprintf(`{"fiscal_year": %v, "journal_entry_id": %q, "line_no": %v}`, it["fiscal_year"], it["journal_entry_id"], it["line_no"])
	}
	made, _ := f.Must(201, "POST", "/v1/clearings", fmt.Sprintf(`{"legal_entity_id": %q, "clearing_date": "2026-03-20", "items": [%s, %s]}`,
		f.DE, ref(vendors), ref(item(vendors, "59.50"))), "")
	s.cleared = uuid.MustParse(made["id"].(string))
	template := func(name, extra string) uuid.UUID {
		tpl, _ := f.As(f.Approver).Must(201, "POST", "/v1/entry-templates", fmt.Sprintf(`{"legal_entity_id": %q, "name": %q, "currency": "EUR", "reference": "RENT",
			"header_text": "Office rent"%s, "lines": [{"account_id": %q, "amount": {"amount": "1000.00", "currency": "EUR"}},
			{"account_id": %q, "amount": {"amount": "-1000.00", "currency": "EUR"}}]}`, f.DE, name, extra, f.Account(t, "2000", "520000"), f.Account(t, "2000", "100000")), "")
		return uuid.MustParse(tpl["id"].(string))
	}
	s.rent = template("Monthly rent", `, "schedule": {"frequency": "monthly", "day_of_month": 31, "starts_on": "2030-01-31", "occurrences": 12}`)
	s.insurance = template("Quarterly insurance", "")
	s.stack = stackFor(t, f.Tenant, f.Approver)
	return s
}

// formPath is the new clearing's form for the supplier's items.
func (s clearings) formPath() string {
	return "/clearings/new?" + url.Values{"legal_entity_id": {s.f.DE.String()}, "partner": {s.supplier}}.Encode()
}

func templatePage(id uuid.UUID) string { return "/templates/" + id.String() }

// checkClearingPages checks the clearings' list, a clearing, the form
// with the supplier's open items, the templates' list and a scheduled
// template, in the languages at a desktop's and a phone's width, with
// every check of TestPagesInTheBrowser and axe at zero.
func checkClearingPages(t *testing.T, s clearings, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	paths := []string{"/clearings?legal_entity_id=" + s.f.DE.String(), "/clearings/" + s.cleared.String(), s.formPath(), "/templates",
		templatePage(s.rent)}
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

// TestClearingsInTheBrowser: the clearing and recurring entry pages in
// English and French.
func TestClearingsInTheBrowser(t *testing.T) {
	checkClearingPages(t, newClearings(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestClearingsInPseudoLocalesInTheBrowser: the same pages in both
// pseudo-locales.
func TestClearingsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkClearingPages(t, newClearings(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestClearingJobsInTheBrowser: the accountant's jobs as they do them,
// each state checked by axe. At a phone's width, in French, they open the
// form from the list, tick the supplier's invoice and a debit that does
// not settle it and are told the items do not balance, the choice kept;
// they swap the debit for the payment and land on the clearing's page,
// which says so. At a desktop's they park an entry from a template,
// landing on the parked entry's page, and retire the other template,
// whose page says so and offers nothing more.
func TestClearingJobsInTheBrowser(t *testing.T) {
	s := newClearings(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	box := func(value string) string { return fmt.Sprintf(`input[name="item"][value="%s"]`, value) }
	// tick ticks or unticks each box. The form's actions stay in view at
	// the foot of the window: a box is brought to the middle first, as a
	// person scrolls to it.
	tick := func(ctx context.Context, values ...string) {
		t.Helper()
		for _, v := range values {
			if err := chromedp.Do(ctx,
				chromedp.Evaluate[chromedp.Void](`document.querySelector('`+box(v)+`').scrollIntoView({block: "center"})`),
				chromedp.Click(chromedp.CSS(box(v))),
			); err != nil {
				t.Fatal(err)
			}
		}
	}
	submit := chromedp.CSS(`form[method="post"][action="/clearings/new"] button[type="submit"]`)
	phone, pc := tab(t, browserCtx, "fr-CA", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+s.formPath()), chromedp.WaitVisible(chromedp.CSS(box(s.invoice)))); err != nil {
		t.Fatal(err)
	}
	tick(phone, s.invoice, s.part)
	if err := chromedp.Do(phone, chromedp.SetValue(chromedp.CSS("#clearing-date"), "2026-03-20"), chromedp.Click(submit)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, phone, "/clearings/new", "ne se soldent pas à zéro")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "clearing-refused-390")
	if ticked, err := chromedp.Run(phone, chromedp.Evaluate[int](`document.querySelectorAll('input[name="item"]:checked').length`)); err != nil || ticked != 2 {
		t.Errorf("the choice after the refusal: got %d ticked (%v), want both kept", ticked, err)
	}
	tick(phone, s.part, s.payment)
	if err := chromedp.Do(phone, chromedp.Click(submit)); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=cleared", "Les postes sont lettrés.")
	audit(t, phone, src, "fr-CA", "ltr", 390)
	shot(t, phone, "clearing-done-390")

	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/templates"),
		chromedp.WaitVisible(chromedp.CSS(`a[href="`+templatePage(s.insurance)+`"]`)),
		chromedp.Click(chromedp.CSS(`a[href="`+templatePage(s.insurance)+`"]`)),
		chromedp.WaitVisible(chromedp.CSS("#template-posting")),
		chromedp.SetValue(chromedp.CSS("#template-posting"), "2026-03-31"),
		chromedp.Click(chromedp.CSS(`#template-park button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/journal/parked/", "The entry is parked")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+templatePage(s.rent)),
		chromedp.WaitVisible(chromedp.CSS(`#template-retire button[type="submit"]`)),
		chromedp.Click(chromedp.CSS(`#template-retire button[type="submit"]`)),
	); err != nil {
		t.Fatal(err)
	}
	waitFor(t, desk, templatePage(s.rent)+"?done=retired", "The template is retired.")
	audit(t, desk, src, "en", "ltr", 1280)
	shot(t, desk, "template-retired-1280")
	if forms, err := chromedp.Run(desk, chromedp.Evaluate[int](`document.querySelectorAll('#template-park, #template-retire').length`)); err != nil || forms != 0 {
		t.Errorf("a retired template: got %d decisions offered (%v), want none", forms, err)
	}
	for _, e := range append(pc.errors(), dc.errors()...) {
		if !strings.Contains(e, "status of 422") { // the refused clearing is the browser's to log
			t.Errorf("browser: %s", e)
		}
	}
}
