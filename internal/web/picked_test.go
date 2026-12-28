package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// notListed is what a search picker says of what is no entry of its list.
const notListed = "Choose an entry from the list."

// TestPickedEntry: the one rule of every search picker (product owner
// 2026-12-28). What a field holds is an entry of its list, read with
// the company and the kind the list was filled from, whatever the case
// it was typed in; anything else is refused with the picker's sentence:
// a code the list does not hold, another company's, an empty or an
// overlong one, and on a form an entry no longer chosen anew, which a
// filter still finds. A list the API refuses or fails says that. A
// person who may not read the list, and a kind that has none, is not
// held to it: the typed fallback stays.
func TestPickedEntry(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	id, old := uuid.New(), uuid.New()
	c.lists["employee"] = []gen.LookupEntry{picked("BP200", "Sam Sales", id),
		{Code: "BP300", Name: "Left Long Ago", ID: gen.NewOptUUID(old), Inactive: gen.NewOptBool(true)}, entry("BP400", "No id")}
	var mu sync.Mutex
	var companies []string
	c.st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		companies = append(companies, r.URL.Query().Get("legal_entity_id"))
		mu.Unlock()
		c.serve()(w, r)
	}
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permLookupCodes: true, permLookupParties: true}}
	for name, tc := range map[string]struct {
		m      me
		kind   string
		code   string
		filter bool
		picks  bool
		why    i18n.Key
		id     uuid.UUID
	}{
		"an entry of the list":                   {all, ui.LookupEmployee, "bp200", false, true, "", id},
		"what the list does not hold":            {all, ui.LookupEmployee, "BP2", false, true, i18n.DSPickNotListed, uuid.Nil},
		"nothing":                                {all, ui.LookupEmployee, "", false, true, i18n.DSPickNotListed, uuid.Nil},
		"longer than any code":                   {all, ui.LookupEmployee, strings.Repeat("X", lookupLongestCode+1), false, true, i18n.DSPickNotListed, uuid.Nil},
		"an inactive entry on a form":            {all, ui.LookupEmployee, "BP300", false, true, i18n.DSPickNotListed, uuid.Nil},
		"an inactive entry in a filter":          {all, ui.LookupEmployee, "BP300", true, true, "", old},
		"a code of a list of codes":              {all, ui.LookupCurrency, "eur", false, true, "", uuid.Nil},
		"a shipped list's entry":                 {all, ui.LookupCountry, "ae", false, true, "", uuid.Nil},
		"what a shipped list does not hold":      {me{}, ui.LookupCountry, "ZZ", false, true, i18n.DSPickNotListed, uuid.Nil},
		"a person who may not read the list":     {me{}, ui.LookupEmployee, "anything", false, false, "", uuid.Nil},
		"a kind the workspace lists nowhere":     {all, "no-such-list", "anything", false, false, "", uuid.Nil},
		"a person who may read codes, a party's": {me{permissions: map[string]bool{permLookupCodes: true}}, ui.LookupEmployee, "BP200", false, false, "", uuid.Nil},
	} {
		e, picks, why := s.srv.pickedEntry(ctx, tc.m, tc.kind, c.company, tc.code, tc.filter)
		if picks != tc.picks || why != tc.why || e.ID.Or(uuid.Nil) != tc.id {
			t.Errorf("%s: got picks %t, why %q, id %s, want %t, %q, %s", name, picks, why, e.ID.Or(uuid.Nil), tc.picks, tc.why, tc.id)
		}
	}
	mu.Lock()
	for _, got := range companies {
		if got != c.company.String() {
			t.Errorf("the list read: got it asked for company %q, want the form's %s", got, c.company)
		}
	}
	mu.Unlock()

	find, picks := s.srv.pickedFinder(ctx, all, ui.LookupEmployee, c.company)
	if !picks {
		t.Fatal("the finder: got none for a person who reads the list")
	}
	for name, tc := range map[string]struct {
		code  string
		known bool
		why   i18n.Key
	}{"picked": {"BP200", true, ""}, "an entry without an id": {"BP400", false, i18n.DSPickNotListed}, "inactive": {"BP300", false, i18n.DSPickNotListed}} {
		if _, known, why := find(tc.code); known != tc.known || why != tc.why {
			t.Errorf("the finder, %s: got known %t, why %q, want %t, %q", name, known, why, tc.known, tc.why)
		}
	}
	if _, picks := s.srv.pickedFinder(ctx, all, ui.LookupCountry, uuid.Nil); picks {
		t.Error("the finder of a shipped list: got one, want none: its entries have no ids")
	}
	if why := s.srv.pickedCode(ctx, all, ui.LookupCurrency, uuid.Nil, "XXX", false); why != i18n.DSPickNotListed {
		t.Errorf("a currency the list does not hold: got %q, want the picker's sentence", why)
	}
	c.st.mu.Lock()
	c.st.routes["GET /v1/lookups/"] = answer(403, problemJSON(403, "identity.permission_missing"))
	c.st.mu.Unlock()
	if _, _, why := s.srv.pickedEntry(ctx, all, ui.LookupEmployee, uuid.Nil, "BP200", false); why != i18n.EntryLookupRefused {
		t.Errorf("the list refused: got %q, want that said", why)
	}
	c.st.mu.Lock()
	c.st.routes["GET /v1/lookups/"] = rfqUnavailable
	c.st.mu.Unlock()
	if _, _, why := s.srv.pickedEntry(ctx, all, ui.LookupEmployee, uuid.Nil, "BP200", false); why != i18n.EntryLookupFailed {
		t.Errorf("the list not read: got %q, want that said", why)
	}
}

