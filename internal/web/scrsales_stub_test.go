package web

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// sentForm is a form a page would send: the session's token, a fresh key
// and the version it read.
func sentForm(token string) url.Values {
	return url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, "if_match": {`"1"`}}
}

// meUnread makes /v1/me answer 503, so every page and form of the
// returns, credit memo request, sales data, personal data, partner change
// and intercompany billing screens stops at who the person is.
func meUnread(st *stubbed) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.routes["GET /v1/me"] = answer(503, problemJSON(503, "platform.unavailable"))
}

// TestScrsalesWhoUnread: with the person unread, each GET and each form
// answers 503 and calls nothing else.
func TestScrsalesWhoUnread(t *testing.T) {
	t.Parallel()
	rs, b, token := newReturnsStub(t, returnsPerms...)
	pc, pb, ptoken, id, account := partnerChangeStub(t, &partnerChangePerms)
	meUnread(rs.st)
	meUnread(pc)
	receipt := rs.confirmedPath + "/" + ui.ReturnsReceipts + "/" + rs.receipt.String() + "/" + ui.ReturnsReverse
	for _, tc := range []struct {
		b      *browser
		method string
		path   string
		form   url.Values
	}{
		{b, http.MethodGet, ui.ReturnsPath, nil},
		{b, http.MethodGet, ui.NewReturnsFor(rs.billing.String()), nil},
		{b, http.MethodPost, ui.NewReturnsPath, sentForm(token)},
		{b, http.MethodGet, rs.confirmedPath, nil},
		{b, http.MethodPost, rs.draftPath + "/" + ui.ReturnsConfirm, sentForm(token)},
		{b, http.MethodPost, rs.confirmedPath + "/" + ui.ReturnsReceipts, sentForm(token)},
		{b, http.MethodPost, receipt, sentForm(token)},
		{b, http.MethodGet, ui.MemoRequestsPath, nil},
		{b, http.MethodGet, ui.NewMemoRequestsFor(rs.billing.String(), ""), nil},
		{b, http.MethodPost, ui.NewMemoRequestsPath, sentForm(token)},
		{b, http.MethodGet, rs.openPath, nil},
		{b, http.MethodPost, rs.openPath + "/" + ui.MemoRequestsRelease, sentForm(token)},
		{b, http.MethodGet, ui.ICBillingsPath, nil},
		{b, http.MethodGet, ui.ICBillingPath(uuid.NewString()), nil},
		{b, http.MethodGet, ui.SalesCapturePath, nil},
		{pb, http.MethodGet, ui.CustomerSalesDataPath(id.String(), ""), nil},
		{pb, http.MethodPost, ui.CustomerSalesDataPath(id.String(), ""), sentForm(ptoken)},
		{pb, http.MethodGet, ui.PersonalDataPath(ui.CustomersPath, id.String()), nil},
		{pb, http.MethodPost, ui.PersonalDataPath(ui.CustomersPath, id.String()) + "/block", sentForm(ptoken)},
		{pb, http.MethodGet, ui.NewBankAccountPath(id.String()), nil},
		{pb, http.MethodPost, ui.NewBankAccountPath(id.String()), sentForm(ptoken)},
		{pb, http.MethodGet, ui.BankAccountPath(id.String(), account.String()), nil},
		{pb, http.MethodPost, ui.BankAccountPath(id.String(), account.String()) + "/" + ui.BankAccountEnd, sentForm(ptoken)},
		{pb, http.MethodGet, ui.PartnerChangePath(id.String()), nil},
		{pb, http.MethodPost, ui.PartnerChangePath(id.String()), sentForm(ptoken)},
	} {
		status(t, tc.method+" "+tc.path, tc.b.do(tc.method, tc.path, tc.form), http.StatusServiceUnavailable)
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("csrf_token", token) // into memory
	_ = w.WriteField(ui.FieldIdempotency, uuid.NewString())
	_ = w.Close()
	status(t, "the capture sent", b.raw(http.MethodPost, ui.SalesCapturePath, &body, w.FormDataContentType()), http.StatusServiceUnavailable)
}

// TestScrsalesListsRefused: a list the API refuses says why (403), and
// one it cannot answer is the API's failure (503).
func TestScrsalesListsRefused(t *testing.T) {
	t.Parallel()
	rs, b, _ := newReturnsStub(t, returnsPerms...)
	for _, list := range []struct{ api, path string }{
		{"GET /v1/returns-orders", ui.ReturnsPath},
		{"GET /v1/credit-memo-requests", ui.MemoRequestsPath},
	} {
		rs.st.mu.Lock()
		rs.st.routes[list.api] = answer(403, problemJSON(403, "identity.permission_missing"))
		rs.st.mu.Unlock()
		status(t, list.path+" refused", b.get(list.path), http.StatusForbidden)
		rs.st.mu.Lock()
		rs.st.routes[list.api] = answer(503, problemJSON(503, "platform.unavailable"))
		rs.st.mu.Unlock()
		status(t, list.path+" unavailable", b.get(list.path), http.StatusServiceUnavailable)
	}
}

// TestScrsalesReturnsEdges: a returns order's receipts refused are said
// in their place, unread stop the page; an order with nothing left to
// receive has no receipt form; the deliveries are offered only to a
// person who may read orders, and none when they cannot be read; the
// new forms without a key are refused, and a person who may not read
// billing documents gets the form without the document's lines.
func TestScrsalesReturnsEdges(t *testing.T) {
	t.Parallel()
	rs, b, token := newReturnsStub(t, returnsPerms...)
	set := func(route string, h http.HandlerFunc) {
		rs.st.mu.Lock()
		defer rs.st.mu.Unlock()
		rs.st.routes[route] = h
	}
	receipts := "GET /v1/returns-orders/" + rs.confirmed.String() + "/receipts"
	set(receipts, answer(403, problemJSON(403, "identity.permission_missing")))
	holds(t, "receipts refused", b.get(rs.confirmedPath).page(t).mainText(), "RO2")
	set(receipts, answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "receipts unread", b.get(rs.confirmedPath), http.StatusServiceUnavailable)
	set(receipts, answerOf(t, &gen.ReturnReceiptPage{}))
	set("GET /v1/sales-orders/", answer(503, problemJSON(503, "platform.unavailable")))
	status(t, "deliveries unread", b.get(rs.confirmedPath), http.StatusOK)
	done := stubReturnsOrder(rs, rs.confirmed, "RO2", "confirmed")
	for i := range done.Items {
		done.Items[i].OpenQuantity.Value = "0"
	}
	set("GET /v1/returns-orders/"+rs.confirmed.String(), answerOf(t, &done))
	if p := b.get(rs.confirmedPath); strings.Contains(p.body, `action="`+rs.confirmedPath+"/"+ui.ReturnsReceipts+`"`) {
		t.Error("everything received: got a receipt's form")
	}
	status(t, "a returns order without a key", b.do(http.MethodPost, ui.NewReturnsPath, url.Values{"csrf_token": {token}}), http.StatusBadRequest)

	reader, rb, _ := newReturnsStub(t, slices.DeleteFunc(slices.Clone(returnsPerms), func(p string) bool {
		return p == permReadSalesOrders || p == permReadBilling || p == permReadSalesReturns
	})...)
	status(t, "no returns reader", rb.get(reader.confirmedPath), http.StatusOK)
	status(t, "no billing reader", rb.get(ui.NewReturnsFor(reader.billing.String())), http.StatusOK)
	status(t, "a credit by returns, unread", rb.get(ui.NewMemoRequestsFor(reader.billing.String(), reader.confirmed.String())), http.StatusOK)

	ordersHidden, ob, _ := newReturnsStub(t, slices.DeleteFunc(slices.Clone(returnsPerms), func(p string) bool { return p == permReadSalesOrders })...)
	status(t, "deliveries not offered", ob.get(ordersHidden.confirmedPath), http.StatusOK)
}

// TestScrsalesCreditEdges: a rejection's reason past 500 characters is
// refused before the API; the form whose billing document cannot be read
// stops at it.
func TestScrsalesCreditEdges(t *testing.T) {
	t.Parallel()
	rs, b, token := newReturnsStub(t, returnsPerms...)
	v := sentForm(token)
	v.Set(ui.FieldComment, strings.Repeat("x", 501))
	status(t, "a long reason", b.do(http.MethodPost, rs.openPath+"/"+ui.MemoRequestsDecline, v), http.StatusUnprocessableEntity)
	rs.st.mu.Lock()
	rs.st.routes["GET /v1/billing-documents/"] = answer(503, problemJSON(503, "platform.unavailable"))
	rs.st.mu.Unlock()
	status(t, "the document unread", b.get(ui.NewMemoRequestsFor(rs.billing.String(), "")), http.StatusServiceUnavailable)
}

// TestScrsalesPartnerEdges: a legal name typed is sent as the change; a
// bank account's end without the version read is refused.
func TestScrsalesPartnerEdges(t *testing.T) {
	t.Parallel()
	perms := partnerChangePerms
	st, b, token, id, account := partnerChangeStub(t, &perms)
	var got sentCall
	st.mu.Lock()
	st.routes["POST /v1/partner-changes"] = receive(&got, 201, partnerChangeJSON(id))
	st.mu.Unlock()
	cf := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldSupplierFullName: {"Northwind"},
		ui.FieldSupplierLegalName: {"Northwind Holdings GmbH"}, ui.FieldSupplierReason: {"Registered"}}
	r := b.do(http.MethodPost, ui.PartnerChangePath(id.String()), cf)
	if r.status != http.StatusSeeOther || !strings.Contains(got.body, `"legal_name":"Northwind Holdings GmbH"`) {
		t.Errorf("the legal name: got %d with %s, want it sent", r.status, got.body)
	}
	end := ui.BankAccountPath(id.String(), account.String()) + "/" + ui.BankAccountEnd
	status(t, "an end without its version", b.do(http.MethodPost, end, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
}

// TestScrsalesCaptureEdges: a capture whose key is no id is refused, and
// an empty document asks for one.
func TestScrsalesCaptureEdges(t *testing.T) {
	t.Parallel()
	company := uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":             answer(200, meJSON(permReadSalesOrders, permCaptureSalesOrders, permReadCompanies, permReadAccounts)),
		"GET /v1/legal-entities": answer(200, `{"items":[`+companyJSON(company, "2000", "Acme GmbH", "DE", "EUR")+`]}`),
	}}
	_, b := captureStub(t, st)
	send := func(key string, file bool) response {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("csrf_token", b.csrf()) // into memory
		_ = w.WriteField(ui.FieldIdempotency, key)
		_ = w.WriteField(ui.FieldCompany, company.String())
		_ = w.WriteField(ui.FieldCaptureAccount, "400000")
		if file {
			_, _ = w.CreateFormFile(ui.FieldFile, "order.pdf") // empty
		}
		_ = w.Close()
		return b.raw(http.MethodPost, ui.SalesCapturePath, &body, w.FormDataContentType())
	}
	status(t, "a key of no shape", send("x", false), http.StatusBadRequest)
	r := send(uuid.NewString(), true)
	status(t, "an empty document", r, http.StatusUnprocessableEntity)
}
