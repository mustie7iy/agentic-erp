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

// A credit memo request's page and its actions (ADR-0067, As built T85c,
// T85d, V306): an open request is approved (released) or rejected with a
// reason; an approved one posted, on the date typed or the company's
// today, as a customer credit memo (its refund is lane scrcoll's screen,
// /credit-memo-refunds/new). Each is a
// real form with the request's ETag as If-Match and its own idempotency
// key; done, the page says so; refused, it is read again and rendered
// with the refusal and what was typed.

// The most characters a rejection's reason has
// (CreditMemoRequestReject.reason); checked before the API is called so
// it stays on the page.
const maxMemoRequestsRejection = 500

// memoRequestsDone is the notice of what was just done to a request.
var memoRequestsDone = map[string]i18n.Key{"created": i18n.MemoRequestsDoneCreated, "released": i18n.MemoRequestsDoneReleased,
	"declined": i18n.MemoRequestsDoneDeclined, "posted": i18n.MemoRequestsDonePosted}

// memoRequestsTyped is what the person sent in one of the request's forms
// (verb), and what is wrong with it.
type memoRequestsTyped struct {
	verb, text, date string
	textErr, dateErr i18n.Key
}

// creditRequest is a request's page.
func (s *Server) creditRequest(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showCreditRequest(w, r, p, m, id, http.StatusOK, memoRequestsTyped{}, nil)
}

// showCreditRequest reads the request (getCreditMemoRequest) and renders
// its page with status: its forms fresh, holding what was typed, and the
// API's refusal.
func (s *Server) showCreditRequest(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t memoRequestsTyped,
	refused *ui.Refusal) {
	res, err := s.API.GetCreditMemoRequest(r.Context(), gen.GetCreditMemoRequestParams{ID: id})
	got, ok := res.(*gen.GetCreditMemoRequestOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getCreditMemoRequest", res, err, ui.MemoRequestsPath, i18n.MemoRequestsDocTitle, i18n.MemoRequestsDocRefused, i18n.MemoRequestsBack)
		return
	}
	c := got.Response
	cp := memoRequestsPage(c, m)
	cp.Done, cp.Refusal = memoRequestsDone[r.URL.Query().Get("done")], refused
	if cp.Debit && cp.Done == i18n.MemoRequestsDonePosted {
		cp.Done = i18n.MemoRequestsDonePostedDebit
	}
	memoRequestsForms(&cp, c, p, m, got.ETag.Or(etag.Format(c.Version)), t)
	s.render(w, r, status, ui.CreditRequest(s.page(i18n.MemoRequestsDocTitle, ui.MemoRequestsPath, p, m), cp))
}

// memoRequestsPage is a request as its page shows it.
func memoRequestsPage(c gen.CreditMemoRequest, m me) ui.MemoRequestsPage {
	cp := ui.MemoRequestsPage{ID: c.ID.String(), Number: c.DocumentNumber, Company: codeName(c.CompanyCode, c.CompanyName),
		Customer: codeName(c.CustomerNumber, c.CustomerName), BillingDoc: c.BillingDocumentNumber.Or(""), Order: c.SalesOrderNumber.Or(""),
		Returns: c.ReturnsOrderNumber.Or(""), Date: c.RequestDate, Reason: c.Reason.Or(""), Rejection: c.RejectionReason.Or(""),
		Amount: moneyOf(c.NetAmount), Status: labelOf(memoRequestsStatuses, c.Status), Debit: c.Kind == memoRequestDebit, Memo: c.CustomerInvoiceNumber.Or(""),
		EntryNumber: c.JournalEntryNumber.Or(""), Links: ui.MemoRequestsLinks{Audit: auditLink(m, c.ID)},
		BillTo: optOrderParty(c.BillTo), Payer: optOrderParty(c.Payer)}
	if day, ok := c.PostingDate.Get(); ok {
		cp.Posting = &day
	}
	for _, it := range c.Items {
		item := ui.MemoRequestsItem{No: it.ItemNo, BillingItem: it.BillingItemNo.Or(0), OrderItem: it.OrderItemNo.Or(0), Key: it.ItemKey.Or(""),
			Description: it.Description, Amount: moneyOf(it.NetAmount), Account: codeName(it.AccountNumber, it.AccountName),
			TaxCode: it.TaxCode.Or(""), Jurisdiction: it.TaxJurisdiction.Or("")}
		if q, ok := it.Quantity.Get(); ok {
			item.Quantity, item.Unit = q.Value, q.Unit
		}
		if b, ok := it.BilledAmount.Get(); ok { // absent on a request without a billing document (V303)
			item.Billed = moneyOf(b)
		}
		cp.Items = append(cp.Items, item)
	}
	memoRequestsLinks(&cp.Links, c, m)
	return cp
}