// TestExpenseFormIsNoFreeText: the product owner's case. The employees
// are searched in the form's company, and a partner the company's list
// does not hold, typed into the field, is refused there and nothing is
// sent; so is a line's own currency that is no entry of the currencies.
// A partner the API still refuses is refused with its real reason, not
// "blocked for posting" for whatever was wrong.
func TestExpenseFormIsNoFreeText(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permWriteExpenses, permSubmitExpenses, permReadCompanies, permLookupCodes, permLookupParties)
	lists := newLookupStub(t)
	employee, elsewhere := uuid.New(), uuid.New()
	var mu sync.Mutex
	var asked []string
	c.st.routes["GET /v1/lookups/"] = func(w http.ResponseWriter, r *http.Request) {
		kind, company := strings.TrimPrefix(r.URL.Path, "/v1/lookups/"), r.URL.Query().Get("legal_entity_id")
		mu.Lock()
		asked = append(asked, kind+"|"+company)
		// A partner set up in another company alone: the tenant's list holds it, the company's does not.
		lists.lists["employee"] = []gen.LookupEntry{picked("BP00000019", "Ben Buyer", employee)}
		if company == "" {
			lists.lists["employee"] = append(lists.lists["employee"], picked("BP00000013", "Elsewhere", elsewhere))
		}
		serve := lists.serve()
		serve(w, r)
		mu.Unlock()
	}
	_, b, token := stubStack(t, c.st)
	page := b.get(ui.NewExpensePath + "?" + ui.FieldCompany + "=" + c.company.String())
	controls(t, "the form", page.body, map[string][]string{"expense-employee": {`data-erp-pick="search"`, `hx-get="/lookups/employee"`, `hx-include="#expense-company"`}})
	form := func(change url.Values) url.Values {
		v := formValues(b.get(ui.NewExpensePath).page(t).form(ui.NewExpensePath))
		out := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {v.Get(ui.FieldIdempotency)}, ui.FieldCompany: {c.company.String()},
			ui.FieldExpEmployee: {"BP00000019"}, ui.FieldExpCurrency: {"CAD"}, ui.FieldExpLineDate: {"2026-11-24"}, ui.FieldExpLineType: {"TRAVEL"},
			ui.FieldExpLineAmount: {"84.00"}, ui.FieldExpLineText: {"Train"}}
		for k, val := range change {
			out[k] = val
		}
		return out
	}
	var got sentCall
	c.st.routes["POST /v1/expense-reports"] = receive(&got, 201, expenseJSON(c.report, c.company, "entered"))
	for name, change := range map[string]url.Values{
		"a partner of another company":         {ui.FieldExpEmployee: {"BP00000013"}},
		"a line's currency the list lacks":     {ui.FieldExpLineCurrency: {"XXX"}},
		"a line's currency that is no code":    {ui.FieldExpLineCurrency: {"euro"}},
		"words typed where an employee stands": {ui.FieldExpEmployee: {"somebody"}},
	} {
		got = sentCall{}
		r := b.do(http.MethodPost, ui.NewExpensePath, form(change))
		status(t, name, r, http.StatusUnprocessableEntity)
		if got.body != "" {
			t.Errorf("%s: got %s sent, want nothing sent to the API", name, got.body)
		}
		if name != "a line's currency that is no code" {
			holds(t, name, r.page(t).mainText(), notListed)
		}
	}
	mu.Lock()
	if want := "employee|" + c.company.String(); !strings.Contains(strings.Join(asked, " "), want) {
		t.Errorf("the employee typed: got the lists %q read, want %s: the form's own company", asked, want)
	}
	mu.Unlock()
	r := b.do(http.MethodPost, ui.NewExpensePath, form(url.Values{ui.FieldExpLineCurrency: {"eur"}}))
	status(t, "what the lists hold", r, http.StatusSeeOther)
	for _, want := range []string{`"employee_id":"` + employee.String() + `"`, `"currency":"EUR"`} {
		if !strings.Contains(got.body, want) {
			t.Errorf("what the lists hold: got %s sent, want %s in it", got.body, want)
		}
	}

	c.st.routes["POST /v1/expense-reports"] = answer(422, `{"type":"about:blank","title":"Stubbed","status":422,"code":"payables.supplier_not_usable",
		"detail":"The employee cannot be paid: the supplier is not set up in this legal entity."}`)
	r = b.do(http.MethodPost, ui.NewExpensePath, form(nil))
	status(t, "refused by the API", r, http.StatusUnprocessableEntity)
	text := r.page(t).mainText()
	holds(t, "refused by the API", text, "The expense report was not entered", "This business partner is not set up as a supplier in this company.")
	if strings.Contains(text, "blocked for posting") {
		t.Errorf("refused by the API: got %q, want no word of a block: nothing is blocked", text)
	}
}

