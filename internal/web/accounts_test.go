package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// masterData is what masterStack's tenant holds.
type masterData struct {
	f          fixture.Env
	bank       uuid.UUID    // account 100000 of company 2000
	accountant pgtest.Actor // holds every role: reads everything, records rates
	viewer     pgtest.Actor // reads accounts, rates and companies; no entries, no rate to record
	outsider   pgtest.Actor // may read nothing
}

// masterStack is the workspace in front of a configured tenant with a
// posting of EUR 25.00 on bank account 100000 of company 2000 on 16
// March 2026 in the leading ledger; an accountant who may do everything
// the lane's screens offer, a viewer who may only read master data, and
// a person who may read nothing.
func masterStack(t *testing.T) (*stack, *masterData) {
	t.Helper()
	d := &masterData{}
	perms := append([]string{"ledger.rate.read", "ledger.rate.maintain"}, fixture.JournalPermissions...)
	s := newStack(t, stackOptions{permissions: perms, seed: func(f fixture.Env) {
		d.f, d.bank = f, f.Account(t, "2000", "100000")
		f.LedgerOnly(t, f.Ledger(t, "0L"), "2026-03-16", "25.00")
		d.accountant = f.Person(t, "accountant")
		d.viewer = roleHolder(t, f, "viewer", "ledger.account.read", "ledger.rate.read", "tenancy.org.read")
		d.outsider = roleHolder(t, f, "outsider")
	}})
	return s, d
}

// TestAccountsAgainstTheAPI: the chart of accounts and an account's page
// against the real API: the company's accounts by number, one found by
// its number; the bank account with its settings in company 2000 and its
// March totals as the ledger holds them, linked to its entries, which
// the reports' page then lists; a viewer who may not read entries sees
// the account without balances; the pages call only the operations
// their inventory lists.
func TestAccountsAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s, d := masterStack(t)
	b := s.as(d.accountant)
	rec := recordCalls(t, s)
	list := b.get("/accounts?legal_entity_id=" + d.f.DE.String())
	status(t, "the accounts", list, http.StatusOK)
	inventoried(t, "GET /accounts", rec.take())
	holds(t, "the accounts", list.page(t).mainText(), "Chart of accounts", "100000", "400000", "Balance sheet", "Profit and loss", "Active")
	one := b.get("/accounts?number=100000&legal_entity_id=" + d.f.DE.String()).page(t)
	masterLinked(t, "an account by number", one, accountPath(d.bank))
	if strings.Contains(one.mainText(), "400000") {
		t.Errorf("an account by number: got %q, want account 100000 alone", one.mainText())
	}
	holds(t, "no account", b.get("/accounts?number=1").page(t).mainText(), "No account matches these filters.")
	bad := b.get("/accounts?page=nonsense")
	status(t, "a page token that is none", bad, http.StatusBadRequest)
	holds(t, "a page token that is none", bad.page(t).mainText(), "The accounts could not be shown", "request.invalid_page_token")

	rec.take()
	q := url.Values{"legal_entity_id": {d.f.DE.String()}, "fiscal_year": {"2026"}}
	r := b.get(accountPath(d.bank) + "?" + q.Encode())
	status(t, "the account", r, http.StatusOK)
	inventoried(t, "GET /accounts/{id}", rec.take())
	p := r.page(t)
	holds(t, "the account", p.mainText(), "Account 100000", "Active", "Asset", "Balance sheet", "Settings per company", "Balances",
		"Period 3 of 2026 EUR 25.00 EUR 0.00 EUR 25.00 EUR 0.00 EUR")
	entries := ""
	for _, href := range masterLinks(p) {
		if strings.HasPrefix(href, "/reports/trial-balance/entries?") {
			entries = href
		}
	}
	status(t, "the entries behind the period", b.get(entries), http.StatusOK)
	holds(t, "the entries behind the period", b.get(entries).page(t).mainText(), "25.00")
	rec.take()
	status(t, "the account, the year by the company's day", b.get(accountPath(d.bank)), http.StatusOK)
	inventoried(t, "GET /accounts/{id}", rec.take())
	status(t, "an account that is none", b.get(accountPath(uuid.New())), http.StatusNotFound)

	viewer := s.as(d.viewer)
	plain := viewer.get(accountPath(d.bank))
	status(t, "a viewer's account", plain, http.StatusOK)
	if text := plain.page(t).mainText(); strings.Contains(text, "Balances") || !strings.Contains(text, "Account 100000") {
		t.Errorf("a viewer's account: got %q, want the account without balances", text)
	}
	refused := s.as(d.outsider).get("/accounts")
	status(t, "an outsider's accounts", refused, http.StatusForbidden)
	holds(t, "an outsider's accounts", refused.page(t).mainText(), "The accounts could not be shown")
	status(t, "an outsider's account", s.as(d.outsider).get(accountPath(d.bank)), http.StatusForbidden)
}

