package web

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Credit memo requests (ADR-0067, As built T85c, T85d, V306; lane
// scrsales): the list, the form that asks to credit a posted billing
// document's items by amount or what a returns order received (the
// document's and the returns order's pages link to it), and a request's
// page: an open one is approved or rejected, an approved one posted as a
// customer credit memo, a posted one's credit paid out to the customer
// (V306). This file holds the routes, the inventory, the list and the
// form; the page and its actions are credits_document.go's. Every amount
// is the API's.

// The permissions the credit memo request screens hide by, each the
// x-permission of the operation it stands for; the posting's is
// permPostBilling (billing.go).
const (
	permReadMemoRequests    = "sales.credit_memo_request.read"
	permWriteMemoRequests   = "sales.credit_memo_request.write"
	permApproveMemoRequests = "sales.credit_memo_request.approve"
)

// memoRequestsRoutes routes the screens; routes.go's screenRoutes calls it.
func (s *Server) memoRequestsRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.MemoRequestsPath, s.signedIn(s.creditRequests))
	route("GET "+ui.NewMemoRequestsPath, s.signedIn(s.newCreditRequest))
	route("POST "+ui.NewMemoRequestsPath, s.signedIn(s.csrf(s.createCreditRequest)))
	route("GET "+ui.MemoRequestsPath+"/{id}", s.signedIn(s.creditRequest))
	for verb := range memoRequestsOps {
		route("POST "+ui.MemoRequestsPath+"/{id}/"+verb, s.signedIn(s.csrf(s.creditRequestAct(verb))))
	}
}

// The reads of a request's page and of the form (the billing document
// it credits and the returns order whose receipts it credits).
var (
	opMemoRequestsPage = []Operation{opMe, {ID: "getCreditMemoRequest", HiddenBy: permReadMemoRequests}}
	opMemoRequestsForm = []Operation{opMe, {ID: "getBillingDocument", HiddenBy: permReadBilling}, opReturnsOrder}
)

// memoRequestsOps are the operations of a request's actions, by verb; each is
// people's alone.
var memoRequestsOps = map[string]Operation{
	ui.MemoRequestsRelease: {ID: "releaseCreditMemoRequest", HiddenBy: permApproveMemoRequests, HumanOnly: true},
	ui.MemoRequestsDecline: {ID: "declineCreditMemoRequest", HiddenBy: permApproveMemoRequests, HumanOnly: true},
	ui.MemoRequestsPost:    {ID: "postCreditMemoRequest", HiddenBy: permPostBilling, HumanOnly: true},
}

// memoRequestsScreens are the operations each route calls, by its pattern.
var memoRequestsScreens = func() map[string][]Operation {
	screens := map[string][]Operation{
		"GET /credit-memo-requests":      {opMe, opCompanies, {ID: "listCreditMemoRequests", HiddenBy: permReadMemoRequests}},
		"GET /credit-memo-requests/new":  opMemoRequestsForm,
		"POST /credit-memo-requests/new": append([]Operation{{ID: "createCreditMemoRequest", HiddenBy: permWriteMemoRequests, HumanOnly: true}}, opMemoRequestsForm...),
		"GET /credit-memo-requests/{id}": opMemoRequestsPage,
	}
	for verb, op := range memoRequestsOps {
		screens["POST /credit-memo-requests/{id}/"+verb] = append([]Operation{op}, opMemoRequestsPage...)
	}
	return screens
}()

// The statuses the catalog names and the list's tabs (every status first).
var (
	memoRequestsStatuses = map[string]i18n.Key{"open": i18n.MemoRequestsStatusOpen, "approved": i18n.MemoRequestsStatusApproved,
		"rejected": i18n.MemoRequestsStatusRejected, "posted": i18n.MemoRequestsStatusPosted, "cancelled": i18n.MemoRequestsStatusCancelled}
	memoRequestsTabs = []string{"", "open", "approved", "posted", "rejected", "cancelled"}
	// memoRequestsKinds name a request's kind (V302); an unknown one shows as sent.
	memoRequestsKinds = map[string]i18n.Key{"credit_memo": i18n.MemoRequestsKindCredit, memoRequestDebit: i18n.MemoRequestsKindDebit}
)

// creditRequestPath is a request's page.
func creditRequestPath(id uuid.UUID) string { return ui.CreditRequestPath(id.String()) }

