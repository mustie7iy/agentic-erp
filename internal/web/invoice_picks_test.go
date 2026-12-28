package web

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// pickLists serves the API's pick lists on st with the entries of the
// kinds given besides the lookup stub's own, and tells the kinds asked
// for so far, each with its company, sorted.
func pickLists(t *testing.T, st *stubbed, more map[string][]gen.LookupEntry) func() []string {
	t.Helper()
	lists := newLookupStub(t)
	for kind, entries := range more {
		lists.lists[kind] = entries
	}
	asked := kindsAsked(t, st)
	inner := st.routes["GET /v1/lookups/"]
	st.mu.Lock()
	st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		if _, own := more[strings.TrimPrefix(r.URL.Path, "/v1/lookups/")]; own {
			lists.serve()(w, r)
			return
		}
		inner(w, r)
	}
	st.mu.Unlock()
	return asked
}

// refusedReads answers the routes 403 and counts the calls: the
// records' own reads of a person who holds the lookup's permissions
// alone.
func refusedReads(st *stubbed, routes ...string) *atomic.Int32 {
	var calls atomic.Int32
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, route := range routes {
		st.routes[route] = func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			answer(403, problemJSON(403, "identity.permission_missing"))(w, r)
		}
	}
	return &calls
}

// TestNewInvoicePickLists: a person who may enter invoices and holds
// the lookup's two permissions, and no read of the suppliers, the
// accounts or the cost centers, is offered every code of the form from
// a list (the supplier, the account and the cost center searched, the
// currency, the unit and the company's input tax codes drop-downs) and
// sends the invoice with what was picked: the supplier, the account and
// the cost center are found by their codes through the API's lookup,
// and none of the records' own lists is read. A code the list does not
// hold says so on its field and nothing is sent. Without the parties'
// permission the supplier is typed, the field saying so.
func TestNewInvoicePickLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permCaptureInvoices, permReadCompanies, permLookupCodes, permLookupParties)
	supplier, account, center := uuid.New(), uuid.New(), uuid.New()
	asked := pickLists(t, c.st, map[string][]gen.LookupEntry{
		"supplier":    {{Code: "BP100001", Name: "Acme Supplies", ID: gen.NewOptUUID(supplier)}},
		"account":     {{Code: "6420", Name: "Office supplies", ID: gen.NewOptUUID(account)}},
		"cost_center": {{Code: "SALES", Name: "Sales", ID: gen.NewOptUUID(center)}},
	})
	own := refusedReads(c.st, "GET /v1/business-partners", "GET /v1/accounts", "GET /v1/cost-centers")
	_, b, token := stubStack(t, c.st)
	company := c.company.String()
	r := b.get(ui.NewInvoicePath + "?" + ui.FieldCompany + "=" + company)
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{
		"newinvoice-supplier":         {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/supplier"`},
		"newinvoice-currency":         {`<select`, `data-erp-pick="list"`},
		"newinvoice-item_unit":        {`<select`, `data-erp-pick="list"`},
		"newinvoice-item_tax_code":    {`<select`, `data-erp-pick="list"`, `hx-get="/lookups/input-tax-code"`, `hx-include="#newinvoice-company"`},
		"newinvoice-item_account":     {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account"`, `hx-include="#newinvoice-company"`},
		"newinvoice-item_cost_center": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center"`, `hx-include="#newinvoice-company"`},
	})
	holds(t, "the form", r.body, `<option selected value="CAD">CAD Canadian Dollar</option>`, `<option value="EA">EA Each</option>`,
		`<option value="P1">P1 Input tax</option>`)
	if strings.Contains(r.body, "A1 Output tax") {
		t.Error("the tax codes: got an output tax code offered, want the input tax codes alone")
	}
	if got, want := asked(), []string{"currency|", "input_tax_code|" + company, "unit_of_measure|"}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %q read, want %q", got, want)
	}
	var got sentCall
	invoice := uuid.New()
	c.st.routes["POST /v1/supplier-invoices"] = receive(&got, 201, invoiceJSON(invoice))
	form := func(change url.Values) url.Values {
		v := formValues(b.get(ui.NewInvoicePath).page(t).form(ui.NewInvoicePath))
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {company},
			ui.FieldNewInvKind: {"invoice"}, ui.FieldNewInvSupplier: {"bp100001"}, ui.FieldNewInvReference: {"INV-9"}, ui.FieldNewInvDate: {"2026-12-01"},
			ui.FieldNewInvCurrency: {"CAD"}, ui.FieldNewInvGross: {"113.00"}, ui.FieldNewInvTax: {"13.00"}, ui.FieldNewInvQuantity: {"10"},
			ui.FieldNewInvUnit: {"EA"}, ui.FieldNewInvAmount: {"100.00"}, ui.FieldNewInvTaxCode: {"P1"}, ui.FieldNewInvAccount: {"6420"},
			ui.FieldNewInvCenter: {"SALES"}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	if r := b.do(http.MethodPost, ui.NewInvoicePath, form(nil)); r.status != http.StatusSeeOther || r.location() != invoicePath(invoice)+"?done=entered" {
		t.Fatalf("the invoice: got %d to %q (%s), want it entered", r.status, r.location(), r.page(t).mainText())
	}
	for _, want := range []string{`"supplier_id":"` + supplier.String() + `"`, `"account_id":"` + account.String() + `"`,
		`"cost_center_id":"` + center.String() + `"`, `"tax_code":"P1"`, `"unit":"EA"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the invoice: got %s sent, want %s in it", got.body, want)
		}
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the suppliers, the accounts or the cost centers read %d times, want none: the lookup finds what was picked", n)
	}
	got = sentCall{}
	for name, tc := range map[string]struct {
		change url.Values
		says   string
	}{
		"a supplier the list does not hold":    {url.Values{ui.FieldNewInvSupplier: {"BP9"}}, "No supplier has this number or a name that begins so."},
		"an account the list does not hold":    {url.Values{ui.FieldNewInvAccount: {"9999"}}, "account"},
		"a cost center the list does not hold": {url.Values{ui.FieldNewInvCenter: {"NOPE"}}, "No cost center of the company has this code."},
	} {
		r := b.do(http.MethodPost, ui.NewInvoicePath, form(tc.change))
		status(t, name, r, http.StatusUnprocessableEntity)
		holds(t, name, r.page(t).mainText(), tc.says)
	}
	if got.body != "" {
		t.Errorf("a field that is wrong: got %s sent, want nothing sent", got.body)
	}
	c.st.routes["GET /v1/me"] = answer(200, meJSON(permCaptureInvoices, permReadCompanies, permLookupCodes))
	typed := controlOf(t, b.get(ui.NewInvoicePath).body, "newinvoice-supplier")
	if !strings.Contains(typed, `data-erp-pick="typed"`) || !strings.Contains(typed, "newinvoice-supplier-unread") || strings.Contains(typed, "hx-get") {
		t.Errorf("suppliers not readable: got %s, want a typed field described by the hint", typed)
	}
}

// parkedInvoiceJSON is a parked invoice of the company, on no order,
// with one line that names no account.
func parkedInvoiceJSON(id, company uuid.UUID) string {
	u := uuid.NewString
	return fmt.Sprintf(`{"id":%q,"version":3,"created_at":"2026-10-22T10:00:00Z","created_by":%q,"updated_at":"2026-10-22T10:00:00Z",
		"document_number":"SI9","legal_entity_id":%q,"supplier_id":%q,"supplier_reference":"R-9","invoice_date":"2026-03-10",
		"gross_amount":{"amount":"1.00","currency":"CAD"},"tax_amount":{"amount":"0.00","currency":"CAD"},"kind":"invoice","status":"parked",
		"source":"manual","items":[{"quantity":{"value":"1","unit":"EA"},"amount":{"amount":"1.00","currency":"CAD"}}],"extensions":{},
		"documentary_warnings":[]}`, id, u(), company, u())
}

// TestInvoiceEditPickLists: a parked invoice's change offers each line's
// unit and tax code as drop-downs of the units and of the company's
// input tax codes, and its account, cost center and profit center as
// searches of the invoice's company. A person who holds the lookup's
// permission and no read of the accounts or the centers sends the change
// with what was picked: the ids are found through the API's lookup,
// although the records' own lists refuse the person. A code the list
// does not hold says so on the line and nothing is sent.
func TestInvoiceEditPickLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permReadInvoices, permCaptureInvoices, permReadCompanies, permLookupCodes)
	id, account, center, profit := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	asked := pickLists(t, c.st, map[string][]gen.LookupEntry{
		"account":       {{Code: "6420", Name: "Office supplies", ID: gen.NewOptUUID(account)}},
		"cost_center":   {{Code: "SALES", Name: "Sales", ID: gen.NewOptUUID(center)}},
		"profit_center": {{Code: "PC1", Name: "Retail", ID: gen.NewOptUUID(profit)}},
	})
	refusedReads(c.st, "GET /v1/accounts", "GET /v1/cost-centers", "GET /v1/profit-centers")
	c.st.routes["GET /v1/supplier-invoices/"] = tagged(`"3"`, parkedInvoiceJSON(id, c.company))
	var got sentCall
	c.st.routes["PATCH /v1/supplier-invoices/"] = receive(&got, 200, parkedInvoiceJSON(id, c.company))
	_, b, _ := stubStack(t, c.st)
	company := c.company.String()
	r := b.get(editPath(id))
	status(t, "the form", r, http.StatusOK)
	wantPicks(t, "the form", r.body, map[string][]string{
		"item-1-item_unit":          {`<select`, `data-erp-pick="list"`},
		"item-1-item_tax_code":      {`<select`, `data-erp-pick="list"`},
		"item-1-item_account":       {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/account?legal_entity_id=` + company + `"`},
		"item-1-item_cost_center":   {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/cost-center?legal_entity_id=` + company + `"`},
		"item-1-item_profit_center": {`<input`, `data-erp-pick="search"`, `hx-get="/lookups/profit-center?legal_entity_id=` + company + `"`},
	})
	holds(t, "the form", r.body, `<option selected value="EA">EA Each</option>`, `<option value="KG">KG Kilogram</option>`,
		`<option value="P1">P1 Input tax</option>`)
	if got, want := asked(), []string{"input_tax_code|" + company, "unit_of_measure|"}; !slices.Equal(got, want) {
		t.Errorf("the form: got the lists %q read, want %q", got, want)
	}
	send := func(change url.Values) response {
		return b.do(http.MethodPost, editPath(id), editForm(t, b, id, change))
	}
	if r := send(url.Values{ui.FieldItemAccount: {"6420"}, ui.FieldItemCostCenter: {"SALES"}, ui.FieldItemTaxCode: {"P1"}, ui.FieldItemUnit: {"KG"}}); r.status != http.StatusSeeOther {
		t.Fatalf("the change: got %d (%s), want it sent", r.status, r.page(t).mainText())
	}
	for _, want := range []string{`"account_id":"` + account.String() + `"`, `"cost_center_id":"` + center.String() + `"`, `"tax_code":"P1"`, `"unit":"KG"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("the change: got %s sent, want %s in it", got.body, want)
		}
	}
	got = sentCall{}
	if r := send(url.Values{ui.FieldItemAccount: {"6420"}, ui.FieldItemProfit: {"PC1"}}); r.status != http.StatusSeeOther ||
		!strings.Contains(got.body, `"profit_center_id":"`+profit.String()+`"`) {
		t.Errorf("a profit center picked: got %d and %s sent, want its id in it", r.status, got.body)
	}
	got = sentCall{}
	for name, change := range map[string]url.Values{
		"an account the list does not hold":       {ui.FieldItemAccount: {"9999"}},
		"a cost center the list does not hold":    {ui.FieldItemAccount: {"6420"}, ui.FieldItemCostCenter: {"NOPE"}},
		"a profit center the list does not hold":  {ui.FieldItemAccount: {"6420"}, ui.FieldItemProfit: {"NOPE"}},
		"the accounts' list refused by the API":   nil,
		"a line's codes typed in small letters":   {ui.FieldItemAccount: {"6420"}, ui.FieldItemCostCenter: {"sales"}},
		"a line's unit the list no longer offers": {ui.FieldItemAccount: {"6420"}, ui.FieldItemUnit: {"BOX"}},
	} {
		switch name {
		case "the accounts' list refused by the API":
			c.st.mu.Lock()
			c.st.routes["GET /v1/lookups/account"] = answer(403, problemJSON(403, "identity.permission_missing"))
			c.st.mu.Unlock()
			status(t, name, send(url.Values{ui.FieldItemAccount: {"6420"}}), http.StatusUnprocessableEntity)
			c.st.mu.Lock()
			delete(c.st.routes, "GET /v1/lookups/account")
			c.st.mu.Unlock()
		case "a line's codes typed in small letters", "a line's unit the list no longer offers":
			got = sentCall{}
			status(t, name, send(change), http.StatusSeeOther)
			if got.body == "" {
				t.Errorf("%s: got nothing sent, want the change sent: the API says what it does not take", name)
			}
			got = sentCall{}
		default:
			status(t, name, send(change), http.StatusUnprocessableEntity)
		}
	}
	if got.body != "" {
		t.Errorf("a code the list does not hold: got %s sent, want nothing sent", got.body)
	}
}
