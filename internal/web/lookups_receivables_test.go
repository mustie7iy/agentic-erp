package web

import (
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The customer invoice's form with its pick lists (ADR-0087; the roll-out
// to Finance, lane lf3): drawn with its lists, and sent under the
// lookup's permissions alone. The helpers are those of the lane's other
// forms' tests too (collforms_picks_test.go, customer_picks_test.go).

// picked is a pick list's entry with the id a form sends.
func picked(code, name string, id uuid.UUID) gen.LookupEntry {
	return gen.LookupEntry{Code: code, Name: name, ID: gen.NewOptUUID(id)}
}

// servePickLists serves the API's lookup from st: the lists of
// newLookupStub with those given in their place.
func servePickLists(t *testing.T, st *stubbed, lists map[string][]gen.LookupEntry) {
	t.Helper()
	c := newLookupStub(t)
	for kind, entries := range lists {
		c.lists[kind] = entries
	}
	st.routes["GET /v1/lookups/"] = c.serve()
}

// refusing counts the calls of the routes of st and refuses each: the
// records' own reads, which a person holding the lookup's permissions
// alone may not make and a form's pick lists do not need.
func refusing(st *stubbed, routes ...string) *atomic.Int32 {
	var calls atomic.Int32
	for _, route := range routes {
		st.routes[route] = func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
		}
	}
	return &calls
}

// controls holds each control of the page, by its id, against what its
// opening tag is to contain.
func controls(t *testing.T, name, body string, want map[string][]string) {
	t.Helper()
	for id, wants := range want {
		got := controlOf(t, body, id)
		for _, w := range wants {
			if !strings.Contains(got, w) {
				t.Errorf("%s, %s: got %s, want %s in it", name, id, got, w)
			}
		}
	}
}

// lacking are the permissions but those named.
func lacking(perms []string, drop ...string) []string {
	return slices.DeleteFunc(slices.Clone(perms), func(p string) bool { return slices.Contains(drop, p) })
}

// TestArInvoiceFormPickLists: on the customer invoice's form no code is
// typed from memory: the customer and a line's account are searches of
// their lookups, the currency, the payment term, a line's tax code and
// its region drop-downs read under the lookup's permissions. A person
// who holds those and no read of the partners or the accounts sends the
// form: the customer and the account picked are found through the API's
// lookup, and neither the partners nor the accounts are read. What the
// lists do not hold is said on its field, and nothing is sent.
func TestArInvoiceFormPickLists(t *testing.T) {
	t.Parallel()
	company, customer, account := uuid.New(), uuid.New(), uuid.New()
	st := arFormStub([]string{permWriteArInvoices, permReadCompanies, permLookupCodes, permLookupParties}, company)
	servePickLists(t, st, map[string][]gen.LookupEntry{
		"customer": {picked("BP1", "Desert Rose", customer), picked("BP10", "Another", uuid.New())},
		"account":  {picked("400000", "Revenue", account)}})
	own := refusing(st, "GET /v1/business-partners", "GET /v1/accounts")
	var got sentCall
	st.routes["POST /v1/customer-invoices"] = receive(&got, 201, arInvoiceJSON(uuid.New(), company, "credit_memo", "draft", ""))
	_, b, token := stubStack(t, st)

	r := b.get(ui.NewArInvoicePath + "?" + ui.FieldCompany + "=" + company.String())
	status(t, "the form", r, http.StatusOK)
	controls(t, "the form", r.body, map[string][]string{
		"arinvoice-customer":                     {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`},
		"arinvoice-currency":                     {`<select`, `data-erp-pick="list"`},
		"arinvoice-term":                         {`<select`, `data-erp-pick="list"`},
		"arinvoice-line-1-line_account":          {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#arinvoice-company"`},
		"arinvoice-line-1-line_tax_code":         {`<select`, `hx-get="/lookups/output-tax-code"`, `hx-include="#arinvoice-company"`},
		"arinvoice-line-1-line_tax_jurisdiction": {`<select`, `hx-get="/lookups/tax-jurisdiction"`},
	})
	holds(t, "the lists", r.body, `<option selected value="AED">AED UAE Dirham</option>`, `<option value="NT30">NT30 30 days net</option>`,
		`<option value="A1">A1 Output tax</option>`, `<option value="AE-DU">AE-DU</option>`)
	if strings.Contains(r.body, "P1 Input tax") || strings.Contains(r.body, `list="arinvoice-accounts"`) {
		t.Error("the form: got an input tax code offered or the chart's suggestions, want the output tax codes and the accounts' search alone")
	}

	sent := arPost(b, token, ui.NewArInvoicePath, arForm(company))
	status(t, "sent with what was picked", sent, http.StatusSeeOther)
	for _, want := range []string{`"customer_id":"` + customer.String() + `"`, `"account_id":"` + account.String() + `"`, `"tax_code":"S5"`,
		`"payment_term_code":"NT30"`, `"currency":"EUR"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("sent: got %s, want %s in it", got.body, want)
		}
	}
	byID := arForm(company)
	byID.Set("customer", customer.String())
	status(t, "a customer named by its id", arPost(b, token, ui.NewArInvoicePath, byID), http.StatusSeeOther)
	if n := own.Load(); n != 0 {
		t.Errorf("got the partners or the accounts read %d times, want none: the lookup finds what was picked", n)
	}

	got = sentCall{}
	for name, tc := range map[string]struct{ field, value, says string }{
		"a customer the list does not hold": {"customer", "BP9", "No customer has this number or a name that begins so."},
		"an account the list does not hold": {"line_account", "499999", "No account of the company's chart has this number."},
	} {
		form := arForm(company)
		form[tc.field] = []string{tc.value}
		r := arPost(b, token, ui.NewArInvoicePath, form)
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
	}
	st.routes["GET /v1/lookups/customer"] = answer(403, problemJSON(403, "identity.permission_missing"))
	status(t, "the customers' list refused", arPost(b, token, ui.NewArInvoicePath, arForm(company)), http.StatusUnprocessableEntity)
	if got.body != "" {
		t.Errorf("a field that is wrong: got %s sent, want nothing sent", got.body)
	}
}

// TestCreditNoteReasonIsSearched: a credit memo's render asks for the
// reason its credit note gives in a field that searches the reasons'
// list when it is come to, nothing read with the page; a person who may
// not read the list types the code, and the field says so.
func TestCreditNoteReasonIsSearched(t *testing.T) {
	t.Parallel()
	id, uae := uuid.New(), uuid.New()
	perms := []string{permReadReceivables, permReadEInvoices, permRenderEInvoices, permReadCompanies, permLookupCodes}
	st := arDocStub(perms, arInvoiceJSON(id, uae, "credit_memo", "posted", arPostedExtra()), `{"items":[]}`, `{"items":[]}`, uae)
	lists := refusing(st, "GET /v1/lookups/")
	_, b, _ := stubStack(t, st)
	path := ui.ArInvoicePath(id.String())
	controls(t, "the reason", b.get(path).body, map[string][]string{"arinvoice-reason-code": {`<input`, `data-erp-pick="search"`,
		`hx-get="/lookups/credit-note-reason"`, `aria-required="true"`}})
	if n := lists.Load(); n != 0 {
		t.Errorf("the page: got the pick lists read %d times, want none: the field asks when it is come to", n)
	}
	st.routes["GET /v1/me"] = answer(200, meJSON(lacking(perms, permLookupCodes)...))
	controls(t, "the reason typed", b.get(path).body, map[string][]string{"arinvoice-reason-code": {`<input`, `data-erp-pick="typed"`,
		"arinvoice-reason-code-unread"}})
}
