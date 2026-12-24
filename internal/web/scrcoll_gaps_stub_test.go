package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The edges of lane scrcoll's screens no other test reaches: every
// screen when who the person is cannot be read, and the forms' rarer
// mistakes, from a stub behind the real sign-in.

// TestScrcollWhoAmIUnavailable: with the person unreadable, each list,
// page, form and decision of the lane's screens says the ERP is
// unavailable rather than guessing what the person may do.
func TestScrcollWhoAmIUnavailable(t *testing.T) {
	st := arDocsStub(t, "requested", arDocPerms...)
	_, b, token := stubStack(t, st)
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
	ids := collRecIDs
	for name, path := range map[string]string{
		"down payments":  ui.CustomerDownPaymentsPath,
		"down payment":   ui.ArDocPath(ui.ArDownPayments, arDocIDs.downPayment.String()),
		"collectors":     ui.CollListPath(ui.CollCollectors, nil),
		"collector":      ui.CollRecordPath(ui.CollCollectors, ids.assignment.String()),
		"contact's form": ui.CollNewPath(ui.CollContacts, nil),
	} {
		status(t, name, b.get(path), http.StatusServiceUnavailable)
	}
	for name, path := range map[string]string{
		"contact sent":   ui.CollNewPath(ui.CollContacts, nil),
		"removal":        ui.CollRecordPath(ui.CollCollectors, ids.assignment.String()) + "/" + ui.CollRemove,
		"case changed":   ui.DisputePath(uuid.NewString()) + "/" + ui.DisputeUpdate,
		"relief claimed": ui.ArInvoicePath(uuid.NewString()) + "/bad-debt-relief",
	} {
		status(t, name, arPost(b, token, path, url.Values{}), http.StatusServiceUnavailable)
	}
}

// TestScrcollFormEdges: a contact's company that is no id, a collector's
// customer not named, a dispute case's reason missing with its assignee
// chosen and its customer not found again; a promise no longer there; the
// refunds' list (scr142's) offers a refund's request and a credit memo
// request's refund only to a person who may ask for one.
func TestScrcollFormEdges(t *testing.T) {
	st := collRecStub(t, collRecPerms...)
	// No customer is found again by its id: the case goes on with the id
	// chosen, shown as its number, until the API says otherwise.
	st.routes["GET /v1/business-partners"] = answer(200, `{"items":[]}`)
	_, b, token := stubStack(t, st)
	for name, c := range map[string]struct {
		kind   string
		fields url.Values
		says   string
	}{
		"company no id": {ui.CollContacts, url.Values{ui.FieldCompany: {"x"}, ui.FieldCollCustomer: {"BP1"}, ui.FieldOutcome: {"reached"}},
			"Choose the company."},
		"no customer": {ui.CollCollectors, url.Values{ui.FieldCompany: {collectionCompany.String()}, ui.FieldCollCollector: {uuid.NewString()}},
			"Enter the customer"},
		"no reason": {ui.CollDisputes, url.Values{ui.FieldCompany: {collectionCompany.String()}, ui.FieldCollCustomerID: {collRecIDs.customer.String()},
			ui.FieldCollAssignee: {uuid.NewString()}}, "Enter the reason."},
	} {
		t.Run(name, func(t *testing.T) {
			r := collForm(b, token, c.kind, c.fields)
			status(t, name, r, http.StatusUnprocessableEntity)
			holds(t, name, r.page(t).mainText(), c.says)
		})
	}
	st.routes["GET /v1/promises-to-pay/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "promise gone", b.get(ui.CollRecordPath(ui.CollPromises, collRecIDs.promise.String())), http.StatusNotFound)

	_, mb, _ := stubStack(t, arDocsStub(t, "requested", arDocPerms...))
	body := mb.get(ui.CustomerRefundsPath).body
	for _, form := range []string{ui.MemoRequestRefundsPath + "/new", ui.CustomerRefundsPath + "/new"} {
		if !strings.Contains(body, `href="`+form) {
			t.Errorf("a person who may ask for refunds: got %s not offered", form)
		}
	}
	_, rb, _ := stubStack(t, arDocsStub(t, "requested", permReadReceivables, permReadCompanies))
	body = rb.get(ui.CustomerRefundsPath).body
	for _, form := range []string{ui.MemoRequestRefundsPath + "/new", ui.CustomerRefundsPath + "/new"} {
		if strings.Contains(body, form) {
			t.Errorf("a person who may only read: got %s offered", form)
		}
	}
}
