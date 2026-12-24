package web

import (
	"maps"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Customer refunds (batch 142's screens, lane scr142; V011, V015;
// ADR-0063 As built V011, ADR-0085): the refunds' list and a refund's
// page with its cancellation (listCustomerRefunds, getCustomerRefund,
// cancelCustomerRefund), and the two places a credit controller asks for
// one: a posted credit memo's page (refundCustomerCreditMemo) and an
// incoming payment's page whose credit on account is still wholly open
// (createCustomerRefund of that one item). The refund is paid by the
// company's next payment run; who may ask, what credit is open and
// whether it may still be cancelled are the API's to decide: the pages
// only hide what the person's permissions do not hold (ADR-0052 §7). An
// incoming payment's page also opens a dispute case on what it paid
// short (refunds_short.go).

// permRequestRefunds asks for and cancels a refund
// (createCustomerRefund, refundCustomerCreditMemo, cancelCustomerRefund).
const permRequestRefunds = "receivables.refund.request"

// refundPageSize is how many refunds a page of the list shows.
const refundPageSize = 25

// maxRefundReason is the longest cancellation reason the workspace
// sends: the reasons the receivables' cancellations keep.
const maxRefundReason = 200

// refundStatuses are a refund's statuses in words, and the list's tabs
// (every status first).
var (
	refundStatuses = map[string]i18n.Key{"requested": i18n.RefundStatusRequested, "paid": i18n.RefundStatusPaid,
		"cancelled": i18n.RefundStatusCancelled}
	refundTabs = []string{"", "requested", "paid", "cancelled"}
	refundDone = map[string]i18n.Key{"requested": i18n.RefundDoneRequested, "cancelled": i18n.RefundDoneCancelled}
)

// refundProblems are the refunds' own messages before the clearings':
// a refund holds open items as a clearing does, and is refused for the
// same reasons about them.
var refundProblems = func() map[string]i18n.Key {
	out := maps.Clone(clearingProblems)
	maps.Copy(out, i18n.RefundProblems)
	return out
}()

// refundRoutes routes the refunds' pages and the actions that ask for
// one; routes.go's screenRoutes calls it.
func (s *Server) refundRoutes(route func(string, http.HandlerFunc)) {
	route("GET "+ui.CustomerRefundsPath, s.signedIn(s.refundList))
	route("GET "+ui.CustomerRefundsPath+"/{id}", s.signedIn(s.refundDoc))
	route("POST "+ui.CustomerRefundsPath+"/{id}/"+ui.RefundCancel, s.signedIn(s.csrf(s.cancelRefund)))
	route("POST "+ui.ArInvoicesPath+"/{id}/"+ui.ArInvoiceRefund, s.signedIn(s.csrf(s.refundCreditMemo)))
	route("POST "+ui.ArReceiptsPath+"/{id}/"+ui.ArReceiptRefund, s.signedIn(s.csrf(s.refundOnAccount)))
	route("POST "+ui.ArReceiptsPath+"/{id}/"+ui.ArReceiptDispute, s.signedIn(s.csrf(s.disputeShortPayment)))
}

// The refunds' reads.
var opRefundPage = []Operation{opMe, {ID: "getCustomerRefund", HiddenBy: permReadReceivables}}

// refundScreens are the operations each of the refunds' routes calls, by
// its pattern; operations.go's Screens takes them in, and
// TestScreensAgainstTheContract holds them to the contract. Every write
// is a person's alone (x-agent: false).
var refundScreens = map[string][]Operation{
	"GET /customer-refunds":      {opMe, opCompanies, {ID: "listCustomerRefunds", HiddenBy: permReadReceivables}},
	"GET /customer-refunds/{id}": opRefundPage,
	"POST /customer-refunds/{id}/cancel": append([]Operation{{ID: "cancelCustomerRefund", HiddenBy: permRequestRefunds, HumanOnly: true}},
		opRefundPage...),
	"POST /customer-invoices/{id}/refund": append([]Operation{{ID: "refundCustomerCreditMemo", HiddenBy: permRequestRefunds, HumanOnly: true}},
		opArInvoicePage...),
	"POST /receipts/{id}/refund": append([]Operation{{ID: "createCustomerRefund", HiddenBy: permRequestRefunds, HumanOnly: true}},
		opArReceiptPage...),
	"POST /receipts/{id}/dispute": append([]Operation{{ID: "createDisputeCase", HiddenBy: permWriteDisputes, HumanOnly: true}},
		opArReceiptPage...),
}

// refundPath is a refund's page.
func refundPath(id uuid.UUID) string { return ui.CustomerRefundPath(id.String()) }

// refundList is the refunds' list: a company's or every one's the person
// may see, by status, the latest first.
func (s *Server) refundList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	ctx, q := r.Context(), r.URL.Query()
	l := ui.CustomerRefundList{Tabs: statusTabsOf(ui.CustomerRefundsFor, q, refundTabs, refundStatuses, i18n.InvoicesStatusAll),
		Status: q.Get(ui.FieldStatus), Companies: companyOptions(s.companies(ctx, m), q.Get(ui.FieldCompany))}
	if m.may(permRequestRefunds) {
		l.New = ui.CollNewPath(ui.CollRefunds, url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
		l.RequestRefund = ui.CollNewPath(ui.CollRequestRefund, nil)
	}
	params := gen.ListCustomerRefundsParams{PageSize: gen.NewOptInt32(refundPageSize), OrderBy: gen.NewOptString("requested_on desc")}
	setString(&params.Status, l.Status)
	status, valid := http.StatusOK, false
	if params.LegalEntityID, params.PageToken, valid = companyAndPage(q); !valid {
		l.Invalid, status = true, http.StatusBadRequest
	} else {
		res, err := s.API.ListCustomerRefunds(ctx, params)
		page, ok := readList[gen.CustomerRefundPage](s, w, r, p, m, "listCustomerRefunds", res, err, i18n.RefundListRefused, &l.Refusal, &status)
		if !ok {
			return
		}
		if page != nil {
			for _, f := range page.Items {
				l.Rows = append(l.Rows, ui.CustomerRefundRow{Path: refundPath(f.ID), Number: f.DocumentNumber, Requested: f.RequestedOn,
					Company: f.CompanyCode + " " + f.CompanyName, Customer: ui.PartyName{Number: f.CustomerNumber, Name: f.CustomerName},
					Memo: f.CustomerInvoiceNumber.Or(""), Amount: moneyOf(f.Amount), Status: labelOf(refundStatuses, f.Status)})
			}
			l.More = nextList(ui.CustomerRefundsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.CustomerRefunds(s.page(i18n.RefundTitle, ui.ArReceiptsPath, p, m), l))
}

// refundDoc is a refund's page.
func (s *Server) refundDoc(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showRefund(w, r, p, m, id, http.StatusOK, ui.RefundCancelForm{}, nil)
}

// showRefund reads the refund and renders its page with status: its
// cancellation fresh (the refund's current ETag, a new idempotency key)
// holding what was typed, and the API's refusal of what was asked.
func (s *Server) showRefund(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, cancel ui.RefundCancelForm,
	refused *ui.Refusal) {
	res, err := s.API.GetCustomerRefund(r.Context(), gen.GetCustomerRefundParams{ID: id})
	got, ok := res.(*gen.GetCustomerRefundOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getCustomerRefund", res, err, ui.CustomerRefundsPath, i18n.RefundDocTitle, i18n.RefundDocRefused, i18n.RefundBack)
		return
	}
	f := got.Response
	rp := refundPage(f, m)
	rp.Done, rp.Refusal = refundDone[r.URL.Query().Get("done")], refused
	if f.Status == "requested" && m.may(permRequestRefunds) {
		cancel.Action, cancel.CSRF, cancel.ETag, cancel.Key = refundPath(id)+"/"+ui.RefundCancel, p.CSRF, got.ETag.Or(etag.Format(f.Version)),
			uuid.NewString()
		rp.Cancel = &cancel
	}
	s.render(w, r, status, ui.CustomerRefund(s.page(i18n.RefundDocTitle, ui.ArReceiptsPath, p, m), rp))
}

// refundPage is the refund as its page shows it: the documents it names
// linked where the person may open them.
func refundPage(f gen.CustomerRefund, m me) ui.CustomerRefundPage {
	rp := ui.CustomerRefundPage{Number: f.DocumentNumber, Status: labelOf(refundStatuses, f.Status), Company: f.CompanyCode + " " + f.CompanyName,
		Customer: ui.PartyName{Number: f.CustomerNumber, Name: f.CustomerName}, Amount: moneyOf(f.Amount), Method: f.PaymentMethod.Or(""),
		Reference: f.Reference.Or(""), Requested: f.RequestedOn, Memo: f.CustomerInvoiceNumber.Or(""), Run: f.PaymentRunNumber.Or(""),
		Entry: f.JournalEntryNumber.Or(""), Paid: optionalDay(f.PaidOn), CancelReason: f.CancelReason.Or("")}
	if m.may(permReadSuppliers) {
		rp.CustomerPath = ui.CustomerPath(f.CustomerID.String())
	}
	if memo, ok := f.CustomerInvoiceID.Get(); ok {
		rp.MemoPath = arInvoicePath(memo)
	}
	if run, ok := f.PaymentRunID.Get(); ok && m.may(permReadRuns) {
		rp.RunPath = runPath(run)
	}
	if entry, ok := f.JournalEntryID.Get(); ok {
		rp.EntryPath = entryIf(m, entry)
	}
	for _, it := range f.Items {
		rp.Items = append(rp.Items, ui.CustomerRefundItem{Entry: entryIf(m, it.JournalEntryID), Number: it.JournalEntryNumber, Line: it.LineNo,
			Posted: it.PostingDate, Amount: moneyOf(it.Amount)})
	}
	return rp
}

// cancelRefund cancels the requested refund with the reason typed
// (cancelCustomerRefund) at the version the page was read at: done, its
// page says so; refused (a payment run paying it, a version passed), the
// page says why and keeps the reason.
func (s *Server) cancelRefund(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, refundPath(id), i18n.RefundBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	cancel := ui.RefundCancelForm{Reason: r.PostForm.Get(ui.FieldComment)}
	if cancel.ReasonError = reasonError(cancel.Reason, true); cancel.ReasonError == "" {
		cancel.ReasonError = textError(cancel.Reason, maxRefundReason)
	}
	if cancel.ReasonError != "" {
		s.showRefund(w, r, p, m, id, http.StatusUnprocessableEntity, cancel, nil)
		return
	}
	res, err := s.API.CancelCustomerRefund(r.Context(), &gen.ReasonInput{Reason: cancel.Reason},
		gen.CancelCustomerRefundParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.CancelCustomerRefundOKHeaders); ok {
		http.Redirect(w, r, refundPath(id)+"?done=cancelled", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "cancelCustomerRefund", res, err); show {
		s.showRefund(w, r, p, m, id, int(prob.Status), cancel, explainIn(refundProblems, i18n.RefundCancelRefused, prob, m))
	}
}

// refundCreditMemo asks for a refund of the posted credit memo's open
// credit (refundCustomerCreditMemo) at the memo's version: done, the
// person goes to the refund's page, which says so; refused (nothing open
// any longer, held by a run), the memo's page says why.
func (s *Server) refundCreditMemo(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.arAction(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.RefundCustomerCreditMemo(r.Context(), &gen.CustomerCreditMemoRefund{},
		gen.RefundCustomerCreditMemoParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if got, ok := res.(*gen.CustomerRefundHeaders); ok {
		http.Redirect(w, r, refundPath(got.Response.ID)+"?done=requested", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "refundCustomerCreditMemo", res, err); show {
		s.showArInvoice(w, r, p, m, id, int(prob.Status), arTyped{}, explainIn(refundProblems, i18n.RefundRefused, prob, m))
	}
}

// memoRefundOffer is a posted credit memo's refund for a person who may
// ask for one, at the memo's version; nil otherwise. Whether any of its
// credit is still open is the API's to say.
func memoRefundOffer(inv gen.CustomerInvoice, p *person, m me, tag string) *ui.RefundOffer {
	if inv.Kind != "credit_memo" || inv.Status != "posted" || !m.may(permRequestRefunds) {
		return nil
	}
	return &ui.RefundOffer{Action: ui.ArInvoiceActionPath(inv.ID.String(), ui.ArInvoiceRefund), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
}

// onAccountItem is the journal line of what the payment left on its
// customer's account, while all of it is still open: a credit the
// customer may be paid back; ok is false otherwise (nothing left, some
// of it applied since, which leaves another item open, or no line named).
func onAccountItem(ip gen.IncomingPayment) (gen.ClearingItemRef, bool) {
	oa, has := ip.OnAccount.Get()
	year, yok := oa.FiscalYear.Get()
	entry, eok := oa.JournalEntryID.Get()
	line, lok := oa.LineNo.Get()
	if !has || !yok || !eok || !lok || ui.Zero(oa.OpenAmount.Amount) || oa.OpenAmount.Amount != oa.Amount.Amount {
		return gen.ClearingItemRef{}, false
	}
	return gen.ClearingItemRef{FiscalYear: year, JournalEntryID: entry, LineNo: line}, true
}

// refundOnAccount asks for a refund of what the payment left on its
// customer's account (createCustomerRefund of that one item), read from
// the payment again: done, the person goes to the refund's page; refused
// (the credit applied or held meanwhile), the payment's page says why.
func (s *Server) refundOnAccount(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	key, ok := s.formKey(w, r, arReceiptPath(id), i18n.ArReceiptBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	res, err := s.API.GetIncomingPayment(r.Context(), gen.GetIncomingPaymentParams{ID: id})
	got, ok := res.(*gen.GetIncomingPaymentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getIncomingPayment", res, err, ui.ArReceiptsPath, i18n.ArReceiptDocTitle, i18n.ArReceiptDocRefused, i18n.ArReceiptBack)
		return
	}
	ip := got.Response
	item, open := onAccountItem(ip)
	if !open {
		s.showArReceipt(w, r, p, m, id, http.StatusConflict, arReceiptTyped{}, &ui.Refusal{Title: i18n.RefundRefused, Message: i18n.RefundNothingOpen})
		return
	}
	res2, err := s.API.CreateCustomerRefund(r.Context(), &gen.CustomerRefundCreate{LegalEntityID: ip.LegalEntityID, CustomerID: ip.CustomerID,
		Items: []gen.ClearingItemRef{item}}, gen.CreateCustomerRefundParams{IdempotencyKey: key})
	if made, ok := res2.(*gen.CustomerRefundHeaders); ok {
		http.Redirect(w, r, refundPath(made.Response.ID)+"?done=requested", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createCustomerRefund", res2, err); show {
		s.showArReceipt(w, r, p, m, id, int(prob.Status), arReceiptTyped{}, explainIn(refundProblems, i18n.RefundRefused, prob, m))
	}
}

// refundsLink is the refunds' list of the company the incoming payments'
// list is filtered by, for a person who may read receivables.
func refundsLink(q url.Values) string {
	return ui.CustomerRefundsFor(url.Values{ui.FieldCompany: {q.Get(ui.FieldCompany)}})
}
