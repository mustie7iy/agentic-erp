package web

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Down payment requests to suppliers (ADR-0037, SAP F-47; lane scrpay):
// their list by status and company, reached from the supplier invoices'
// list, a request's page with its cancellation while it is open, and the
// form that requests one. Reading them is the invoices' read; requesting
// and cancelling is payables.down_payment.request. The tax the amount
// includes is the API's to compute: the screen shows its figure.

// permRequestDownPayments is createDownPaymentRequest's and
// cancelDownPaymentRequest's x-permission.
const permRequestDownPayments = "payables.down_payment.request"

// dpRequestPageSize is how many requests a list page shows; maxDPRef the
// longest reference the screen sends.
const (
	dpRequestPageSize = 25
	maxDPRef          = 100
)

// The requests' statuses the catalog names, the list's tabs, and the
// notices of what was just done to one.
var (
	dpStatuses = map[string]i18n.Key{"open": i18n.DPReqStatusOpen, "paid": i18n.DPReqStatusPaid, "cleared": i18n.DPReqStatusCleared,
		"cancelled": i18n.DPReqStatusCancelled}
	dpTabs = []string{"", "open", "paid", "cleared", "cancelled"}
	dpDone = map[string]i18n.Key{"created": i18n.DPReqDoneCreated, "cancelled": i18n.DPReqDoneCancelled}
)

// dpRequestRoutes routes the requests' pages.
func (s *Server) dpRequestRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.DPRequestsPath, s.signedIn(s.dpRequests))
	route("GET "+ui.NewDPRequestPath, s.signedIn(s.newDPRequest))
	route("POST "+ui.NewDPRequestPath, s.signedIn(s.csrf(s.createDPRequest)))
	route("GET "+ui.DPRequestsPath+"/{id}", s.signedIn(s.dpRequest))
	route("POST "+ui.DPRequestsPath+"/{id}/"+ui.DPRequestCancel, s.signedIn(s.csrf(s.cancelDPRequest)))
}

// The pages' reads.
var (
	opDPList = []Operation{opMe, opCompanies, {ID: "listDownPaymentRequests", HiddenBy: permReadInvoices}, opSupplier}
	opDPDoc  = []Operation{opMe, {ID: "getDownPaymentRequest", HiddenBy: permReadInvoices}, opCompanies, opSupplier, opReadOrder}
	opDPNew  = []Operation{opMe, opCompanies, opToday, opPickList}
)

// dpRequestScreens are the operations each route calls.
var dpRequestScreens = map[string][]Operation{
	"GET /down-payment-requests":     opDPList,
	"GET /down-payment-requests/new": opDPNew,
	"POST /down-payment-requests/new": append(append([]Operation{{ID: "createDownPaymentRequest", HiddenBy: permRequestDownPayments}}, opDPNew...),
		Operation{ID: "listBusinessPartners", Lookup: true}, Operation{ID: "listPurchaseOrders", Lookup: true}),
	"GET /down-payment-requests/{id}":         opDPDoc,
	"POST /down-payment-requests/{id}/cancel": append([]Operation{{ID: "cancelDownPaymentRequest", HiddenBy: permRequestDownPayments}}, opDPDoc...),
}