// TestNotUsableReason: a partner that cannot be named is refused with
// the reason the API's detail gives, in the role's own sentence, for
// each of the codes that flatten the four reasons; a detail that states
// none of them, and any other code, keep the screen's sentence.
func TestNotUsableReason(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		code, detail string
		want         i18n.Key
	}{
		"a supplier not active":             {"payables.supplier_not_usable", "The supplier cannot be posted: the business partner is pending.", i18n.ProblemSupplierInactive},
		"no supplier":                       {"payables.supplier_not_usable", "The employee cannot be paid: the business partner is not a supplier.", i18n.ProblemSupplierNoRole},
		"no supplier role, the ledger's":    {"payables.supplier_not_usable", "the business partner does not have the supplier role", i18n.ProblemSupplierNoRole},
		"a supplier not set up":             {"procurement.supplier_not_usable", "the supplier is not set up in this legal entity", i18n.ProblemSupplierNotSetUp},
		"a supplier blocked":                {"procurement.supplier_not_usable", "the supplier is blocked for posting in this legal entity", i18n.ProblemSupplierNoPost},
		"a lessor not set up":               {"leases.lessor_not_usable", "The lessor cannot be used: the supplier is not set up in this legal entity.", i18n.ProblemSupplierNotSetUp},
		"a customer not active":             {"sales.customer_not_usable", "The customer cannot be sold to: the business partner is blocked.", i18n.ProblemCustomerInactive},
		"no customer":                       {"receivables.customer_not_usable", "The customer cannot be invoiced: the business partner is not a customer.", i18n.ProblemCustomerNoRole},
		"a customer not set up":             {"receivables.customer_not_usable", "The customer cannot be invoiced: the customer is not set up in this legal entity.", i18n.ProblemCustomerNotSetUp},
		"a customer blocked":                {"sales.customer_not_usable", "The payer BP7 cannot be named: the customer is blocked for posting in this legal entity.", i18n.ProblemCustomerNoPost},
		"a detail that states none":         {"payables.supplier_not_usable", "Something else.", ""},
		"no detail":                         {"payables.supplier_not_usable", "", ""},
		"another code with the same detail": {"payables.invalid_status", "the supplier is not set up in this legal entity", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prob := gen.Problem{Code: tc.code}
			if tc.detail != "" {
				prob.Detail = gen.NewOptString(tc.detail)
			}
			got, ok := notUsableReason(prob)
			if got != tc.want || ok != (tc.want != "") {
				t.Errorf("got %q (%t), want %q", got, ok, tc.want)
			}
			screen := map[string]i18n.Key{tc.code: i18n.POProblemSupplier}
			if r := explainIn(screen, i18n.RefusalTitle, prob, me{}); r.Message != cmpOr(tc.want, i18n.POProblemSupplier) {
				t.Errorf("explained: got %q, want the reason, else the screen's sentence", r.Message)
			}
		})
	}
}

