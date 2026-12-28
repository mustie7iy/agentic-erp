package web

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The collector's and the receivables' record forms with their pick
// lists (ADR-0087; the roll-out to Finance, lane lf3).

// TestCollFormPickLists: the collector's and the receivables' record
// forms offer their lists under the lookup's permissions: the customer a
// search, a contact's outcome, a down payment's currency, tax code and
// region and a refund's payment method drop-downs. A contact is sent
// with the customer picked, found through the lookup and not the
// partners' read; a refund's form lists the items of the customer picked
// first; a customer the list does not hold is said on its field.
func TestCollFormPickLists(t *testing.T) {
	t.Parallel()
	perms := append(lacking(arDocPerms, permReadSuppliers), permLookupCodes, permLookupParties)
	st := arDocsStub(t, "requested", perms...)
	servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("BP1", "Southwind", collRecIDs.customer)}})
	own := refusing(st, "GET /v1/business-partners")
	sent := &bodies{}
	recs := collRecsOf()
	st.routes["POST /v1/customer-contacts"] = sent.answering(answer(201, mustJSON(t, &recs.contact)))
	_, b, token := stubStack(t, st)
	company := collectionCompany.String()
	in := url.Values{ui.FieldCompany: {company}}
	search := []string{`<input`, `data-erp-pick="search"`, `hx-get="/lookups/customer"`}
	for name, tc := range map[string]struct {
		path  string
		want  map[string][]string
		holds []string
	}{
		"an assignment": {ui.CollNewPath(ui.CollCollectors, nil), map[string][]string{"coll-customer": search}, nil},
		"a contact": {ui.CollNewPath(ui.CollContacts, nil), map[string][]string{"coll-customer": search,
			"coll-outcome": {`<select`, `data-erp-pick="list"`}}, []string{`<option value="reached">reached Reached</option>`}},
		"a down payment": {ui.CollNewPath(ui.CollDownPayments, in), map[string][]string{"coll-customer": search,
			"coll-currency":     {`<select`, `data-erp-pick="list"`},
			"coll-tax-code":     {`<select`, `hx-get="/lookups/output-tax-code"`, `hx-include="#coll-company"`},
			"coll-jurisdiction": {`<select`, `hx-get="/lookups/tax-jurisdiction"`}},
			[]string{`<option selected value="EUR">EUR Euro</option>`, `<option value="A1">A1 Output tax</option>`, `<option value="CA-ON">CA-ON</option>`}},
		"a refund's customer": {ui.CollNewPath(ui.CollRefunds, nil), map[string][]string{"coll-choose-customer": search}, nil},
		"a refund of the customer picked": {ui.CollNewPath(ui.CollRefunds, url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"BP1"}}),
			map[string][]string{"coll-payment-method": {`<select`, `data-erp-pick="list"`}},
			[]string{`<option value="T">T Bank transfer</option>`, "100000001", `value="` + collRecIDs.customer.String() + `"`}},
		"a request's refund": {ui.CollNewPath(ui.CollRequestRefund, in), map[string][]string{
			"coll-payment-method": {`<select`, `hx-get="/lookups/payment-method"`, `hx-include="#coll-company"`}}, nil},
	} {
		r := b.get(tc.path)
		status(t, name, r, http.StatusOK)
		controls(t, name, r.body, tc.want)
		holds(t, name, r.body, tc.holds...)
	}
	contact := url.Values{ui.FieldCompany: {company}, ui.FieldCollCustomer: {"bp1"}, ui.FieldCollContactDate: {"2026-06-30"},
		ui.FieldCollContactTime: {"10:15"}, ui.FieldOutcome: {"reached"}}
	status(t, "a contact sent", collForm(b, token, ui.CollContacts, contact), http.StatusSeeOther)
	if want := `"customer_id":"` + collRecIDs.customer.String() + `"`; !strings.Contains(sent.last(), want) || !strings.Contains(sent.last(), `"outcome":"reached"`) {
		t.Errorf("a contact sent: got %s, want %s and the outcome chosen in it", sent.last(), want)
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the partners read %d times, want none: the lookup finds the customer picked", n)
	}
	contact.Set(ui.FieldCollCustomer, "BP9")
	unknown := collForm(b, token, ui.CollContacts, contact)
	status(t, "a customer the list does not hold", unknown, http.StatusUnprocessableEntity)
	holds(t, "a customer the list does not hold", unknown.page(t).mainText(), "No customer has this number or a name that begins so.")
}

// TestPickedCustomerIsNamed: a page that shows the customer picked reads
// its name by its id where the person reads partners (a promise's form,
// a receipt's), and shows the number picked alone where they do not.
func TestPickedCustomerIsNamed(t *testing.T) {
	t.Parallel()
	st := collRecStub(t, append(slices.Clone(collRecPerms), permLookupCodes, permLookupParties)...)
	servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("BP1", "Southwind", collRecIDs.customer)}})
	_, b, _ := stubStack(t, st)
	chosen := ui.CollNewPath(ui.CollPromises, url.Values{ui.FieldCompany: {collectionCompany.String()}, ui.FieldCollCustomer: {"BP1"}})
	named := b.get(chosen)
	status(t, "a promise of the customer picked", named, http.StatusOK)
	holds(t, "a promise of the customer picked", named.page(t).mainText(), "Southwind", "100000001")
	st.routes["GET /v1/me"] = answer(200, meJSON(append(lacking(collRecPerms, permReadSuppliers), permLookupCodes, permLookupParties)...))
	bare := b.get(chosen)
	status(t, "without the partners' read", bare, http.StatusOK)
	if text := bare.page(t).mainText(); strings.Contains(text, "Southwind") || !strings.Contains(text, "BP1") {
		t.Errorf("without the partners' read: got %q, want the number picked and no name read", text)
	}
}
