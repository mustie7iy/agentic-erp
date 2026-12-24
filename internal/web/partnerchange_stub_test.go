package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// partnerChangePerms are the permissions of the partner pages of lane
// scrsales.
var partnerChangePerms = []string{permReadSuppliers, permChangeSuppliers, permChangeBank, permBlockPrivacy, permReadCompanies}

// partnerChangeStub is a stub API of one partner with a bank account, as
// a person with perms.
func partnerChangeStub(t *testing.T, perms *[]string) (*stubbed, *browser, string, uuid.UUID, uuid.UUID) {
	t.Helper()
	id, account := uuid.New(), uuid.New()
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                               func(w http.ResponseWriter, r *http.Request) { answer(200, meJSON(*perms...))(w, r) },
		"GET /v1/legal-entities":                   answer(200, `{"items":[]}`),
		"GET /v1/business-partners/" + id.String(): answer(200, customerJSON(id)),
		"GET /v1/business-partners/" + id.String() + "/bank-accounts":  answer(200, `{"items":[`+bankAccountJSON(id, account, "")+`]}`),
		"GET /v1/business-partners/" + id.String() + "/bank-accounts/": answer(200, bankAccountJSON(id, account, "")),
		"GET /v1/partner-changes":                                      answer(200, `{"items":[]}`),
		"GET /v1/principal-names":                                      answer(200, `{"items":[]}`),
	}}
	_, b, token := stubStack(t, st)
	return st, b, token, id, account
}

// bankAccountJSON is the partner's account, ended at ended ("" not).
func bankAccountJSON(partner, account uuid.UUID, ended string) string {
	end := ""
	if ended != "" {
		end = `"ended_at":"` + ended + `",`
	}
	return `{"id":"` + account.String() + `","valid_from":"2026-01-01",` + end + `"created_at":"2026-01-01T00:00:00Z","created_by":"` + partner.String() +
		`","partner_id":"` + partner.String() + `","purpose":"payments","account_last4":"1234","account_scheme":"iban","bank_country_code":"DE",` +
		`"holder_name":"Northwind","partner_change_id":"` + account.String() + `"}`
}

// partnerChangeJSON is a pending partner change.
func partnerChangeJSON(partner uuid.UUID) string {
	return `{"id":"` + partner.String() + `","version":1,"created_at":"2026-01-01T00:00:00Z","created_by":"` + partner.String() +
		`","updated_at":"2026-01-01T00:00:00Z","number":"PC1","partner_id":"` + partner.String() + `","kind":"update","status":"pending","payload":{},` +
		`"reason":"r","warnings":[],"possible_duplicates":[],"requested_by":"` + partner.String() + `"}`
}