// creditRequests is the requests' list (listCreditMemoRequests), the
// latest first: a company's or every company's, of one status, or those
// of one billing document or returns order.
func (s *Server) creditRequests(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.MemoRequestsList{Status: q.Get(ui.FieldStatus), Tabs: docStatusTabs(q, memoRequestsTabs, memoRequestsStatuses, ui.MemoRequestsFor),
		Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permReadBilling) {
		l.Billing = ui.BillingFor(url.Values{ui.FieldStatus: {"posted"}})
	}
	if m.may(permWriteMemoRequests) {
		l.New = ui.NewMemoRequestsPath // the form then asks for the billing document it starts from
	}
	params := gen.ListCreditMemoRequestsParams{PageSize: gen.NewOptInt32(returnsPageSize), OrderBy: gen.NewOptString("request_date desc"),
		Status: optText(l.Status), PageToken: optText(q.Get(ui.FieldPage))}
	var companyOK, billingOK, returnsOK bool
	params.LegalEntityID, companyOK = idParam(q.Get(ui.FieldCompany))
	params.BillingDocumentID, billingOK = idParam(q.Get(ui.MemoRequestsBilling))
	params.ReturnsOrderID, returnsOK = idParam(q.Get(ui.MemoRequestsReturns))
	status := http.StatusOK
	if !companyOK || !billingOK || !returnsOK {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.Credits(s.page(i18n.MemoRequestsTitle, ui.MemoRequestsPath, p, m), l))
		return
	}
	res, err := s.API.ListCreditMemoRequests(ctx, params)
	if page, ok := res.(*gen.CreditMemoRequestPage); ok {
		l.Rows, l.More = memoRequestsRows(page.Items), nextList(ui.MemoRequestsFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listCreditMemoRequests", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.MemoRequestsProblems, i18n.MemoRequestsRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.Credits(s.page(i18n.MemoRequestsTitle, ui.MemoRequestsPath, p, m), l))
}

// memoRequestDebit is the kind of a debit memo request (V302), which the
// list and the page name as such; every other kind is shown as a credit.
const memoRequestDebit = "debit_memo"

// memoRequestsRows are a page of requests as the list shows them.
func memoRequestsRows(items []gen.CreditMemoRequest) []ui.MemoRequestsRow {
	out := make([]ui.MemoRequestsRow, 0, len(items))
	for _, c := range items {
		out = append(out, ui.MemoRequestsRow{Path: creditRequestPath(c.ID), Number: c.DocumentNumber, Company: codeName(c.CompanyCode, c.CompanyName),
			BillingDoc: c.BillingDocumentNumber.Or(""), Returns: c.ReturnsOrderNumber.Or(""), Memo: c.CustomerInvoiceNumber.Or(""),
			Customer: ui.PartyName{Number: c.CustomerNumber, Name: c.CustomerName}, Date: c.RequestDate, Amount: moneyOf(c.NetAmount),
			Status: labelOf(memoRequestsStatuses, c.Status), Kind: labelOf(memoRequestsKinds, c.Kind)})
	}
	return out
}

// newCreditRequest is the form for the billing document (and the
// returns order) its address names.
func (s *Server) newCreditRequest(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	s.showMemoRequestsForm(w, r, p, m, http.StatusOK, returnsSent{billing: q.Get(ui.MemoRequestsBilling), reason: q.Get(ui.MemoRequestsReturns)}, nil)
}

// showMemoRequestsForm renders the form with status. t.reason carries the
// returns order's id; t.text the reason typed. A person who may not
// create requests gets no form and nothing read.
func (s *Server) showMemoRequestsForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, t returnsSent, refused *ui.Refusal) {
	page := s.page(i18n.MemoRequestsNewTitle, ui.MemoRequestsPath, p, m)
	if !m.may(permWriteMemoRequests) {
		s.render(w, r, http.StatusForbidden, ui.NewMemoRequests(page, ui.MemoRequestsForm{Barred: true}))
		return
	}
	f := ui.MemoRequestsForm{BillingID: t.billing, ReturnsID: t.reason, CSRF: p.CSRF, Key: uuid.NewString(), Reason: t.text, ReasonError: t.textErr,
		LinesError: t.linesErr, Refusal: refused}
	if returns, err := uuid.Parse(t.reason); t.reason != "" && err != nil {
		f.Invalid, status = true, http.StatusBadRequest
	} else if t.reason != "" && !s.memoRequestsReturns(w, r, p, m, returns, &f) {
		return
	}
	doc, read, ok := s.billedDocument(w, r, p, m, t.billing, &f.NoBilling, &f.Invalid, &f.BillingRefusal, i18n.MemoRequestsProblems)
	if !ok {
		return
	}
	status = max(status, read)
	if doc != nil {
		f.Billing = billingView(*doc, m)
		for _, it := range doc.Items {
			f.Lines = append(f.Lines, ui.ReturnsFormLine{No: it.ItemNo, Key: it.ItemKey.Or(""), Description: it.Description, Unit: doc.Currency,
				Amount: it.NetAmount.Amount, Credited: it.CreditedAmount.Amount, CreditedCurrency: it.CreditedAmount.Currency, Quantity: t.quantity[it.ItemNo], Error: t.errs[it.ItemNo]})
		}
	}
	s.render(w, r, status, ui.NewMemoRequests(page, f))
}

