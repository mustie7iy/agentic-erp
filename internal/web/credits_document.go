package web

import (
	"context"
	"net/http"
	"regexp"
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
// today, as a customer credit memo; a posted one's credit paid out to the
// customer by the next payment run (a customer refund, V306). Each is a
// real form with the request's ETag as If-Match and its own idempotency
// key; done, the page says so; refused, it is read again and rendered
// with the refusal and what was typed.

// The most characters a rejection's reason and a refund's reference have
// (CreditMemoRequestReject.reason, CustomerCreditMemoRefund.reference),
// and the shape of a payment method's code; checked before the API is
// called so they stay on the page.
const (
	maxCreditsRejection = 500
	maxRefundReference  = 40
)

var refundMethod = regexp.MustCompile(`^[A-Z0-9]$`)

// creditsDone is the notice of what was just done to a request.
var creditsDone = map[string]i18n.Key{"created": i18n.CreditsDoneCreated, "released": i18n.CreditsDoneReleased,
	"declined": i18n.CreditsDoneDeclined, "posted": i18n.CreditsDonePosted, "refunded": i18n.CreditsDoneRefunded}

// creditsTyped is what the person sent in one of the request's forms
// (verb), and what is wrong with it.
type creditsTyped struct {
	verb, text, date, method string
	textErr, dateErr         i18n.Key
	methodErr                i18n.Key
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
	s.showCreditRequest(w, r, p, m, id, http.StatusOK, creditsTyped{}, nil)
}

// showCreditRequest reads the request (getCreditMemoRequest) and renders
// its page with status: its forms fresh, holding what was typed, and the
// API's refusal.
func (s *Server) showCreditRequest(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t creditsTyped,
	refused *ui.Refusal) {
	res, err := s.API.GetCreditMemoRequest(r.Context(), gen.GetCreditMemoRequestParams{ID: id})
	got, ok := res.(*gen.GetCreditMemoRequestOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getCreditMemoRequest", res, err, ui.CreditsPath, i18n.CreditsDocTitle, i18n.CreditsDocRefused, i18n.CreditsBack)
		return
	}
	c := got.Response
	cp := creditsPage(c, m)
	cp.Done, cp.Refusal = creditsDone[r.URL.Query().Get("done")], refused
	creditsForms(&cp, c, p, m, got.ETag.Or(etag.Format(c.Version)), t)
	s.render(w, r, status, ui.CreditRequest(s.page(i18n.CreditsDocTitle, ui.CreditsPath, p, m), cp))
}

// creditsPage is a request as its page shows it.
func creditsPage(c gen.CreditMemoRequest, m me) ui.CreditsPage {
	cp := ui.CreditsPage{ID: c.ID.String(), Number: c.DocumentNumber, Company: codeName(c.CompanyCode, c.CompanyName),
		Customer: codeName(c.CustomerNumber, c.CustomerName), BillingDoc: c.BillingDocumentNumber, Order: c.SalesOrderNumber,
		Returns: c.ReturnsOrderNumber.Or(""), Date: c.RequestDate, Reason: c.Reason.Or(""), Rejection: c.RejectionReason.Or(""),
		Amount: moneyOf(c.NetAmount), Status: labelOf(creditsStatuses, c.Status), Memo: c.CustomerInvoiceNumber.Or(""),
		EntryNumber: c.JournalEntryNumber.Or(""), Links: ui.CreditsLinks{Audit: auditLink(m, c.ID)}}
	if day, ok := c.PostingDate.Get(); ok {
		cp.Posting = &day
	}
	for _, it := range c.Items {
		item := ui.CreditsItem{No: it.ItemNo, BillingItem: it.BillingItemNo, OrderItem: it.OrderItemNo, Key: it.ItemKey.Or(""), Description: it.Description,
			Billed: moneyOf(it.BilledAmount), Amount: moneyOf(it.NetAmount), Account: codeName(it.AccountNumber, it.AccountName),
			TaxCode: it.TaxCode.Or(""), Jurisdiction: it.TaxJurisdiction.Or("")}
		if q, ok := it.Quantity.Get(); ok {
			item.Quantity, item.Unit = q.Value, q.Unit
		}
		cp.Items = append(cp.Items, item)
	}
	creditsLinks(&cp.Links, c, m)
	return cp
}

// creditsLinks are the pages the request leads to, where the person may
// open them.
func creditsLinks(l *ui.CreditsLinks, c gen.CreditMemoRequest, m me) {
	if m.may(permReadBilling) {
		l.BillingDoc = billingDocumentPath(c.BillingDocumentID)
	}
	if m.may(permReadSalesOrders) {
		l.Order = ui.SalesOrderPath(c.SalesOrderID.String())
	}
	if id, ok := c.ReturnsOrderID.Get(); ok && m.may(permReadSalesReturns) {
		l.Returns = returnsOrderPath(id)
	}
	if m.may(permReadSuppliers) {
		l.Customer = ui.CustomerPath(c.CustomerID.String())
	}
	l.Memo, l.Entry = invoiceAndEntry(m, c.CustomerInvoiceID, c.JournalEntryID)
}

// creditsForms are the request's actions in its status, or why there are
// none: an open request is released or declined, an approved one posted,
// a posted one refunded; each holds what was typed in it.
func creditsForms(cp *ui.CreditsPage, c gen.CreditMemoRequest, p *person, m me, tag string, t creditsTyped) {
	form := func(verb string) *ui.CreditsAction {
		a := &ui.CreditsAction{Action: creditRequestPath(c.ID) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
		if t.verb == verb {
			a.Text, a.Date, a.Method, a.TextError, a.DateError, a.MethodError = t.text, t.date, t.method, t.textErr, t.dateErr, t.methodErr
		}
		return a
	}
	var why i18n.Key
	switch {
	case c.Status == "open" && m.may(permApproveCredits):
		cp.Release, cp.Decline = form(ui.CreditsRelease), form(ui.CreditsDecline)
	case c.Status == "open":
		why = i18n.CreditsNotApprover
	case c.Status == "approved" && m.may(permPostBilling):
		cp.Post = form(ui.CreditsPost)
	case c.Status == "approved":
		why = i18n.CreditsNotPoster
	case c.Status == "posted" && m.may(permRefundCredits):
		cp.Refund = form(ui.CreditsRefund)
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
		ifMatch, key, ok := s.formFields(w, r, creditRequestPath(id), i18n.CreditsDocBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := creditsTyped{verb: verb, text: strings.TrimSpace(r.PostForm.Get(ui.FieldComment)), date: strings.TrimSpace(r.PostForm.Get(ui.FieldDate)),
			method: strings.TrimSpace(r.PostForm.Get(ui.FieldRefundMethod))}
		if verb == ui.CreditsRefund {
			t.text = strings.TrimSpace(r.PostForm.Get(ui.FieldRefundRef))
		}
		date, ok := t.check()
		if !ok {
			s.showCreditRequest(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
			return
		}
		res, err := s.sendCredits(r.Context(), id, ifMatch, key, t, date)
		if creditsAnswered(res) {
			http.Redirect(w, r, creditRequestPath(id)+"?done="+creditsDoneOf[verb], http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, creditsOps[verb].ID, res, err); show {
			s.showCreditRequest(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.CreditsProblems, i18n.CreditsActionRefused, prob, m))
		}
	}
}

// creditsAnswered reports whether the API took the action: the request
// changed (release, decline and post answer it alike), or its refund
// requested.
func creditsAnswered(res any) bool {
	switch res.(type) {
	case *gen.DeclineCreditMemoRequestOKHeaders, *gen.CustomerRefundHeaders:
		return true
	}
	return false
}

// creditsDoneOf is the notice's parameter of each action done.
var creditsDoneOf = map[string]string{ui.CreditsRelease: "released", ui.CreditsDecline: "declined", ui.CreditsPost: "posted",
	ui.CreditsRefund: "refunded"}

// check checks what was sent before the API is called: a date, where one
// is typed; a rejection's reason, which it requires and holds to 500
// characters; a refund's payment method's code and its reference.
func (t *creditsTyped) check() (gen.OptDate, bool) {
	date, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	switch t.verb {
	case ui.CreditsDecline:
		if t.textErr = reasonError(t.text, true); t.textErr == "" && utf8.RuneCountInString(t.text) > maxCreditsRejection {
			t.textErr = i18n.BillingReasonTooLong
		}
	case ui.CreditsRefund:
		if t.method != "" && !refundMethod.MatchString(t.method) {
			t.methodErr = i18n.CreditsRefundMethodInvalid
		}
		if utf8.RuneCountInString(t.text) > maxRefundReference {
			t.textErr = i18n.CreditsRefundReferenceTooLong
		}
	}
	return date, t.dateErr == "" && t.textErr == "" && t.methodErr == ""
}

// sendCredits calls the verb's operation.
func (s *Server) sendCredits(ctx context.Context, id uuid.UUID, ifMatch, key string, t creditsTyped, date gen.OptDate) (any, error) {
	switch t.verb {
	case ui.CreditsRelease:
		return s.API.ReleaseCreditMemoRequest(ctx, gen.ReleaseCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.CreditsDecline:
		return s.API.DeclineCreditMemoRequest(ctx, &gen.CreditMemoRequestReject{Reason: t.text},
			gen.DeclineCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	case ui.CreditsPost:
		var body gen.OptCreditMemoRequestPost
		if date.Set {
			body = gen.NewOptCreditMemoRequestPost(gen.CreditMemoRequestPost{PostingDate: date})
		}
		return s.API.PostCreditMemoRequest(ctx, body, gen.PostCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	}
	// ui.CreditsRefund: the routes are the verbs of creditsOps.
	return s.API.RefundCreditMemoRequest(ctx, &gen.CustomerCreditMemoRefund{PaymentMethod: optText(t.method), Reference: optText(t.text)},
		gen.RefundCreditMemoRequestParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
}
