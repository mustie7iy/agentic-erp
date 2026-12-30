package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestDPRequestPickLists: a person who may request down payments and
// holds the lookup's two permissions, and no read of the suppliers,
// searches the supplier, chooses the currency and one of the company's
// input tax codes from drop-downs, and sends the request with what was
// picked: the supplier is found by its number through the API's lookup,
// and the suppliers' own list is not read. A supplier the list does not
// hold says so and nothing is sent.
func TestDPRequestPickLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permRequestDownPayments, permReadCompanies, permLookupCodes, permLookupParties)
	supplier := uuid.New()
	asked := pickLists(t, c.st, map[string][]gen.LookupEntry{"supplier": {{Code: "BP100001", Name: "Acme Supplies", ID: gen.NewOptUUID(supplier)}}})
	own := refusedReads(c.st, "GET /v1/business-partners")
	_, b, token := stubStack(t, c.st)
	company := c.company.String()
	r := b.get(ui.NewDPRequestPath)
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{
		"dprequest-supplier": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`},
		"dprequest-currency": {`<select`, `data-erp-pick="list"`},
		"dprequest-tax":      {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/input-tax-code"`, `hx-include="#dprequest-company"`},
	})
	holds(t, "the form", r.body, `<option selected value="CAD">CAD Canadian Dollar</option>`, `<option value="P1">P1 Input tax</option>`)
	if got, want := asked(), []string{"currency|", "input_tax_code|" + company}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %q read, want %q", got, want)
	}
	var got sentCall
	c.st.routes["POST /v1/down-payment-requests"] = receive(&got, 201, dpRequestJSON(c.open, c.company, supplier, "open", ""))
	form := func(supplier string) url.Values {
		v := formValues(b.get(ui.NewDPRequestPath).page(t).form(ui.NewDPRequestPath))
		return url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {company},
			ui.FieldDPSupplier: {supplier}, ui.FieldDPAmount: {"113.00"}, ui.FieldDPCurrency: {"CAD"}, ui.FieldDPTaxCode: {"P1"}, ui.FieldDPDue: {"2026-12-15"}}
	}
	if r := b.do(http.MethodPost, ui.NewDPRequestPath, form("BP100001")); r.status != http.StatusSeeOther {
		t.Fatalf("the request: got %d (%s), want it sent", r.status, r.page(t).mainText())
	}
	for _, want := range []string{`"supplier_id":"` + supplier.String() + `"`, `"currency":"CAD"`, `"tax_code":"P1"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the request: got %s sent, want %s in it", got.body, want)
		}
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the suppliers read %d times, want none: the lookup finds what was picked", n)
	}
	got = sentCall{}
	r = b.do(http.MethodPost, ui.NewDPRequestPath, form("BP9"))
	status(t, "a supplier the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a supplier the list does not hold", r.page(t).mainText(), "Choose an entry from the list.")
	if got.body != "" {
		t.Errorf("a supplier the list does not hold: got %s sent, want nothing sent", got.body)
	}
}

// TestProposeCurrencyIsSearched: the currency of a payment run proposed
// is a search of the currencies' lookup for a person who holds the
// lookup's permission, and no list is read with the page, which makes
// its six reads already; without the permission it is typed, the field
// saying so.
func TestProposeCurrencyIsSearched(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":              answer(200, meJSON(permReadRuns, permProposeRuns, permReadCompanies, permLookupCodes)),
		"GET /v1/legal-entities":  answer(200, stubCompanyJSON(company)),
		"GET /v1/legal-entities/": answer(200, `{"legal_entity_id":"`+company.String()+`","date":"2026-12-01","time_zone":"Asia/Dubai"}`),
		"GET /v1/payment-runs":    answer(200, `{"items":[]}`),
		"GET /v1/principal-names": answer(200, `{"items":[]}`),
	}}
	asked := kindsAsked(t, st)
	_, b, _ := stubStack(t, st)
	r := b.get("/payments")
	status(t, "the runs", r, http.StatusOK)
	wantPicks(t, "the runs", r.body, map[string][]string{
		"propose-currency": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/currency"`, `list="propose-currency-list"`, `name="currency"`}})
	if got := asked(); len(got) != 0 {
		t.Errorf("the runs: got the lists %q read with the page, want none: the currency is searched", got)
	}
	st.mu.Lock()
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadRuns, permProposeRuns, permReadCompanies))
	st.mu.Unlock()
	typed := controlOf(t, b.get("/payments").body, "propose-currency")
	if !strings.Contains(typed, `data-erp-pick="typed"`) || strings.Contains(typed, "hx-get") || !strings.Contains(typed, "propose-currency-unread") {
		t.Errorf("the currencies not readable: got %s, want a typed field described by the hint", typed)
	}
}