// memoRequestsReturns reads the returns order a request credits
// (getReturnsOrder) for its number and page; ok is false when the answer
// is already written (not found, or the API cannot answer); another
// refusal is said above the form.
func (s *Server) memoRequestsReturns(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, f *ui.MemoRequestsForm) bool {
	if !m.may(permReadSalesReturns) {
		f.ReturnsNumber = id.String()
		return true
	}
	res, err := s.API.GetReturnsOrder(r.Context(), gen.GetReturnsOrderParams{ID: id})
	got, ok := res.(*gen.GetReturnsOrderOKHeaders)
	if !ok {
		prob, show := s.refusal(w, r, p, "getReturnsOrder", res, err)
		if show && prob.Status == http.StatusNotFound {
			s.notFound(w, r)
			return false
		}
		f.ReturnsNumber, f.BillingRefusal = id.String(), explainIn(i18n.MemoRequestsProblems, i18n.ReturnsDocRefused, prob, m)
		return show
	}
	f.ReturnsNumber, f.ReturnsPath = got.Response.DocumentNumber, returnsOrderPath(id)
	return true
}

// createCreditRequest creates the request typed (createCreditMemoRequest):
// done, the person goes to its page; refused, the form says why with
// what was typed kept.
func (s *Server) createCreditRequest(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.MemoRequestsPath, i18n.MemoRequestsBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	t, body, sent := memoRequestsOf(r)
	if !m.may(permWriteMemoRequests) || t.textErr != "" || t.linesErr != "" || len(t.errs) > 0 {
		// Barred, the form answers 403 and calls nothing.
		s.showMemoRequestsForm(w, r, p, m, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CreateCreditMemoRequest(r.Context(), body, gen.CreateCreditMemoRequestParams{IdempotencyKey: key})
	if got, ok := res.(*gen.CreditMemoRequestHeaders); ok {
		http.Redirect(w, r, creditRequestPath(got.Response.ID)+"?done=created", http.StatusSeeOther)
		return
	}
	prob, show := s.refusal(w, r, p, "createCreditMemoRequest", res, err)
	if !show {
		return
	}
	for i, fields := range refusedFields(prob, "items", len(sent)) {
		t.errs[sent[i]] = i18n.ReturnsLineRefused
		if k, ok := i18n.MemoRequestsProblems[fields[0].reason]; ok {
			t.errs[sent[i]] = k
		}
	}
	s.showMemoRequestsForm(w, r, p, m, int(prob.Status), t, explainIn(i18n.MemoRequestsProblems, i18n.MemoRequestsCreateRefused, prob, m))
}

// memoRequestsOf is the request the form sent, checked before the API is
// called: by returns order, an optional reason; by amount, the reason
// and the lines with an amount (in the billing document's currency,
// sent beside each line).
func memoRequestsOf(r *http.Request) (returnsSent, *gen.CreditMemoRequestCreate, []int32) {
	f := r.PostForm
	t := returnsSent{billing: f.Get(ui.MemoRequestsBilling), reason: f.Get(ui.MemoRequestsReturns), text: strings.TrimSpace(f.Get(ui.FieldMemoRequestsReason)),
		quantity: map[int32]string{}, errs: map[int32]i18n.Key{}}
	body := &gen.CreditMemoRequestCreate{}
	switch {
	case utf8.RuneCountInString(t.text) > maxReturnsText:
		t.textErr = i18n.BillingReasonTooLong
	case t.text != "":
		body.Reason = gen.NewOptString(t.text)
	case t.reason == "":
		t.textErr = i18n.ActionReasonNeeded
	}
	billing, err := uuid.Parse(t.billing)
	returns, rerr := uuid.Parse(t.reason)
	switch {
	case err != nil || (t.reason != "" && rerr != nil):
		t.linesErr = i18n.ReturnsLinesNone
		return t, body, nil
	case t.reason != "":
		body.BillingDocumentID, body.ReturnsOrderID = gen.NewOptUUID(billing), gen.NewOptUUID(returns)
		return t, body, nil
	}
	body.BillingDocumentID = gen.NewOptUUID(billing)
	loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
	sent := t.lines(f[ui.FieldRetItem], f[ui.FieldRetUnit], f[ui.FieldRetQuantity], loc.Amount, func(no int32, currency, amount string) {
		body.Items = append(body.Items, gen.CreditMemoRequestItemCreate{BillingItemNo: gen.NewOptInt32(no), NetAmount: gen.Money{Amount: amount, Currency: currency}})
	})
	return t, body, sent
}