// TestPartnerChangesStubbed: the supplier's page leads to the new bank
// account's form, the account's page and the master data change's form;
// each sends what was typed (the account number never written back, the
// change only what differs, an emptied legal name as null) and goes back
// to the supplier's page; what is wrong is said before the API, a refusal
// after it with what was typed kept.
func TestPartnerChangesStubbed(t *testing.T) {
	perms := partnerChangePerms
	st, b, token, id, account := partnerChangeStub(t, &perms)
	sup := b.get(supplierPath(id))
	for _, link := range []string{ui.NewBankAccountPath(id.String()), ui.PartnerChangePath(id.String()), ui.BankAccountPath(id.String(), account.String()),
		ui.PersonalDataPath(ui.SuppliersPath, id.String())} {
		if !strings.Contains(sup.body, `href="`+link+`"`) {
			t.Errorf("the supplier: got no link to %s", link)
		}
	}
	newAccount := ui.NewBankAccountPath(id.String())
	status(t, "the new account's form", b.get(newAccount), http.StatusOK)
	form := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldSupplierBankScheme: {"iban"}, ui.FieldSupplierBankNumber: {"DE89 3704 0044"},
		ui.FieldSupplierBankCountry: {"de"}, ui.FieldSupplierBankHolder: {"Northwind"}, ui.FieldSupplierBankFrom: {"2026-12-01"},
		ui.FieldBankPurpose: {"payments"}, ui.FieldSupplierReason: {"New bank"}}
	var got sentCall
	st.routes["POST /v1/business-partners/"+id.String()+"/bank-accounts"] = receive(&got, 201, partnerChangeJSON(id))
	r := b.do(http.MethodPost, newAccount, form)
	want := `{"purpose":"payments","account_number":"DE8937040044","account_scheme":"iban","bank_country_code":"DE","holder_name":"Northwind",` +
		`"valid_from":"2026-12-01","reason":"New bank"}`
	if r.status != http.StatusSeeOther || r.location() != supplierPath(id)+"?done=bank_change" || got.body != want {
		t.Errorf("the new account: got %d to %q with %s, want %s", r.status, r.location(), got.body, want)
	}
	holds(t, "requested", b.follow(r.location()).page(t).mainText(), "The new bank account was requested")
	form.Set(ui.FieldSupplierBankFrom, "soon")
	r = b.do(http.MethodPost, newAccount, form)
	status(t, "a date of no shape", r, http.StatusUnprocessableEntity)
	if strings.Contains(r.body, "3704") {
		t.Error("a date of no shape: got the account number written back")
	}
	form.Set(ui.FieldSupplierBankFrom, "2026-12-01")
	st.routes["POST /v1/business-partners/"+id.String()+"/bank-accounts"] = answer(422,
		`{"type":"about:blank","title":"x","status":422,"code":"request.invalid","errors":[{"field":"account_number","code":"invalid","message":"m"}]}`)
	r = b.do(http.MethodPost, newAccount, form)
	status(t, "a number refused", r, http.StatusUnprocessableEntity)
	holds(t, "a number refused", r.page(t).mainText(), "The change was not requested")

	change := ui.PartnerChangePath(id.String())
	c := b.get(change)
	if v := formValues(c.page(t).form(change)); v.Get(ui.FieldSupplierFullName) != "Northwind" {
		t.Errorf("the change's form: got %v, want the partner's name", v)
	}
	cf := url.Values{"csrf_token": {token}, ui.FieldIdempotency: {uuid.NewString()}, ui.FieldSupplierFullName: {"Northwind Traders"}, ui.FieldSupplierLegalName: {""},
		ui.FieldSupplierLanguage: {"FR"}, ui.FieldSupplierReason: {"Renamed"}}
	st.routes["POST /v1/partner-changes"] = receive(&got, 201, partnerChangeJSON(id))
	r = b.do(http.MethodPost, change, cf)
	want = `{"partner_id":"` + id.String() + `","kind":"update","payload":{"name":"Northwind Traders","language":"fr"},"reason":"Renamed"}`
	if r.status != http.StatusSeeOther || r.location() != supplierPath(id)+"?done=change" || got.body != want {
		t.Errorf("the change: got %d to %q with %s, want %s", r.status, r.location(), got.body, want)
	}
	cf.Set(ui.FieldSupplierFullName, "Northwind")
	cf.Set(ui.FieldSupplierLanguage, "")
	holds(t, "nothing changed", b.do(http.MethodPost, change, cf).page(t).mainText(), "those the partner already has")
	st.routes["POST /v1/partner-changes"] = answer(409, problemJSON(409, "partner.change_pending"))
	cf.Set(ui.FieldSupplierFullName, "Other")
	status(t, "a change pending", b.do(http.MethodPost, change, cf), http.StatusConflict)

	page := ui.BankAccountPath(id.String(), account.String())
	a := b.get(page)
	holds(t, "the account", a.page(t).mainText(), "1234", "Northwind", "Request the end")
	ev := formValues(a.page(t).form(page + "/" + ui.BankAccountEnd))
	ev.Set("csrf_token", token)
	ev.Set(ui.FieldValidTo, "2026-12-31")
	ev.Set(ui.FieldComment, "Closed")
	route := "POST /v1/business-partners/" + id.String() + "/bank-accounts/" + account.String() + ":end"
	st.routes[route] = receive(&got, 200, partnerChangeJSON(id))
	r = b.do(http.MethodPost, page+"/"+ui.BankAccountEnd, ev)
	if r.status != http.StatusSeeOther || got.body != `{"valid_to":"2026-12-31","reason":"Closed"}` || got.ifMatch == "" {
		t.Errorf("the end: got %d with %s at %q", r.status, got.body, got.ifMatch)
	}
	ev.Set(ui.FieldValidTo, "")
	status(t, "an end without date", b.do(http.MethodPost, page+"/"+ui.BankAccountEnd, ev), http.StatusUnprocessableEntity)
	ev.Set(ui.FieldValidTo, "2026-12-31")
	st.routes[route] = answer(409, problemJSON(409, "partner.change_pending"))
	status(t, "an end refused", b.do(http.MethodPost, page+"/"+ui.BankAccountEnd, ev), http.StatusConflict)
	st.routes["GET /v1/business-partners/"+id.String()+"/bank-accounts/"] = answer(200, bankAccountJSON(id, account, "2026-12-01T00:00:00Z"))
	holds(t, "an ended account", b.get(page).page(t).mainText(), "nothing more can be asked")
	st.routes["GET /v1/business-partners/"+id.String()+"/bank-accounts/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such account", b.get(page), http.StatusNotFound)

	for name, tc := range map[string]struct {
		method, path string
		status       int
	}{
		"no account":        {http.MethodGet, ui.SuppliersPath + "/" + id.String() + "/bank-accounts/x", http.StatusNotFound},
		"no account to end": {http.MethodPost, ui.SuppliersPath + "/" + id.String() + "/bank-accounts/x/end", http.StatusNotFound},
		"no partner":        {http.MethodGet, ui.SuppliersPath + "/x/change", http.StatusNotFound},
		"no key":            {http.MethodPost, change, http.StatusBadRequest},
		"no key, account":   {http.MethodPost, newAccount, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			status(t, name, b.do(tc.method, tc.path, url.Values{"csrf_token": {token}}), tc.status)
		})
	}
	perms = []string{permReadSuppliers}
	status(t, "barred from a new account", b.get(newAccount), http.StatusForbidden)
	status(t, "barred from a change", b.get(change), http.StatusForbidden)
	status(t, "barred from sending a change", b.do(http.MethodPost, change, cf), http.StatusForbidden)
	status(t, "barred from sending a new account", b.do(http.MethodPost, newAccount, form), http.StatusForbidden)
	st.routes["GET /v1/business-partners/"+id.String()+"/bank-accounts/"] = answer(200, bankAccountJSON(id, account, ""))
	holds(t, "a reader's account", b.get(page).page(t).mainText(), "needs the permission to change bank details")
}