// TestNewPartnerPickLists: a new supplier's and a new customer's form
// list the countries and the languages the workspace ships (the
// languages those of two letters, which is what a partner's language
// is) and the tenant's payment terms, and search the reconciliation
// account in the company chosen. A person who holds the lookup's
// permission and no read of the accounts sends the form with what was
// picked: the account is found by its number through the API's lookup,
// and the accounts' own list is not read. An account the list does not
// hold says so and nothing is sent. Without the lookup's permission the
// payment term and the account are typed, the countries still listed.
func TestNewPartnerPickLists(t *testing.T) {
	t.Parallel()
	created, company, account := uuid.New(), uuid.New(), uuid.New()
	var got sentCall
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                 answer(200, meJSON(permCreateSuppliers, permReadCompanies, permLookupCodes)),
		"GET /v1/legal-entities":     answer(200, stubCompanyJSON(company)),
		"POST /v1/business-partners": receive(&got, 201, supplierJSON(created, "pending", "")),
	}}
	asked := pickLists(t, st, map[string][]gen.LookupEntry{"account": {{Code: "211000", Name: "Payables", ID: gen.NewOptUUID(account)}}})
	own := refusedReads(st, "GET /v1/accounts")
	_, b, token := stubStack(t, st)
	forms := map[string]struct {
		path   string
		values func(string, uuid.UUID) url.Values
		sent   string
	}{
		"the supplier's": {"/suppliers/new", supplierValues, `"supplier_companies":[{"legal_entity_id":"` + company.String() + `","reconciliation_account_id":"` + account.String() + `","payment_term_code":"NT30"}]`},
		"the customer's": {"/customers/new", customerValues, `"customer_companies":[{"legal_entity_id":"` + company.String() + `","reconciliation_account_id":"` + account.String() + `","payment_term_code":"NT30"}]`},
	}
	for name, tc := range forms {
		r := b.get(tc.path)
		status(t, name, r, http.StatusOK)
		wantPicks(t, name, r.body, map[string][]string{
			"supplier-country_code":           {`<select`, `data-erp-pick="list"`, `aria-required="true"`},
			"supplier-language":               {`<select`, `data-erp-pick="list"`},
			"supplier-payment_term_code":      {`<select`, `data-erp-pick="list"`},
			"supplier-reconciliation_account": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#supplier-legal_entity_id"`},
			"supplier-tax_scheme":             {`<input`, `list="partner-tax-schemes"`}, // typed, the schemes in use suggested (lane lks)
		})
		if tag := controlOf(t, r.body, "supplier-tax_scheme"); strings.Contains(tag, "data-erp-pick") {
			t.Errorf("%s form: got the scheme %s, want a typed field: its list waits for the schemes of each country", name, tag)
		}
		holds(t, name, r.body, `<option value="AE">AE United Arab Emirates</option>`, `<option value="fr">fr French</option>`,
			`<option value="NT30">NT30 30 days net</option>`,
			`id="partner-tax-schemes"`, `value="AE_TRN"`)
		if strings.Contains(r.body, `<option value="fil">`) {
			t.Errorf("%s form: got a language of three letters offered, want those of two: a partner's language is one", name)
		}
		if got, want := asked(), []string{"payment_term|", "tax_number_scheme|"}; !slices.Equal(got, want) {
			t.Errorf("%s form: got the lists %q read, want %q", name, got, want)
		}
		v := tc.values(token, company)
		v.Set(ui.FieldSupplierAccount, "211000")
		v.Set(ui.FieldSupplierTerm, "NT30")
		got = sentCall{}
		if r := b.do(http.MethodPost, tc.path, v); r.status != http.StatusSeeOther {
			t.Fatalf("%s form: got %d (%s), want it sent", name, r.status, r.page(t).mainText())
		}
		if !strings.Contains(got.body, tc.sent) || !strings.Contains(got.body, `"country_code":"AE"`) || !strings.Contains(got.body, `"language":"en"`) {
			t.Errorf("%s form: got %s sent, want %s in it", name, got.body, tc.sent)
		}
		got = sentCall{}
		v.Set(ui.FieldSupplierAccount, "999999")
		r = b.do(http.MethodPost, tc.path, v)
		status(t, name+", an account the list does not hold", r, http.StatusUnprocessableEntity)
		if got.body != "" {
			t.Errorf("%s form, an account the list does not hold: got %s sent, want nothing sent", name, got.body)
		}
		if chosen := formValues(r.page(t).form(tc.path)); chosen.Get(ui.FieldSupplierCountry) != "AE" || chosen.Get(ui.FieldSupplierTerm) != "NT30" {
			t.Errorf("%s form sent back: got %v, want the country and the payment term picked still chosen", name, chosen)
		}
		asked()
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the accounts read %d times, want none: the lookup finds what was picked", n)
	}
	st.mu.Lock()
	st.routes["GET /v1/me"] = answer(200, meJSON(permCreateSuppliers, permReadCompanies))
	st.mu.Unlock()
	body := b.get("/suppliers/new").body
	for _, id := range []string{"supplier-payment_term_code", "supplier-reconciliation_account"} {
		if got := controlOf(t, body, id); !strings.Contains(got, `data-erp-pick="typed"`) || !strings.Contains(got, id+"-unread") {
			t.Errorf("lists not readable, %s: got %s, want a typed field described by the hint", id, got)
		}
	}
	if got := controlOf(t, body, "supplier-country_code"); !strings.Contains(got, `<select`) {
		t.Errorf("lists not readable: got the country %s, want its drop-down: the workspace ships the countries", got)
	}
}
