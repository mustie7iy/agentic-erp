package web

import (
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

// The customer a dunning address, a receipt's application and an account
// statement name, searched in the customers' pick list (ADR-0087; the
// roll-out to Finance, lane lf3).

// TestCustomerFiltersPick: the customer of a new dunning address, of a
// receipt's application and of an account statement is searched in the
// customers' list by a person who reads it, and found through the
// lookup: a person without the partners' read, who was refused the
// number they typed, now names the customer. One the list does not hold
// is said on the field.
func TestCustomerFiltersPick(t *testing.T) {
	t.Parallel()
	search := []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`}
	const unknown = "No customer has this number or a name that begins so."
	t.Run("a dunning address", func(t *testing.T) {
		t.Parallel()
		customer := uuid.New()
		st := collectionStub(append(slices.Clone(collectionPerms), permLookupCodes, permLookupParties)...)
		servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("BP1", "Northwind", customer)}})
		own := refusing(st, "GET /v1/business-partners")
		var got sentCall
		added := recipientOfStub(uuid.New(), customer, "BP1", "ap@northwind.example")
		st.routes["POST /v1/dunning-recipients"] = receive(&got, 201, mustJSON(t, &added))
		_, b, token := stubStack(t, st)
		controls(t, "the form", b.get(ui.DunningRecipientNewPath).body, map[string][]string{"recipient-customer": search})
		add := func(typed string) response {
			return b.do(http.MethodPost, ui.DunningRecipientNewPath, url.Values{"csrf_token": {token}, "idempotency_key": {uuid.NewString()},
				ui.FieldCompany: {collectionCompany.String()}, ui.FieldCollCustomer: {typed}, ui.FieldDunMailEmail: {"ap@northwind.example"}})
		}
		status(t, "added", add("BP1"), http.StatusSeeOther)
		if want := `"customer_id":"` + customer.String() + `"`; !strings.Contains(got.body, want) || own.Load() != 0 {
			t.Errorf("added: got %s sent and the partners read %d times, want %s and none", got.body, own.Load(), want)
		}
		r := add("BP9")
		status(t, "unknown", r, http.StatusUnprocessableEntity)
		holds(t, "unknown", r.page(t).mainText(), unknown)
	})
	t.Run("a receipt's customer", func(t *testing.T) {
		t.Parallel()
		company, receipt, statement, entry, customer := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
		lookup := []string{permReadReceivables, permApplyArReceipts, permReadEntries, permLookupCodes, permLookupParties}
		st := &stubbed{routes: arFormRoutes(company, receipt, statement, entry, customer, lookup...)}
		servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("C4711", "Northwind Traders", customer)}})
		_, b, _ := stubStack(t, st)
		path := func(typed string) string {
			return ui.NewArReceiptFor(url.Values{ui.FieldCompany: {company.String()}, ui.FieldArReceipt: {receipt.String()},
				ui.FieldArReceiptDay: {"2026-04-17"}, ui.FieldArReceiptCustomer: {typed}})
		}
		r := b.get(path("C4711"))
		status(t, "the customer picked", r, http.StatusOK)
		controls(t, "the customer picked", r.body, map[string][]string{"arreceipt-customer": search})
		holds(t, "the customer picked", r.page(t).mainText(), "1900000001 C4711 INV-1")
		st.routes["GET /v1/me"] = answer(200, meJSON(append(lookup, permReadSuppliers)...))
		holds(t, "named by the partners' read", b.get(path("C4711")).page(t).mainText(), "1900000001 C4711 Northwind Traders INV-1")
		r = b.get(path("C9"))
		status(t, "unknown", r, http.StatusUnprocessableEntity)
		holds(t, "unknown", r.page(t).mainText(), unknown)
	})
	t.Run("a statement's customer", func(t *testing.T) {
		t.Parallel()
		company, customer := uuid.New(), uuid.New()
		st := receivablesStub(company, customer)
		st.routes["GET /v1/me"] = answer(200, meJSON(permReadReceivables, permReadCompanies, permReadEntries, permLookupCodes, permLookupParties))
		servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("BP100042", "Northwind Traders", customer)}})
		own := refusing(st, "GET /v1/business-partners")
		var asked atomic.Value
		statement := st.routes["GET /v1/customer-account-statement"]
		st.routes["GET /v1/customer-account-statement"] = func(w http.ResponseWriter, r *http.Request) {
			asked.Store(r.URL.Query().Get("customer_id"))
			statement(w, r)
		}
		_, b, _ := stubStack(t, st)
		r := b.get(ui.ReceivablesStatementPath + "?" + ui.ReceivablesCustomer + "=bp100042")
		status(t, "the customer picked", r, http.StatusOK)
		controls(t, "the customer picked", r.body, map[string][]string{"statement-customer": search})
		if got, _ := asked.Load().(string); got != customer.String() || own.Load() != 0 {
			t.Errorf("the statement: got it read for %q and the partners read %d times, want the customer picked and none", got, own.Load())
		}
		holds(t, "unknown", b.get(ui.ReceivablesStatementPath+"?"+ui.ReceivablesCustomer+"=BP9").page(t).mainText(), unknown)
	})
}