// TestPersonalDataStubbed: the customer's and the supplier's pages lead
// to the partner's personal data, which is blocked with a reason at the
// partner's version, and its block lifted; a reason left out is said
// before the API, a refusal after it with the reason kept; a reader is
// told who may block it; blanked data offers nothing.
func TestPersonalDataStubbed(t *testing.T) {
	perms := partnerChangePerms
	st, b, token, id, _ := partnerChangeStub(t, &perms)
	page := ui.PersonalDataPath(ui.CustomersPath, id.String())
	p := b.get(page)
	holds(t, "the page", p.page(t).mainText(), "is not blocked", "Block the personal data")
	v := formValues(p.page(t).form(page + "/" + ui.PersonalDataBlock))
	v.Set("csrf_token", token)
	v.Set(ui.FieldComment, "Asked by the customer")
	var got sentCall
	route := "POST /v1/business-partners/" + id.String() + ":blockPersonalData"
	st.routes[route] = receive(&got, 200, customerJSON(id))
	r := b.do(http.MethodPost, page+"/"+ui.PersonalDataBlock, v)
	if r.status != http.StatusSeeOther || r.location() != page+"?done=block" || got.body != `{"reason":"Asked by the customer"}` || got.ifMatch != `"3"` {
		t.Fatalf("the block: got %d to %q with %s at %q", r.status, r.location(), got.body, got.ifMatch)
	}
	st.routes[route] = answer(409, problemJSON(409, "partner.open_items"))
	r = b.do(http.MethodPost, page+"/"+ui.PersonalDataBlock, v)
	status(t, "open items", r, http.StatusConflict)
	holds(t, "open items", r.page(t).mainText(), "has open items")
	v.Set(ui.FieldComment, " ")
	status(t, "no reason", b.do(http.MethodPost, page+"/"+ui.PersonalDataBlock, v), http.StatusUnprocessableEntity)

	blocked := strings.Replace(customerJSON(id), `"extensions":{}`, `"extensions":{},"personal_data_blocked_at":"2026-12-01T10:00:00Z"`, 1)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(200, blocked)
	sp := ui.PersonalDataPath(ui.SuppliersPath, id.String())
	u := formValues(b.get(sp).page(t).form(sp + "/" + ui.PersonalDataUnblock))
	u.Set("csrf_token", token)
	u.Set(ui.FieldComment, "Asked again")
	st.routes["POST /v1/business-partners/"+id.String()+":unblockPersonalData"] = receive(&got, 200, customerJSON(id))
	r = b.do(http.MethodPost, sp+"/"+ui.PersonalDataUnblock, u)
	if r.status != http.StatusSeeOther || r.location() != sp+"?done=unblock" {
		t.Errorf("the unblock: got %d to %q", r.status, r.location())
	}
	holds(t, "unblocked", b.follow(r.location()).page(t).mainText(), "The block of the personal data was lifted.")
	deleted := strings.Replace(blocked, `"extensions":{}`, `"extensions":{},"personal_data_deleted_at":"2026-12-02T10:00:00Z"`, 1)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(200, deleted)
	if strings.Contains(b.get(sp).body, sp+"/"+ui.PersonalDataUnblock) {
		t.Error("blanked data: got its block offered to be lifted")
	}
	status(t, "no partner", b.get(ui.CustomersPath+"/x/"+ui.PersonalDataSub), http.StatusNotFound)
	status(t, "no partner to block", b.do(http.MethodPost, ui.CustomersPath+"/x/"+ui.PersonalDataSub+"/"+ui.PersonalDataBlock, v), http.StatusNotFound)
	status(t, "no version", b.do(http.MethodPost, page+"/"+ui.PersonalDataBlock, url.Values{"csrf_token": {token}}), http.StatusBadRequest)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such partner", b.get(sp), http.StatusNotFound)
	st.routes["GET /v1/business-partners/"+id.String()] = answer(200, customerJSON(id))
	perms = []string{permReadSuppliers}
	holds(t, "a reader", b.get(page).page(t).mainText(), "needs the permission to block it")
}