// TestRatesAgainstTheAPI: the exchange rates against the real API: the
// accountant records EUR to USD at 1.0834 from 10 March through the
// form, and the list of the pair shows the rate as the API returns it,
// recorded by them; the same rate again is refused as recorded, a pair
// of one currency and a rate of zero by their codes' messages; the rate
// in effect on a day is found; a viewer reads the list and is offered no
// form, and the API refuses what they post anyway; the pages call only
// the operations their inventory lists.
func TestRatesAgainstTheAPI(t *testing.T) {
	s, d := masterStack(t)
	b := s.as(d.accountant)
	rec := recordCalls(t, s)
	status(t, "the rates", b.get("/exchange-rates"), http.StatusOK)
	inventoried(t, "GET /exchange-rates", rec.take())
	fresh := func(br *browser, fields url.Values) url.Values {
		form := b.get("/exchange-rates/new").page(t).form("/exchange-rates/new")
		v := url.Values{"csrf_token": {br.csrf()}, "idempotency_key": {field(form, "idempotency_key")}, "rate_type": {"average"}, "from_currency": {"EUR"},
			"to_currency": {"USD"}, "valid_from": {"2026-03-10"}, "rate": {"1.0834"}, "source": {"ECB"}}
		for k, vs := range fields {
			v[k] = vs
		}
		return v
	}
	rec.take()
	status(t, "the form", b.get("/exchange-rates/new"), http.StatusOK)
	inventoried(t, "GET /exchange-rates/new", rec.take())
	v := fresh(b, nil)
	rec.take()
	done := b.do(http.MethodPost, "/exchange-rates/new", v)
	status(t, "a rate", done, http.StatusSeeOther)
	inventoried(t, "POST /exchange-rates/new", rec.take())
	l := b.get(done.location()).page(t)
	holds(t, "the pair's rates", l.mainText(), "The exchange rate is recorded.", "Average EUR USD 2026-03-10 1.0834", "ECB", "accountant")
	holds(t, "the rate in effect", b.get("/exchange-rates?from_currency=EUR&to_currency=USD&rate_type=average&valid_on=2026-04-01").page(t).mainText(),
		"Average EUR USD 2026-03-10 1.0834")
	holds(t, "before the rate", b.get("/exchange-rates?from_currency=EUR&to_currency=USD&rate_type=average&valid_on=2020-01-01").page(t).mainText(),
		"No exchange rate matches these filters.")

	for name, tc := range map[string]struct {
		fields url.Values
		status int
		want   string
	}{
		"the same rate again": {nil, http.StatusConflict, "A rate of this type, currency pair and first day is already recorded."},
		"one currency twice":  {url.Values{"to_currency": {"EUR"}}, http.StatusUnprocessableEntity, "The two currencies of a rate must differ."},
		"a rate of zero":      {url.Values{"rate": {"0"}, "valid_from": {"2026-03-11"}}, http.StatusUnprocessableEntity, "The rate must be greater than zero."},
		"a currency unknown":  {url.Values{"to_currency": {"XXQ"}}, http.StatusUnprocessableEntity, "One of the currencies is not a currency the ERP knows."},
		"a type unknown":      {url.Values{"rate_type": {"spot"}}, http.StatusUnprocessableEntity, "The rate type is not one the ERP knows."},
	} {
		t.Run(name, func(t *testing.T) {
			r := b.do(http.MethodPost, "/exchange-rates/new", fresh(b, tc.fields))
			status(t, name, r, tc.status)
			holds(t, name, r.page(t).mainText(), "The rate was not recorded", tc.want)
		})
	}

	viewer := s.as(d.viewer)
	read := viewer.get("/exchange-rates?from_currency=EUR").page(t)
	holds(t, "a viewer's rates", read.mainText(), "1.0834")
	for _, href := range masterLinks(read) {
		if href == "/exchange-rates/new" {
			t.Error("a viewer's rates: got the form offered, want none")
		}
	}
	status(t, "a viewer's form", viewer.get("/exchange-rates/new"), http.StatusForbidden)
	posted := viewer.do(http.MethodPost, "/exchange-rates/new", fresh(viewer, url.Values{"valid_from": {"2026-05-01"}}))
	status(t, "a viewer's rate", posted, http.StatusForbidden)
	if text := b.get("/exchange-rates?from_currency=EUR").page(t).mainText(); strings.Contains(text, "2026-05-01") {
		t.Errorf("a viewer's rate: got it recorded in %q, want none", text)
	}
	status(t, "an outsider's rates", s.as(d.outsider).get("/exchange-rates"), http.StatusForbidden)
}

// TestCompaniesAgainstTheAPI: the companies against the real API: the
// tenant's companies by code, those of a status alone; company 2000 with
// its currency, its date today in its time zone and the leading ledger
// it keeps; a company that is none is not found; a person who may not
// read companies is refused; the pages call only the operations their
// inventory lists.
func TestCompaniesAgainstTheAPI(t *testing.T) {
	t.Parallel()
	s, d := masterStack(t)
	b := s.as(d.accountant)
	rec := recordCalls(t, s)
	list := b.get("/companies")
	status(t, "the companies", list, http.StatusOK)
	inventoried(t, "GET /companies", rec.take())
	holds(t, "the companies", list.page(t).mainText(), "1000", "2000", "EUR", "USD", "Active")
	masterLinked(t, "the companies", list.page(t), companyPath(d.f.DE), companyPath(d.f.US))
	holds(t, "the blocked companies", b.get("/companies?status=blocked").page(t).mainText(), "No company matches this filter.")
	rec.take()
	r := b.get(companyPath(d.f.DE))
	status(t, "the company", r, http.StatusOK)
	inventoried(t, "GET /companies/{id}", rec.take())
	p := r.page(t)
	holds(t, "the company", p.mainText(), "Company 2000", "Active", "Country DE", "Local currency EUR", "Date today", "Time zone", "0L", "Leading ledger")
	masterLinked(t, "the company", p, "/accounts?legal_entity_id="+d.f.DE.String())
	status(t, "a company that is none", b.get(companyPath(uuid.New())), http.StatusNotFound)
	viewer := s.as(d.viewer).get(companyPath(d.f.DE))
	status(t, "a viewer's company", viewer, http.StatusOK)
	holds(t, "a viewer's company", viewer.page(t).mainText(), "Company 2000", "Leading ledger")
	status(t, "an outsider's companies", s.as(d.outsider).get("/companies"), http.StatusForbidden)
	status(t, "an outsider's company", s.as(d.outsider).get(companyPath(d.f.DE)), http.StatusForbidden)
}
