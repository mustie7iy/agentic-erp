package e2e

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// masterdata is the stack of a configured tenant whose accountant reads
// the chart of accounts, the companies and the exchange rates and
// records rates: bank account 100000 of company 2000 has a posting of
// EUR 25.00 on 16 March 2026 in the leading ledger. With rated, EUR to
// USD is recorded at 1.0834 from 10 March.
type masterdata struct {
	stack
	f          fixture.Env
	accountant pgtest.Actor
	bank       uuid.UUID
}

func newMasterdata(t *testing.T, rated bool) masterdata {
	t.Helper()
	perms := append([]string{"tenancy.org.read", "ledger.rate.read", "ledger.rate.maintain"}, fixture.JournalPermissions...)
	f := fixture.NewWith(t, nil, nil, perms...)
	f.LedgerOnly(t, f.Ledger(t, "0L"), "2026-03-16", "25.00")
	if rated {
		f.Must(201, "POST", "/v1/exchange-rates",
			`{"rate_type": "average", "from_currency": "EUR", "to_currency": "USD", "valid_from": "2026-03-10", "rate": "1.0834", "source": "ECB"}`, "")
	}
	s := masterdata{f: f, accountant: f.Person(t, "accountant"), bank: f.Account(t, "2000", "100000")}
	s.stack = stackFor(t, f.Tenant, s.accountant)
	return s
}