// memoRequestsLinks are the pages the request leads to, where the person may
// open them.
func memoRequestsLinks(l *ui.MemoRequestsLinks, c gen.CreditMemoRequest, m me) {
	if id, ok := c.BillingDocumentID.Get(); ok && m.may(permReadBilling) {
		l.BillingDoc = billingDocumentPath(id)
	}
	if id, ok := c.SalesOrderID.Get(); ok && m.may(permReadSalesOrders) {
		l.Order = ui.SalesOrderPath(id.String())
	}
	if id, ok := c.ReturnsOrderID.Get(); ok && m.may(permReadSalesReturns) {
		l.Returns = returnsOrderPath(id)
	}
	if m.may(permReadSuppliers) {
		l.Customer = ui.CustomerPath(c.CustomerID.String())
	}
	l.Memo, l.Entry = invoiceAndEntry(m, c.CustomerInvoiceID, c.JournalEntryID)
	if c.Status == "posted" && c.Kind != memoRequestDebit && m.may(permRequestRefunds) { // a debit memo pays nothing out
		l.Refund = ui.MemoRequestRefundFor(c.LegalEntityID.String(), c.DocumentNumber)
	}
}

// memoRequestsForms are the request's actions in its status, or why there are
// none: an open request is released or declined, an approved one posted;
// each holds what was typed in it.
func memoRequestsForms(cp *ui.MemoRequestsPage, c gen.CreditMemoRequest, p *person, m me, tag string, t memoRequestsTyped) {
	form := func(verb string) *ui.MemoRequestsAction {
		a := &ui.MemoRequestsAction{Action: creditRequestPath(c.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			a.Text, a.Date, a.TextError, a.DateError = t.text, t.date, t.textErr, t.dateErr
		}
		return a
	}
	var why i18n.Key
	switch {
	case c.Status == "open" && m.may(permApproveMemoRequests):
		cp.Release, cp.Decline = form(ui.MemoRequestsRelease), form(ui.MemoRequestsDecline)
	case c.Status == "open":
		why = i18n.MemoRequestsNotApprover
	case c.Status == "approved" && m.may(permPostBilling):
		cp.Post = form(ui.MemoRequestsPost)
	case c.Status == "approved":
		why = i18n.MemoRequestsNotPoster
	}
	cp.Why = why
}

// creditRequestAct takes the action verb on the request: done, its page
// says so; refused, it is rendered again with the refusal and what was
// typed.
func (s *Server) creditRequestAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, creditRequestPath(id), i18n.MemoRequestsDocBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := memoRequestsTyped{verb: verb, text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment)), date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate))}
		date, ok := t.check()
		if !ok {
			s.showCreditRequest(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendMemoRequests(r.Context(), id, ifMatch, key, t, date)
		if _, done := res.(*gen.CancelCreditMemoRequestOKHeaders); done { // release, decline and post answer it alike
			http.Redirect(w, r, creditRequestPath(id)+"?done="+memoRequestsDoneOf[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, memoRequestsOps[verb].ID, res, err); show {
			s.showCreditRequest(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.MemoRequestsProblems, i18n.MemoRequestsActionRefused, prob, m))
		}
	}
}

// memoRequestsDoneOf is the notice's parameter of each action done.
var memoRequestsDoneOf = map[string]string{ui.MemoRequestsRelease: "released", ui.MemoRequestsDecline: "declined", ui.MemoRequestsPost: "posted"}

// check checks what was sent before the API is called: a date, where one
// is typed; a rejection's reason, which it requires and holds to 500
// characters.
func (t *memoRequestsTyped) check() (gen.OptDate, bool) {
	date, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	if t.verb == ui.MemoRequestsDecline {
		if t.textErr = reasonError(t.text, true); t.textErr == "" && utf8.RuneCountInString(t.text) > maxMemoRequestsRejection {
			t.textErr = i18n.BillingReasonTooLong
		}
	}
	return date, t.dateErr == "" && t.textErr == ""
}

// sendMemoRequests calls the verb's operation.
func (s *Server) sendMemoRequests(ctx context.Context, id uuid.UUID, ifMatch, key string, t memoRequestsTyped, date gen.OptDate) (any, error) {
	switch t.verb {
	case ui.MemoRequestsRelease:
		return s.API.ReleaseCreditMemoRequest(ctx, gen.ReleaseCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.MemoRequestsDecline:
		return s.API.DeclineCreditMemoRequest(ctx, &gen.CreditMemoRequestReject{Reason: t.text},
			gen.DeclineCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	// ui.MemoRequestsPost: the routes are the verbs of memoRequestsOps.
	var body gen.OptCreditMemoRequestPost
	if date.Set {
		body = gen.NewOptCreditMemoRequestPost(gen.CreditMemoRequestPost{PostingDate: date})
	}
	return s.API.PostCreditMemoRequest(ctx, body, gen.PostCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