// cmpOr is the key, else the other.
func cmpOr(k, other i18n.Key) i18n.Key {
	if k != "" {
		return k
	}
	return other
}

// TestCodePickersAreNoFreeText: the search pickers whose forms send the
// code itself hold it to their list as well: a payment run's currency
// and a credit note's reason that are no entries are refused at their
// fields and nothing is sent; an entry is sent.
func TestCodePickersAreNoFreeText(t *testing.T) {
	t.Parallel()
	t.Run("a payment run's currency", func(t *testing.T) {
		t.Parallel()
		company := uuid.New()
		var got sentCall
		st := &stubbed{routes: map[string]http.HandlerFunc{
			"GET /v1/me":                    answer(200, meJSON(permReadRuns, permProposeRuns, permReadCompanies, permLookupCodes)),
			"GET /v1/legal-entities":        answer(200, stubCompanyJSON(company)),
			"GET /v1/legal-entities/":       answer(200, `{"legal_entity_id":"`+company.String()+`","date":"2026-12-01","time_zone":"Asia/Dubai"}`),
			"GET /v1/payment-runs":          answer(200, `{"items":[]}`),
			"GET /v1/principal-names":       answer(200, `{"items":[]}`),
			"POST /v1/payment-runs:propose": receive(&got, 202, operationJSON(uuid.New(), "payments.propose", "queued", "null", "")),
		}}
		servePickLists(t, st, nil)
		_, b, token := stubStack(t, st)
		propose := func(currency string) response {
			return b.do(http.MethodPost, "/payments/propose", url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()},
				ui.FieldCompany: {company.String()}, ui.FieldCurrency: {currency}, ui.FieldRunDate: {"2026-12-01"}, ui.FieldDueBy: {"2026-12-15"}})
		}
		r := propose("XXX")
		status(t, "no entry", r, http.StatusUnprocessableEntity)
		holds(t, "no entry", r.page(t).mainText(), notListed)
		if got.body != "" {
			t.Errorf("no entry: got %s sent, want nothing sent", got.body)
		}
		status(t, "an entry", propose("EUR"), http.StatusSeeOther)
		if !strings.Contains(got.body, `"currency":"EUR"`) {
			t.Errorf("an entry: got %s sent, want the currency in it", got.body)
		}
	})
	t.Run("a credit note's reason", func(t *testing.T) {
		t.Parallel()
		id, uae := uuid.New(), uuid.New()
		perms := []string{permReadReceivables, permReadEInvoices, permRenderEInvoices, permReadCompanies, permLookupCodes}
		st := arDocStub(perms, arInvoiceJSON(id, uae, "credit_memo", "posted", arPostedExtra()), `{"items":[]}`, `{"items":[]}`, uae)
		servePickLists(t, st, nil)
		var got sentCall
		st.routes["POST /v1/outgoing-e-invoices"] = receive(&got, 201, eInvoiceJSON(uuid.New(), id, "valid", ""))
		_, b, token := stubStack(t, st)
		render := func(code string) response {
			return arPost(b, token, ui.ArInvoiceActionPath(id.String(), ui.ArInvoiceEInvoice),
				url.Values{ui.FieldArInvoiceReasonCode: {code}, ui.FieldArInvoiceReasonText: {"Goods returned"}})
		}
		r := render("ZZ")
		status(t, "no entry", r, http.StatusUnprocessableEntity)
		holds(t, "no entry", r.page(t).mainText(), notListed)
		if got.body != "" {
			t.Errorf("no entry: got %s sent, want nothing sent", got.body)
		}
		status(t, "an entry", render("VD"), http.StatusSeeOther)
		if !strings.Contains(got.body, `"code":"VD"`) {
			t.Errorf("an entry: got %s sent, want the reason in it", got.body)
		}
	})
}

