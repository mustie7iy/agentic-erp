package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// TestFormChart: a form that shows what a document already names gives
// a person who reads the accounts' pick list and not the accounts the
// list's page as its chart: an account is shown by its number, and one
// chosen anew is found by it; an inactive one is shown and left to the
// finder, as is all of a longer list. A person who reads the accounts
// reads them, not the list; one who reads neither has no chart.
func TestFormChart(t *testing.T) {
	t.Parallel()
	c := newLookupStub(t, lookupPermissions...)
	active, old := uuid.New(), uuid.New()
	c.lists["account"] = []gen.LookupEntry{picked("100001", "Bank", active),
		{Code: "100002", Name: "Closed", ID: gen.NewOptUUID(old), Inactive: gen.NewOptBool(true)}, entry("100003", "No id")}
	c.st.routes["GET /v1/accounts"] = answer(200, `{"items":[]}`)
	s, _, _ := stubStack(t, c.st)
	ctx := WithToken(context.Background(), "the person's") // the stub asks for none
	lists := me{permissions: map[string]bool{permLookupCodes: true}}
	ch := s.srv.formChart(ctx, lists, c.company)
	if ch.byID[active].Number != "100001" || ch.byID[old].Number != "100002" || len(ch.byID) != 2 {
		t.Errorf("shown: got %+v, want both accounts with an id by their numbers", ch.byID)
	}
	if ch.byNumber["100001"] != active || len(ch.byNumber) != 1 || !ch.more {
		t.Errorf("found: got %+v (more %t), want the active account alone and the rest left to the finder", ch.byNumber, ch.more)
	}
	if got := s.srv.formChart(ctx, me{}, c.company); len(got.byID) != 0 || got.more {
		t.Errorf("neither read: got %+v, want no chart", got)
	}
	if got := s.srv.formChart(ctx, me{permissions: map[string]bool{permLookupCodes: true, permReadAccounts: true}}, c.company); len(got.byID) != 0 {
		t.Errorf("the accounts' own read: got %+v, want the accounts' list, which is empty here, not the pick list", got.byID)
	}
	c.st.mu.Lock()
	c.st.routes["GET /v1/lookups/"] = rfqUnavailable
	c.st.mu.Unlock()
	if got := s.srv.formChart(ctx, lists, c.company); len(got.byID) != 0 || !got.more {
		t.Errorf("the list not read: got %+v (more %t), want nothing held and every number left to the finder", got.byID, got.more)
	}
}

// TestInvoiceEditShowsCodesFromTheLists: a person who holds the
// lookup's permission and no read of the accounts or the centers opens
// the change of an invoice whose line names an account, a cost center
// and a profit center: the form shows their codes, read from the pick
// lists, not their ids, and the records' own lists are not read.
func TestInvoiceEditShowsCodesFromTheLists(t *testing.T) {
	t.Parallel()
	c := newPayablesStub(permReadInvoices, permCaptureInvoices, permReadCompanies, permLookupCodes)
	id, account, center, profit := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	pickLists(t, c.st, map[string][]gen.LookupEntry{
		"account":       {picked("6420", "Office supplies", account)},
		"cost_center":   {picked("SALES", "Sales", center)},
		"profit_center": {picked("PC1", "Retail", profit)},
	})
	own := refusedReads(c.st, "GET /v1/accounts", "GET /v1/cost-centers", "GET /v1/profit-centers")
	line := fmt.Sprintf(`"items":[{"account_id":%q,"cost_center_id":%q,"profit_center_id":%q,`, account, center, profit)
	c.st.routes["GET /v1/supplier-invoices/"] = tagged(`"3"`, strings.Replace(parkedInvoiceJSON(id, c.company), `"items":[{`, line, 1))
	_, b, _ := stubStack(t, c.st)
	r := b.get(editPath(id))
	status(t, "the form", r, http.StatusOK)
	v := formValues(r.page(t).form(editPath(id)))
	for field, want := range map[string]string{ui.FieldItemAccount: "6420", ui.FieldItemCostCenter: "SALES", ui.FieldItemProfit: "PC1"} {
		if got := v.Get(field); got != want {
			t.Errorf("%s: got %q shown, want %q, the code from the pick list", field, got, want)
		}
	}
	if n := own.Load(); n != 0 {
		t.Errorf("got the accounts or the centers read %d times, want none: the person may not, and the lists hold the codes", n)
	}
}

// TestChosenCustomerIsNamedFromTheList: a collections form opened for a
// customer by its id shows the customer's number and name from the
// customers' pick list to a person who reads it and not the partners;
// a customer the list's page does not hold is shown by its id, as before.
func TestChosenCustomerIsNamedFromTheList(t *testing.T) {
	t.Parallel()
	st := collRecStub(t, append(lacking(collRecPerms, permReadSuppliers), permLookupCodes, permLookupParties)...)
	servePickLists(t, st, map[string][]gen.LookupEntry{"customer": {picked("BP1", "Southwind", collRecIDs.customer)}})
	_, b, _ := stubStack(t, st)
	form := func(customer uuid.UUID) string {
		r := b.get(ui.CollNewPath(ui.CollPromises, url.Values{ui.FieldCompany: {collectionCompany.String()}, ui.FieldCollCustomerID: {customer.String()}}))
		status(t, "the form", r, http.StatusOK)
		return r.page(t).mainText()
	}
	holds(t, "a customer of the list", form(collRecIDs.customer), "BP1", "Southwind")
	other := uuid.New()
	holds(t, "a customer the list does not hold", form(other), other.String())
}

// TestEntryLinesAreNoFreeText: a journal line's tax code comes from the
// list drawn for its column, and the column's field takes typing: a
// code the list does not hold says so on the line and nothing is sent;
// one it holds is sent as it is.
func TestEntryLinesAreNoFreeText(t *testing.T) {
	t.Parallel()
	c := newLedgerPickStub(t, permReadEntries, permParkEntries, permReadCompanies, permLookupCodes, permLookupParties)
	var got sentCall
	c.st.routes["POST /v1/"] = receive(&got, 503, problemJSON(503, "platform.unavailable"))
	_, b, _ := stubStack(t, c.st)
	form := func(tax string) response {
		t.Helper()
		v := withLines(formValues(b.get(c.in(ui.NewEntryPath)).page(t).form(ui.NewEntryPath)),
			typedLine{account: "100001", amount: "10.00", tax: tax}, typedLine{account: "100002", amount: "-10.00", tax: tax})
		return b.do(http.MethodPost, ui.NewEntryPath, v)
	}
	r := form("ZZ")
	status(t, "a tax code the list does not hold", r, http.StatusUnprocessableEntity)
	holds(t, "a tax code the list does not hold", r.page(t).mainText(), notListed)
	if got.body != "" {
		t.Errorf("a tax code the list does not hold: got %s sent, want nothing sent", got.body)
	}
	form("A1")
	if !strings.Contains(got.body, `"tax_code":"A1"`) {
		t.Errorf("a tax code of the list: got %q sent, want the entry with the code", got.body)
	}
}