// TestSalesOrderWithdrawalStubbed: a rejected item's rejection is offered
// to be withdrawn, with the item's number, to a person who may change
// orders; one already withdrawn is not, and shows so; a withdrawal
// without a reason stays on the page with the reason asked for on its
// item's form; the order's delivery block and partial delivery rule and
// an item billed by order are shown.
func TestSalesOrderWithdrawalStubbed(t *testing.T) {
	ss, b, token := newSalesStub(t, salesEveryone...)
	ss.mu.Lock()
	ss.order.DeliveryBlockCode, ss.order.DeliveryBlock, ss.order.PartialDelivery = gen.NewOptString("01"), gen.NewOptString("Credit check"), "complete_item"
	ss.order.Items[0].RejectedInChange, ss.order.Items[0].RejectionWithdrawnInChange, ss.order.Items[0].BillingBasis = gen.NewOptInt32(1), gen.NewOptInt32(2), "order"
	ss.mu.Unlock()
	path := salesOrderPath(ss.id)
	p := b.get(path).page(t)
	holds(t, "the order", p.mainText(), "01 Credit check", "Complete items", "Rejection withdrawn", "Billed by order", "Withdraw the rejection of item 2")
	if strings.Contains(p.raw, `id="order-withdraw-rejection-1"`) {
		t.Error("an item whose rejection is withdrawn: got it offered again")
	}
	r := b.do(http.MethodPost, path+"/"+ui.SalesOrderWithdraw, url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()},
		ui.FieldWithdrawItem: {"2"}, ui.FieldComment: {" "}})
	status(t, "no reason", r, http.StatusUnprocessableEntity)
	holds(t, "no reason", r.page(t).mainText(), "Enter the reason.")
	if !strings.Contains(r.body, `id="order-withdraw-rejection-2-text"`) {
		t.Error("no reason: got no reason asked for on the item's form")
	}
	var got sentCall
	ss.mu.Lock()
	o := ss.order
	ss.mu.Unlock()
	ss.override.Store(salesOverride{"POST /v1/sales-orders/", receive(&got, 200, mustJSON(t, &o))})
	r = b.do(http.MethodPost, path+"/"+ui.SalesOrderWithdraw, url.Values{"csrf_token": {token}, "if_match": {`"3"`}, "idempotency_key": {uuid.NewString()},
		ui.FieldWithdrawItem: {"2"}, ui.FieldComment: {"Customer wants it after all"}})
	if r.status != http.StatusSeeOther || got.body != `{"item_no":2,"reason":"Customer wants it after all"}` || got.ifMatch != `"3"` {
		t.Errorf("the withdrawal: got %d with %s at %q", r.status, got.body, got.ifMatch)
	}
}

