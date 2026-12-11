package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// salesDesk is the stack of a configured tenant whose sales
// representative quotes to Northwind Traders, a customer set up in
// company 2000: one open quotation of two items, revised once, and one
// accepted.
type salesDesk struct {
	stack
	f              fixture.Env
	open, accepted uuid.UUID
}

// withCustomers gives company 2000 the customer reconciliation account
// 120000.
func withCustomers(doc *config.Config) {
	de := doc.Company("2000")
	de.ChartOfAccounts = append(de.ChartOfAccounts, config.Account{Number: "120000", Name: "Trade receivables", Type: config.Asset, CustomerReconciliation: true})
}

func newSalesDesk(t *testing.T) salesDesk {
	t.Helper()
	f := fixture.NewWith(t, nil, withCustomers, "tenancy.org.read", "sales.quotation.read", "sales.quotation.write", "sales.order.read", "sales.order.write",
		"ledger.account.read", "partner.supplier.read")
	customer := f.Customer(t, "BP70000001", "Northwind Traders")
	pgtest.Exec(t, `INSERT INTO partner.customer_company (tenant_id, partner_id, legal_entity_id, reconciliation_account_id, payment_term_code, created_by, updated_by)
		VALUES ($1, $2, $3, $4, 'NT30', $5, $5)`, f.Tenant.ID, customer, f.DE, f.Account(t, "2000", "120000"), f.Tenant.Human.ID)
	day, _ := f.Must(200, "GET", "/v1/legal-entities/"+f.DE.String()+"/today", "", "")
	today, err := time.Parse(time.DateOnly, day["date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	until := today.AddDate(0, 0, 30).Format(time.DateOnly)
	revenue := f.Account(t, "2000", "400000")
	quote := func() (uuid.UUID, string) {
		q, tag := f.Must(201, "POST", "/v1/quotations", fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "valid_until": %q, "currency": "EUR",
			"items": [{"item_key": "BRACKET-M8", "description": "Machined bracket M8", "quantity": {"value": "120", "unit": "EA"},
			"unit_price": {"amount": "12.50", "currency": "EUR"}, "account_id": %q},
			{"description": "Installation on site", "quantity": {"value": "2.5", "unit": "H"}, "unit_price": {"amount": "95.01", "currency": "EUR"},
			"account_id": %q}]}`, f.DE, customer, until, revenue, revenue), "")
		return uuid.MustParse(q["id"].(string)), tag
	}
	s := salesDesk{f: f}
	var tag string
	s.open, tag = quote()
	f.Must(200, "POST", "/v1/quotations/"+s.open.String()+":change", `{"reason": "The customer asks for 150 brackets.",
		"items": [{"item_no": 1, "quantity": {"value": "150", "unit": "EA"}}]}`, tag)
	s.accepted, tag = quote()
	f.Must(200, "POST", "/v1/quotations/"+s.accepted.String()+":accept", "", tag)
	s.stack = stackWith(t, f.Tenant, f.Person(t, "seller"), nil)
	return s
}

// checkQuotationPages checks the quotations, the new quotation's form,
// the open quotation with its revision, its revision's form and the
// accepted one, in the languages at a desktop's and a phone's width,
// with every check of TestPagesInTheBrowser and axe at zero.
func checkQuotationPages(t *testing.T, s salesDesk, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	open := "/quotations/" + s.open.String()
	paths := []string{"/quotations", "/quotations/new", open, open + "/revise", "/quotations/" + s.accepted.String()}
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

// TestQuotationsInTheBrowser: the quotation screens in English and
// French.
func TestQuotationsInTheBrowser(t *testing.T) {
	checkQuotationPages(t, newSalesDesk(t), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestQuotationsInPseudoLocalesInTheBrowser: the quotation screens in
// both pseudo-locales.
func TestQuotationsInPseudoLocalesInTheBrowser(t *testing.T) {
	checkQuotationPages(t, newSalesDesk(t), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestQuotationJobsInTheBrowser: the sales representative's jobs as they
// do them, each page checked by axe as it opens and as it ends. At a
// desktop's width they make a quotation of one item on the form, a line
// added and the empty ones left out. At a phone's, they record that the
// customer accepted the open quotation.
func TestQuotationJobsInTheBrowser(t *testing.T) {
	s := newSalesDesk(t)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	desk, dc := tab(t, browserCtx, "", 1280)
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/quotations"),
		chromedp.WaitVisible(chromedp.CSS("#quotation-new-button")),
		chromedp.Click(chromedp.CSS("#quotation-new-button")),
		chromedp.WaitVisible(chromedp.CSS("#quotation-customer")),
	); err != nil {
		t.Fatal(err)
	}
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.SendKeys(chromedp.CSS("#quotation-customer"), "BP70000001"),
		chromedp.Click(chromedp.CSS("#quotation-add-button")),
		chromedp.WaitVisible(chromedp.CSS("#quotation-line-3-item_description")),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_description"), "Machined bracket"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_quantity"), "120"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_unit"), "EA"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_unit_price"), "12.50"),
		chromedp.SendKeys(chromedp.CSS("#quotation-line-1-item_account"), "400000"),
		chromedp.Click(chromedp.CSS("#quotation-send-button")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "?done=created", "The quotation was made.")
	audit(t, desk, src, "en", "ltr", 1280)

	phone, pc := tab(t, browserCtx, "", 390)
	if err := chromedp.Do(phone, chromedp.Navigate(s.url+"/quotations/"+s.open.String()), chromedp.WaitVisible(chromedp.CSS("#quotation-accept-button"))); err != nil {
		t.Fatal(err)
	}
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, chromedp.Click(chromedp.CSS("#quotation-accept-button"))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "?done=accepted", "The customer's acceptance was recorded.")
	audit(t, phone, src, "en", "ltr", 390)
	for _, e := range append(dc.errors(), pc.errors()...) {
		t.Errorf("browser: %s", e)
	}
}