// checkMasterdataPages checks the accounts, an account with its
// balances, the exchange rates, those in effect on a day after one was
// recorded, the rate form, the companies and a company, in the
// languages at a desktop's and a phone's width, with every check of
// TestPagesInTheBrowser and axe at zero.
func checkMasterdataPages(t *testing.T, s masterdata, langs []lang) {
	t.Helper()
	browserCtx := browse(t)
	src := axe(t)
	signIn(t, browserCtx, s.stack)
	balances := url.Values{"legal_entity_id": {s.f.DE.String()}, "fiscal_year": {"2026"}}.Encode()
	paths := []string{"/accounts", "/accounts?legal_entity_id=" + s.f.DE.String() + "&number=1", "/accounts/" + s.bank.String() + "?" + balances,
		"/exchange-rates", "/exchange-rates?from_currency=EUR&valid_on=2026-04-01&done=recorded",
		"/exchange-rates/new", "/companies", "/companies/" + s.f.DE.String()}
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

// TestMasterdataInTheBrowser: the master data pages in English and
// French.
func TestMasterdataInTheBrowser(t *testing.T) {
	checkMasterdataPages(t, newMasterdata(t, true), []lang{{"", "en", "ltr"}, {"fr-CA", "fr-CA", "ltr"}})
}

// TestMasterdataInPseudoLocalesInTheBrowser: the master data pages in
// both pseudo-locales.
func TestMasterdataInPseudoLocalesInTheBrowser(t *testing.T) {
	checkMasterdataPages(t, newMasterdata(t, true), []lang{{"en-XA", "en-XA", "ltr"}, {"ar-XB", "ar-XB", "rtl"}})
}

// TestMasterdataJobsInTheBrowser: the accountant's jobs as they do them,
// each state checked by axe. At a phone's width they record a rate: a
// rate typed with a comma is refused on its field, corrected it is
// recorded and the pair's list shows it with every digit; recorded
// again, the API's refusal is said on the form. At a desktop's they go
// from the companies to company 2000, on to its accounts, find the bank
// account by its number and open it, and from its March total reach the
// entries behind it; then they see what a filter that is none says.
func TestMasterdataJobsInTheBrowser(t *testing.T) {
	s := newMasterdata(t, false)
	src := axe(t)
	browserCtx := browse(t)
	signIn(t, browserCtx, s.stack)
	phone, pc := tab(t, browserCtx, "", 390)
	fill := func(rate string) []chromedp.Action[chromedp.Void] {
		return []chromedp.Action[chromedp.Void]{
			chromedp.WaitVisible(chromedp.CSS("#rate-submit")),
			chromedp.SetValue(chromedp.CSS("#rate-type"), "average"),
			chromedp.SetValue(chromedp.CSS("#rate-valid-from"), "2026-03-10"),
			chromedp.SetValue(chromedp.CSS("#rate-from"), "eur"),
			chromedp.SetValue(chromedp.CSS("#rate-to"), "USD"),
			chromedp.SetValue(chromedp.CSS("#rate-rate"), rate),
			chromedp.SetValue(chromedp.CSS("#rate-source"), "ECB"),
			chromedp.Click(chromedp.CSS("#rate-submit")),
		}
	}
	open := []chromedp.Action[chromedp.Void]{
		chromedp.Navigate(s.url + "/exchange-rates"),
		chromedp.WaitVisible(chromedp.CSS(`a.erp-btn[href="/exchange-rates/new"]`)),
		chromedp.Click(chromedp.CSS(`a.erp-btn[href="/exchange-rates/new"]`)),
	}
	if err := chromedp.Do(phone, append(open, fill("1,0834")...)...); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/exchange-rates/new", "Enter the rate as a number with a point")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, fill("1.083400000000")...); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "done=recorded", "The exchange rate is recorded.")
	waitForText(t, phone, "from_currency=EUR", "1.083400000000")
	audit(t, phone, src, "en", "ltr", 390)
	if err := chromedp.Do(phone, append([]chromedp.Action[chromedp.Void]{chromedp.Navigate(s.url + "/exchange-rates/new")}, fill("1.09")...)...); err != nil {
		t.Fatal(err)
	}
	waitForText(t, phone, "/exchange-rates/new", "A rate of this type, currency pair and first day is already recorded.")
	audit(t, phone, src, "en", "ltr", 390)
	for _, e := range pc.errors() {
		// A form answered 422 or 409 is the browser's to log.
		if strings.HasSuffix(e, " "+s.url+"/exchange-rates/new") && (strings.Contains(e, "status of 422") || strings.Contains(e, "status of 409")) {
			continue
		}
		t.Errorf("phone: %s", e)
	}

	desk, dc := tab(t, browserCtx, "", 1280)
	company := `a[href="/companies/` + s.f.DE.String() + `"]`
	accounts := `a.erp-btn[href="/accounts?legal_entity_id=` + s.f.DE.String() + `"]`
	account := `a[href="/accounts/` + s.bank.String() + `"]`
	if err := chromedp.Do(desk,
		chromedp.Navigate(s.url+"/companies"),
		chromedp.WaitVisible(chromedp.CSS(company)),
		chromedp.Click(chromedp.CSS(company)),
		chromedp.WaitVisible(chromedp.CSS(accounts)),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/companies/", "Leading ledger")
	audit(t, desk, src, "en", "ltr", 1280)
	if err := chromedp.Do(desk,
		chromedp.Click(chromedp.CSS(accounts)),
		chromedp.WaitVisible(chromedp.CSS("#accounts-number")),
		chromedp.SetValue(chromedp.CSS("#accounts-number"), "100000"),
		chromedp.Submit(chromedp.CSS("#accounts-number")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "number=100000", "Chart of accounts")
	if err := chromedp.Do(desk, chromedp.WaitVisible(chromedp.CSS(account)), chromedp.Click(chromedp.CSS(account)),
		chromedp.WaitVisible(chromedp.CSS("#report-year")),
		chromedp.SetValue(chromedp.CSS("#report-year"), "2026"),
		chromedp.Submit(chromedp.CSS("#report-year")),
	); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "fiscal_year=2026", "Period 3 of 2026")
	audit(t, desk, src, "en", "ltr", 1280)
	entries := `a[href^="/reports/trial-balance/entries?"]`
	if err := chromedp.Do(desk, chromedp.Click(chromedp.CSS(entries))); err != nil {
		t.Fatal(err)
	}
	waitForText(t, desk, "/reports/trial-balance/entries", "25.00")
	// What a filter that is none says, on the list and on an account.
	for path, text := range map[string]string{
		"/exchange-rates?from_currency=EURO&valid_on=x":    "Enter the currency as three letters",
		"/accounts/" + s.bank.String() + "?fiscal_year=26": "Enter the fiscal year as four digits",
	} {
		if err := chromedp.Do(desk, chromedp.Navigate(s.url+path)); err != nil {
			t.Fatal(err)
		}
		waitForText(t, desk, path, text)
		audit(t, desk, src, "en", "ltr", 1280)
	}
	for _, e := range dc.errors() {
		if strings.Contains(e, "status of 422") { // a filter that is none is the browser's to log
			continue
		}
		t.Errorf("desktop: %s", e)
	}
}