// TestFilterFindsAnInactiveEntry: a filter's search picker finds a
// customer no longer chosen anew, whose statement still exists; a form
// refuses the same customer.
func TestFilterFindsAnInactiveEntry(t *testing.T) {
	t.Parallel()
	company, customer := uuid.New(), uuid.New()
	st := receivablesStub(company, customer)
	st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables, permReadCompanies, permReadEntries, permLookupCodes, permLookupParties))
	servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {{Code: "BP100042", Name: "Northwind Traders", ID: gen.NewOptUUID(customer),
		Inactive: gen.NewOptBool(true)}}})
	refusing(st, "GET /v1/business-partners")
	var mu sync.Mutex
	var asked string
	statement := st.routes["GET /v1/customer-account-statement"]
	st.routes["GET /v1/customer-account-statement"] = func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = r.URL.Query().Get("customer_id")
		mu.Unlock()
		statement(w, r)
	}
	s, b, _ := stubStack(t, st)
	status(t, "the statement", b.get(ui.ReceivablesStatementPath+"?"+ui.ReceivablesCustomer+"=BP100042"), http.StatusOK)
	mu.Lock()
	if asked != customer.String() {
		t.Errorf("the statement: got it read for %q, want the inactive customer's %s", asked, customer)
	}
	mu.Unlock()
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	all := me{permissions: map[string]bool{permLookupCodes: true, permLookupParties: true}}
	if _, why := s.srv.customerID(ctx, all, "BP100042"); why != i18n.DSPickNotListed {
		t.Errorf("a form: got %q, want the inactive customer refused with the picker's sentence", why)
	}
}

// TestPartnerChangeFormsPick: a partner's change forms list the
// countries and the languages the workspace ships (product owner
// 2026-12-27): a new account's country a required drop-down, the
// language an optional one with the partner's chosen, with no call of
// the API's lookup.
func TestPartnerChangeFormsPick(t *testing.T) {
	perms := partnerChangePerms
	st, b, _, id, _ := partnerChangeStub(t, &perms)
	lists := refusing(st, "GET /v1/lookups/")
	account := b.get(ui.NewBankAccountPath(id.String()))
	status(t, "a new account", account, http.StatusOK)
	controls(t, "a new account", account.body, map[string][]string{"supplier-bank_country_code": {`<select`, `data-erp-pick="list"`, `aria-required="true"`}})
	holds(t, "a new account", account.body, `<option selected value="">Choose</option>`, `<option value="AE">AE United Arab Emirates</option>`)
	change := b.get(ui.PartnerChangePath(id.String()))
	status(t, "a change", change, http.StatusOK)
	controls(t, "a change", change.body, map[string][]string{"supplier-language": {`<select`, `data-erp-pick="list"`}})
	holds(t, "a change", change.body, `<option value="fr">fr French</option>`)
	if n := lists.Load(); n != 0 {
		t.Errorf("got the API's lookup called %d times, want none: both lists are the workspace's own", n)
	}
}