// dpRequests is the list: a company's or every company's the person may
// see, the latest due first, by status.
func (s *Server) dpRequests(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	companies := s.companies(ctx, m)
	l := ui.DPRequestList{Tabs: statusTabsOf(ui.DPRequestsFor, without(q, ui.FieldPage), dpTabs, dpStatuses, i18n.InvoicesStatusAll), Status: q.Get(ui.FieldStatus),
		Companies: companyOptions(companies, q.Get(ui.FieldCompany))}
	if m.may(permRequestDownPayments) {
		l.New = ui.NewDPRequestPath
	}
	params := gen.ListDownPaymentRequestsParams{PageSize: gen.NewOptInt32(dpRequestPageSize), OrderBy: gen.NewOptString("due_date desc")}
	if l.Status != "" {
		params.Status = gen.NewOptString(l.Status)
	}
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListDownPaymentRequests(ctx, params)
		page, isPage := res.(*gen.DownPaymentRequestPage)
		if !isPage {
			prob, show := s.refusal(w, r, p, "listDownPaymentRequests", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(payablesProblems, i18n.DPReqRefused, prob, m), int(prob.Status)
		} else {
			l.Rows, l.More = s.dpRows(ctx, m, page.Items, companies), nextList(ui.DPRequestsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.DPRequests(s.page(i18n.DPReqTitle, ui.InvoicesPath, p, m), l))
}

// dpRows are a page of requests, each supplier by its number and name
// where the person may read suppliers.
func (s *Server) dpRows(ctx context.Context, m me, items []gen.DownPaymentRequest, companies map[uuid.UUID]string) []ui.DPRequestRow {
	ids := make([]gen.OptUUID, 0, len(items))
	for _, it := range items {
		ids = append(ids, gen.NewOptUUID(it.SupplierID))
	}
	suppliers := s.partnersByID(ctx, m, "the down payment requests' suppliers", ids)
	out := make([]ui.DPRequestRow, 0, len(items))
	for _, it := range items {
		out = append(out, ui.DPRequestRow{Path: ui.DPRequestPath(it.ID.String()), Number: it.DocumentNumber, Status: labelOf(dpStatuses, it.Status),
			Company: companies[it.LegalEntityID], Supplier: partyOf(suppliers, it.SupplierID), Due: it.DueDate, Amount: moneyOf(it.Amount),
			Tax: moneyOf(it.TaxAmount), Reference: it.Reference.Or("")})
	}
	return out
}

// partyOf is a partner by its number and name, or by its id where it
// could not be named.
func partyOf(partners map[uuid.UUID]gen.BusinessPartner, id uuid.UUID) ui.PartyName {
	if b, ok := partners[id]; ok {
		return ui.PartyName{Number: b.Number, Name: b.Name}
	}
	return ui.PartyName{Number: id.String()}
}

// dpRequest is a request's page.
func (s *Server) dpRequest(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showDPRequest(w, r, p, m, id, http.StatusOK, ui.ReasonForm{}, nil)
}

// showDPRequest reads the request and renders its page with status, the
// cancellation holding what was typed and the API's refusal.
func (s *Server) showDPRequest(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, typed ui.ReasonForm, refused *ui.Refusal) {
	ctx := r.Context()
	res, err := s.API.GetDownPaymentRequest(ctx, gen.GetDownPaymentRequestParams{ID: id})
	got, ok := res.(*gen.GetDownPaymentRequestOKHeaders)
	if !ok {
		s.unreadIn(w, r, p, m, i18n.InvoiceProblems, docRead{op: "getDownPaymentRequest", list: ui.InvoicesPath, to: ui.DPRequestsPath,
			title: i18n.DPReqDocTitle, heading: i18n.DPReqDocRefused, back: i18n.DPReqBack}, res, err)
		return
	}
	dp := got.Response
	suppliers := s.partnersByID(ctx, m, "the down payment request's supplier", []gen.OptUUID{gen.NewOptUUID(dp.SupplierID)})
	d := ui.DPRequestDoc{Number: dp.DocumentNumber, Status: labelOf(dpStatuses, dp.Status), Company: s.companies(ctx, m)[dp.LegalEntityID],
		Supplier: partyOf(suppliers, dp.SupplierID), TaxCode: dp.TaxCode.Or(""), Reference: dp.Reference.Or(""), CancelReason: dp.CancelReason.Or(""),
		Due: dp.DueDate, Created: dp.CreatedAt, Amount: moneyOf(dp.Amount), Tax: moneyOf(dp.TaxAmount), Done: dpDone[r.URL.Query().Get("done")],
		Refusal: refused}
	if m.may(permReadSuppliers) {
		d.SupplierPath = ui.SuppliersPath + "/" + dp.SupplierID.String()
	}
	if order, ok := dp.PurchaseOrderID.Get(); ok {
		d.Order, d.OrderPath = s.orderNumber(ctx, m, order)
	}
	if dp.Status == "open" && m.may(permRequestDownPayments) {
		f := typed
		f.Action, f.CSRF, f.ETag, f.Key = ui.DPRequestPath(id.String())+"/"+ui.DPRequestCancel, p.CSRF, got.ETag.Or(etag.Format(dp.Version)), uuid.NewString()
		d.Cancel = &f
	}
	s.render(w, r, status, ui.DPRequest(s.page(i18n.DPReqDocTitle, ui.InvoicesPath, p, m), d))
}

// orderNumber is a purchase order's number and page for a person who may
// read orders; its id and no page otherwise, or where it cannot be read
// (logged).
func (s *Server) orderNumber(ctx context.Context, m me, id uuid.UUID) (string, string) {
	if !m.may(permReadOrders) {
		return id.String(), ""
	}
	res, err := s.API.GetPurchaseOrder(ctx, gen.GetPurchaseOrderParams{ID: id})
	got, ok := res.(*gen.GetPurchaseOrderOKHeaders)
	if !ok {
		s.warnUnread(ctx, "web: a purchase order could not be named", "getPurchaseOrder", res, err)
		return id.String(), ""
	}
	return got.Response.DocumentNumber, ui.PurchaseOrderPath(id.String())
}

// cancelDPRequest cancels the open request with the reason typed: done,
// its page says so; a reason missing is said beside its field, nothing
// sent; refused, the page says why.
func (s *Server) cancelDPRequest(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	back := ui.DPRequestPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, back, i18n.DPReqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := ui.ReasonForm{Reason: r.PostForm.Get(ui.FieldComment)}
	if t.ReasonError = reasonError(t.Reason, true); t.ReasonError != "" {
		s.showDPRequest(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CancelDownPaymentRequest(r.Context(), &gen.ReasonInput{Reason: t.Reason},
		gen.CancelDownPaymentRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.CancelDownPaymentRequestOKHeaders); ok {
		http.Redirect(w, r, back+"?done=cancelled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "cancelDownPaymentRequest", res, err); show {
		s.showDPRequest(w, r, p, m, id, int(prob.Status), t, explainIn(payablesProblems, i18n.DPReqCancelRefused, prob, m))
	}
}

// newDPRequest is the form, its company the only one or the list's, due
// on that company's date today.
func (s *Server) newDPRequest(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx := r.Context()
	t := dpTyped{values: map[string]string{}}
	if m.may(permRequestDownPayments) {
		companies := companyOptions(s.companies(ctx, m), "")
		company := datedCompany(r.URL.Query().Get(ui.FieldCompany), companies)
		t.values[ui.FieldCompany], t.values[ui.FieldDPDue] = company, s.today(ctx, m, company)
		if e, known := s.entities(ctx, m)[uuidOr(company)]; known {
			t.values[ui.FieldDPCurrency] = e.LocalCurrency
		}
	}
	s.showDPForm(w, r, p, m, http.StatusOK, t, nil)
}

// uuidOr is the id s names, uuid.Nil for one that names none.
func uuidOr(s string) uuid.UUID {
	id, _ := uuid.Parse(s) // a value that names no id is no company: uuid.Nil
	return id
}

// dpTyped is the form as typed, what is wrong with it, and its key.
type dpTyped struct {
	values map[string]string
	errs   map[string]ui.FormSaid
	key    string
}

// showDPForm renders the form with status, what was typed and the API's
// refusal; to a person who may not request down payments it says so
// (403) and reads nothing more.
func (s *Server) showDPForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t dpTyped, refused *ui.Refusal) {
	shell := s.page(i18n.DPReqNewTitle, ui.InvoicesPath, p, m)
	if !m.may(permRequestDownPayments) {
		s.render(w, r, http.StatusForbidden, ui.NewDPRequest(shell, ui.DPRequestForm{Barred: true}))
		return
	}
	ctx := r.Context()
	f := ui.DPRequestForm{CSRF: p.CSRF, Key: keptOrNew(t.key), Companies: companyOptions(s.companies(ctx, m), t.values[ui.FieldCompany]),
		Values: t.values, Errors: t.errs, Refusal: refused,
		DPRequestLists: ui.DPRequestLists{Supplier: s.lookupOf(m, ui.LookupSupplier), Currency: s.lookupList(ctx, m, ui.LookupCurrency, uuid.Nil),
			TaxCodes: s.lookupList(ctx, m, ui.LookupInputTaxCode, uuidOr(t.values[ui.FieldCompany]))}}
	s.render(w, r, status, ui.NewDPRequest(shell, f))
}

// dpFields are the form's fields read as posted.
var dpFields = []string{ui.FieldCompany, ui.FieldDPSupplier, ui.FieldDPOrder, ui.FieldDPAmount, ui.FieldDPCurrency, ui.FieldDPTaxCode, ui.FieldDPDue,
	ui.FieldDPReference}

// createDPRequest checks the form's shapes, looks its supplier and order
// up and requests the down payment: done, the new request's page says
// so; wrong, each field says why and nothing is sent; refused, the form
// says why with what was typed.
func (s *Server) createDPRequest(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.DPRequestsPath, i18n.DPReqBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t := dpTyped{values: map[string]string{}, errs: map[string]ui.FormSaid{}, key: key}
	for _, f := range dpFields {
		t.values[f] = strings.TrimSpace(r.PostForm.Get(f))
	}
	if !m.may(permRequestDownPayments) {
		s.showDPForm(w, r, p, m, http.StatusForbidden, t, nil)
		return
	}
	body, ok := s.dpBody(r, m, &t)
	if !ok {
		s.showDPForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateDownPaymentRequest(r.Context(), body, gen.CreateDownPaymentRequestParams{IdempotencyKey: key})
	if got, ok := res.(*gen.DownPaymentRequestHeaders); ok {
		http.Redirect(w, r, ui.DPRequestPath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createDownPaymentRequest", res, err); show {
		t.key = "" // sent: a resubmit after the refusal is a new request
		s.showDPForm(w, r, p, m, int(prob.Status), t, explainIn(payablesProblems, i18n.DPReqRefusedNew, prob, m))
	}
}

// dpBody is the request the form asks for; ok is false when a field is
// wrong, each saying why in t.
func (s *Server) dpBody(r *http.Request, m me, t *dpTyped) (*gen.DownPaymentRequestCreate, bool) {
	v, body := t.values, &gen.DownPaymentRequestCreate{}
	fail := func(field string, k i18n.Key) { t.errs[field] = ui.FormSaid{Key: k} }
	company, err := uuid.Parse(v[ui.FieldCompany])
	if err != nil {
		fail(ui.FieldCompany, i18n.ScrCompanyNeeded)
	}
	body.LegalEntityID = company
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	amount, valid := loc.Amount(v[ui.FieldDPAmount])
	if !valid {
		fail(ui.FieldDPAmount, i18n.ScrAmountInvalid)
	}
	currency := strings.ToUpper(v[ui.FieldDPCurrency])
	if !currencyCode.MatchString(currency) {
		fail(ui.FieldDPCurrency, i18n.ScrCurrencyInvalid)
	}
	body.Amount = gen.Money{Amount: amount, Currency: currency}
	due, wrong := dateParam(v[ui.FieldDPDue])
	switch {
	case v[ui.FieldDPDue] == "":
		fail(ui.FieldDPDue, i18n.ScrDateNeeded)
	case wrong != "":
		fail(ui.FieldDPDue, wrong)
	default:
		body.DueDate = due.Value
	}
	if utf8.RuneCountInString(v[ui.FieldDPReference]) > maxDPRef {
		fail(ui.FieldDPReference, i18n.ScrTooLong)
	} else if v[ui.FieldDPReference] != "" {
		body.Reference = gen.NewOptString(v[ui.FieldDPReference])
	}
	if v[ui.FieldDPTaxCode] != "" {
		body.TaxCode = gen.NewOptString(v[ui.FieldDPTaxCode])
	}
	s.dpParties(r.Context(), m, t, body)
	return body, len(t.errs) == 0
}

// dpParties looks the supplier picked (pickedSupplier) and the order
// typed up, the order once the company is known; a party that is none
// says why at its field.
func (s *Server) dpParties(ctx context.Context, m me, t *dpTyped, body *gen.DownPaymentRequestCreate) {
	v := t.values
	if v[ui.FieldDPSupplier] == "" {
		t.errs[ui.FieldDPSupplier] = ui.FormSaid{Key: i18n.DPReqSupplierNeeded}
	} else if id, why := s.pickedSupplier(ctx, m, v[ui.FieldDPSupplier]); why != "" {
		t.errs[ui.FieldDPSupplier] = ui.FormSaid{Key: why}
	} else {
		body.SupplierID = id
	}
	if v[ui.FieldDPOrder] == "" || body.LegalEntityID == uuid.Nil {
		return
	}
	if id, why := s.typedOrder(ctx, body.LegalEntityID, v[ui.FieldDPOrder]); why != "" {
		t.errs[ui.FieldDPOrder] = ui.FormSaid{Key: why}
	} else {
		body.PurchaseOrderID = gen.NewOptUUID(id)
	}
}

// typedOrder is the company's purchase order a person typed: an id as it
// is, else the order with the number (listPurchaseOrders); or why there
// is none.
func (s *Server) typedOrder(ctx context.Context, company uuid.UUID, typed string) (uuid.UUID, i18n.Key) {
	if id, err := uuid.Parse(typed); err == nil {
		return id, ""
	}
	res, err := s.API.ListPurchaseOrders(ctx, gen.ListPurchaseOrdersParams{LegalEntityID: gen.NewOptUUID(company), DocumentNumber: gen.NewOptString(typed),
		PageSize: gen.NewOptInt32(1)})
	page, ok := res.(*gen.PurchaseOrderPage)
	switch {
	case !ok:
		return uuid.Nil, s.lookupUnread(ctx, "listPurchaseOrders", res, err)
	case len(page.Items) == 0:
		return uuid.Nil, i18n.DPReqOrderUnknown
	}
	return page.Items[0].ID, ""
}