// TestICBillingPageStubbed: the billing documents' list leads to the
// intercompany billings, listed the latest first with the next page by
// the API's token and filtered by the billing and the receiving company;
// a billing's page shows its companies, order, goods issue, invoice,
// entry and items, each document linked for a person who may read it; a
// filter of no id is a wrong query (the list is lane scrpay's, kept in
// batch 145, its page lane scrsales's), a billing the API does not know is
// not found and a refusal is said in place.
func TestICBillingPageStubbed(t *testing.T) {
	id, order, issue, invoice, entry := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	b := gen.IntercompanyBilling{ID: id, DocumentNumber: "90000001", LegalEntityID: uuid.New(), CompanyCode: "1000", CustomerID: uuid.New(),
		CustomerNumber: "BP-IC-2000", CustomerName: "Acme GmbH", ReceivingLegalEntityID: uuid.New(), ReceivingCompanyCode: "2000",
		PurchaseOrderID: order, PurchaseOrderNumber: "4500000001", IssueDocumentID: issue, IssueDocumentNumber: "4900000001", BillingDate: salesDay,
		PostingDate: salesDay, Currency: "EUR", NetAmount: eur("30.00"), TaxAmount: eur("3.00"), GrossAmount: eur("33.00"), CustomerInvoiceID: invoice,
		CustomerInvoiceNumber: "1800000001", JournalEntryID: entry, JournalEntryYear: 2026, JournalEntryNumber: "100000",
		Items: []gen.IntercompanyBillingItem{{ItemNo: 1, PoItemNo: 1, Description: "Widget", Quantity: qty("10", "EA"), UnitPrice: eur("3.00"), PriceUnit: 10,
			NetAmount: eur("30.00"), TaxAmount: eur("3.00"), AccountNumber: "410000", AccountName: "Intercompany revenue", TaxCode: gen.NewOptString("O1")}}}
	st := &stubbed{routes: map[string]http.HandlerFunc{
		"GET /v1/me":                     answer(200, meJSON(append([]string{permReadOrders, permReadStock}, billingPerms...)...)),
		"GET /v1/legal-entities":         answer(200, `{"items":[]}`),
		"GET /v1/billing-documents":      answer(200, `{"items":[]}`),
		"GET /v1/intercompany-billings":  answerOf(t, &gen.IntercompanyBillingPage{Items: []gen.IntercompanyBilling{b}, NextPageToken: gen.NewOptString("n2")}),
		"GET /v1/intercompany-billings/": answerOf(t, &b),
		"GET /v1/principal-names":        answer(200, `{"items":[]}`),
	}}
	_, br, _ := stubStack(t, st)
	holds(t, "the billing documents", br.get(ui.BillingPath).body, `href="`+ui.ICBillingsPath+`"`)
	l := br.get(ui.ICBillingsPath + "?page=n1").page(t)
	holds(t, "the list", l.mainText(), "90000001", "1000", "2000", "4500000001", "33.00")
	holds(t, "the billing's link", l.raw, `href="`+ui.ICBillingPath(id.String())+`"`)
	if !strings.Contains(l.raw, `href="`+ui.BillingPath+`"`) || strings.Contains(l.raw, `href="`+ui.InvoicesPath+`"`) {
		t.Error("the list for a person who may not read supplier invoices: got no breadcrumb to the billing documents, or one to the supplier invoices")
	}
	holds(t, "the next page", l.raw, `href="`+ui.ICBillingsPath+`?page=n2"`)
	p := br.get(ui.ICBillingPath(id.String())).page(t)
	holds(t, "the billing", p.mainText(), "Intercompany billing", "Receiving company", "4900000001", "100000", "Widget", "per 10 EA", "410000 Intercompany revenue",
		"3.00", "Posted")
	for _, link := range []string{ui.PurchaseOrderPath(order.String()), ui.MovementPath(issue.String()), ui.ArInvoicePath(invoice.String())} {
		if !strings.Contains(p.raw, `href="`+link+`"`) {
			t.Errorf("the billing: got no link to %s", link)
		}
	}
	status(t, "a filter of no id", br.get(ui.ICBillingsPath+"?"+ui.FieldCompany+"=x"), http.StatusBadRequest)
	status(t, "no id", br.get(ui.ICBillingsPath+"/x"), http.StatusNotFound)
	st.routes["GET /v1/intercompany-billings/"] = answer(404, problemJSON(404, "request.not_found"))
	status(t, "no such billing", br.get(ui.ICBillingPath(id.String())), http.StatusNotFound)
	st.routes["GET /v1/intercompany-billings"] = answer(403, problemJSON(403, "auth.forbidden"))
	r := br.get(ui.ICBillingsPath)
	status(t, "a refusal", r, http.StatusForbidden)
	holds(t, "a refusal", r.page(t).mainText(), "The intercompany billings could not be shown")
	st.routes["GET /v1/intercompany-billings"] = answer(503, problemJSON(503, "platform.unavailable"))
	status(t, "the API down", br.get(ui.ICBillingsPath), http.StatusServiceUnavailable)
}
