package web

import (
	"cmp"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A customer document's page (getCustomerInvoice) and its actions: a
// draft is posted (postCustomerInvoice) or, when a person entered it,
// cancelled with a reason (cancelCustomerInvoice), a posted credit or debit memo
// entered in receivables is reversed with a reason
// (reverseCustomerInvoice). An invoice is not reversed but corrected by a
// credit memo, which the page links to the form of; a memo a billing
// document, a credit memo request or a dunning run entered is reversed
// where it was entered (the API's receivables.invoice_not_reversible and
// receivables.entered_from_source): neither is offered. Each action is a
// real form with the document's ETag as If-Match and its own idempotency
// key; refused, the page is drawn again, fresh from the API, with the
// refusal and what was typed.

// arInvoiceDone is the notice of each action done.
var arInvoiceDone = map[string]i18n.Key{"created": i18n.ArInvoiceDoneCreated, "posted": i18n.ArInvoiceDonePosted,
	"reversed": i18n.ArInvoiceDoneReversed, "cancelled": i18n.ArInvoiceDoneCancelled, "rendered": i18n.ArInvoiceDoneRendered, "sent": i18n.ArInvoiceDoneSent,
	"changed": i18n.ArDocDoneChanged}

// maxArReason is the most characters a reversal's reason has
// (CustomerInvoiceReverse.reason).
const maxArReason = 200

// arTyped is what the person sent with an action, kept when it is
// refused, and what is wrong with it.
type arTyped struct {
	reason, date, code, text, connector, businessType  string
	reasonErr, dateErr, codeErr, textErr, connectorErr i18n.Key
	typeErr                                            i18n.Key
	cancel                                             string // a cancellation's reason
	cancelErr                                          i18n.Key
	more                                               *arDocTyped // lane scrcoll's: a relief's form
}

// arInvoice is a document's page.
func (s *Server) arInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showArInvoice(w, r, p, m, id, http.StatusOK, arTyped{}, nil)
}

// showArInvoice reads the document and renders its page with status: its
// forms fresh (its current ETag, new idempotency keys) holding what the
// person typed, and the API's refusal of what they asked.
func (s *Server) showArInvoice(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, t arTyped, refused *ui.Refusal) {
	res, err := s.API.GetCustomerInvoice(r.Context(), gen.GetCustomerInvoiceParams{ID: id})
	got, ok := res.(*gen.GetCustomerInvoiceOKHeaders)
	if !ok {
		s.unread(w, r, p, m, unreadable{op: "getCustomerInvoice", res: res, err: err, title: i18n.ArInvoiceNav, nav: ui.ArInvoicesPath,
			heading: i18n.ArInvoiceRefused, backText: i18n.ArInvoiceBack})
		return
	}
	inv := got.Response
	ip := arInvoicePage(inv, m)
	ip.Done, ip.Refusal = arInvoiceDone[r.URL.Query().Get("done")], refused
	tag := got.ETag.Or(etag.Format(inv.Version))
	arInvoiceForms(&ip, inv, p, m, tag, t)
	ip.Refund = memoRefundOffer(inv, p, m, tag)
	s.arInvoiceMore(r, &ip, inv, p, m, tag, t.more)
	if ip.EInvoice, ok = s.arEInvoicePanel(w, r, p, m, inv, t); !ok {
		return
	}
	s.render(w, r, status, ui.ArInvoice(s.page(i18n.ArInvoiceNav, ui.ArInvoicesPath, p, m), ip))
}

// arInvoicePage is the document as its page shows it: what the API says
// of it and the documents it links to, those the person may open.
func arInvoicePage(inv gen.CustomerInvoice, m me) ui.ArInvoicePage {
	ip := ui.ArInvoicePage{Number: inv.DocumentNumber, Kind: labelOf(arInvoiceKinds, inv.Kind), Status: labelOf(arInvoiceStatuses, inv.Status),
		Company: inv.CompanyName, Customer: codeName(inv.CustomerNumber, inv.CustomerName), Date: inv.InvoiceDate, Posting: optionalDay(inv.PostingDate),
		Due: optionalDay(inv.NetDueDate), Term: inv.PaymentTermCode.Or(""), Net: moneyOf(inv.NetAmount), Tax: moneyOf(inv.TaxAmount),
		Gross: moneyOf(inv.GrossAmount), Reference: inv.ReferenceInvoiceNumber.Or(""), Source: inv.SourceDocumentNumber.Or(""),
		Entry: inv.JournalEntryNumber.Or(""), Reversal: inv.ReversalEntryNumber.Or(""), ReversalDate: optionalDay(inv.ReversalPostingDate),
		ReversalReason: inv.ReversalReason.Or(""), CancellationReason: inv.CancellationReason.Or(""), Audit: auditLink(m, inv.ID), Statement: ui.ReceivablesStatementFor(inv.CustomerID.String(), inv.LegalEntityID.String())}
	if soldTo, ok := inv.SoldToID.Get(); ok { // the customer pays for another party's order (V251)
		ip.SoldTo = cmp.Or(codeName(inv.SoldToNumber.Or(""), inv.SoldToName.Or("")), soldTo.String())
	}
	for _, it := range inv.Items {
		ip.Items = append(ip.Items, ui.ArInvoiceItem{No: it.ItemNo, Description: it.Description.Or(""), Account: codeName(it.AccountNumber, it.AccountName),
			TaxCode: it.TaxCode.Or(""), Region: it.TaxJurisdiction.Or(""), CostCenter: it.CostCenterCode.Or(""), ProfitCenter: it.ProfitCenterCode.Or(""),
			Net: moneyOf(it.NetAmount), Tax: moneyOf(it.TaxAmount), Gross: moneyOf(it.GrossAmount)})
	}
	if ref, ok := inv.ReferenceInvoiceID.Get(); ok {
		ip.ReferencePath = arInvoicePath(ref)
	}
	if entry, ok := inv.JournalEntryID.Get(); ok && m.may(permReadEntries) {
		ip.EntryPath = entryPath(entry)
	}
	if reversal, ok := inv.ReversalEntryID.Get(); ok && m.may(permReadEntries) {
		ip.ReversalPath = entryPath(reversal)
	}
	if m.may(permReadSuppliers) {
		ip.CustomerPath = ui.CustomerPath(inv.CustomerID.String())
	}
	if inv.Kind == "invoice" && inv.Status == "posted" {
		ip.Memos = ui.ArInvoicesFor(url.Values{ui.FieldArInvoiceReference: {inv.ID.String()}})
		if m.may(permWriteArInvoices) {
			ip.NewMemo = ui.NewArInvoiceFor(url.Values{ui.FieldCompany: {inv.LegalEntityID.String()}, ui.FieldArInvoiceKind: {"credit_memo"},
				ui.FieldArInvoiceCustomerNumber: {inv.CustomerNumber}, ui.FieldCurrency: {inv.Currency}, ui.FieldArInvoiceReferenceNumber: {inv.DocumentNumber}})
		}
	}
	return ip
}

// arInvoiceForms are the document's actions the person may take in its
// status: a draft's posting; a draft's cancellation, to whoever may enter
// documents, unless another context entered it; a posted memo's reversal,
// unless another context entered it.
func arInvoiceForms(ip *ui.ArInvoicePage, inv gen.CustomerInvoice, p *person, m me, tag string, t arTyped) {
	id := inv.ID.String()
	if inv.Status == "draft" && !inv.SourceDocumentID.Set && m.may(permWriteArInvoices) {
		ip.Cancel = &ui.ArInvoiceCancelForm{Action: ui.ArInvoiceActionPath(id, ui.ArInvoiceCancel), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Reason: t.cancel, ReasonError: t.cancelErr}
	}
	if !m.may(permPostArInvoices) {
		return
	}
	switch {
	case inv.Status == "draft":
		ip.Post = &ui.ArInvoicePostForm{Action: ui.ArInvoiceActionPath(id, ui.ArInvoicePost), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Date: t.date, DateError: t.dateErr}
	case inv.Status == "posted" && inv.Kind != "invoice" && !inv.SourceDocumentID.Set:
		ip.Reverse = &ui.ArInvoiceReverseForm{Action: ui.ArInvoiceActionPath(id, ui.ArInvoiceReverse), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Reason: t.reason, Date: t.date, ReasonError: t.reasonErr, DateError: t.dateErr}
	}
}

// arAction is what an action's form sent: its If-Match, its key, and the
// document it acts on; ok is false when the answer is written.
func (s *Server) arAction(w http.ResponseWriter, r *http.Request, p *person) (id uuid.UUID, ifMatch, key string, m me, ok bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return id, "", "", me{}, false
	}
	if ifMatch, key, ok = s.formFields(w, r, arInvoicePath(id), i18n.ArInvoiceBack); !ok {
		return id, "", "", me{}, false
	}
	m, ok = s.whoami(w, r, p)
	return id, ifMatch, key, m, ok
}

// arDate is an action's optional posting date as typed, and its error.
func arDate(t *arTyped) gen.OptDate {
	t.date = strings.TrimSpace(t.date)
	date, dateErr := dateParam(t.date)
	if dateErr != "" {
		t.dateErr = i18n.ActionDateInvalid
	}
	return date
}

// postArInvoice posts the draft (postCustomerInvoice): done, its page
// says so; refused, it is rendered again with the refusal and the date.
func (s *Server) postArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.arAction(w, r, p)
	if !ok {
		return
	}
	t := arTyped{date: r.PostForm.Get(ui.FieldPostingDate)}
	date := arDate(&t)
	if t.dateErr != "" {
		s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	var body gen.OptCustomerInvoicePost
	if date.Set {
		body = gen.NewOptCustomerInvoicePost(gen.CustomerInvoicePost{PostingDate: date})
	}
	res, err := s.API.PostCustomerInvoice(r.Context(), body, gen.PostCustomerInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.arActed(w, r, p, m, id, t, "postCustomerInvoice", "posted", res, err)
}

// reverseArInvoice reverses the posted memo with the reason typed
// (reverseCustomerInvoice): done, its page says so; refused, it is
// rendered again with the refusal, the reason and the date.
func (s *Server) reverseArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.arAction(w, r, p)
	if !ok {
		return
	}
	t := arTyped{reason: r.PostForm.Get(ui.FieldComment), date: r.PostForm.Get(ui.FieldPostingDate)}
	date := arDate(&t)
	switch {
	case strings.TrimSpace(t.reason) == "":
		t.reasonErr = i18n.ActionReasonNeeded
	case utf8.RuneCountInString(t.reason) > maxArReason:
		t.reasonErr = i18n.ArInvoiceReasonTooLong
	}
	if t.reasonErr != "" || t.dateErr != "" {
		s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.ReverseCustomerInvoice(r.Context(), &gen.CustomerInvoiceReverse{Reason: t.reason, PostingDate: date},
		gen.ReverseCustomerInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.arActed(w, r, p, m, id, t, "reverseCustomerInvoice", "reversed", res, err)
}

// cancelArInvoice cancels the draft with the reason typed
// (cancelCustomerInvoice): done, its page says so; refused, it is
// rendered again with the refusal and the reason.
func (s *Server) cancelArInvoice(w http.ResponseWriter, r *http.Request, p *person) {
	id, ifMatch, key, m, ok := s.arAction(w, r, p)
	if !ok {
		return
	}
	t := arTyped{cancel: r.PostForm.Get(ui.FieldComment)}
	switch {
	case strings.TrimSpace(t.cancel) == "":
		t.cancelErr = i18n.ActionReasonNeeded
	case utf8.RuneCountInString(t.cancel) > maxArReason:
		t.cancelErr = i18n.ArInvoiceReasonTooLong
	}
	if t.cancelErr != "" {
		s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	res, err := s.API.CancelCustomerInvoice(r.Context(), &gen.CustomerInvoiceCancel{Reason: t.cancel},
		gen.CancelCustomerInvoiceParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	s.arActed(w, r, p, m, id, t, "cancelCustomerInvoice", "cancelled", res, err)
}

// arActed answers an action on the document: done (the document as the
// API answered it), the page with the notice done; refused, the page
// again with the refusal and what was typed.
func (s *Server) arActed(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, t arTyped, op, done string, res any, err error) {
	if _, ok := res.(*gen.UpdateCustomerInvoiceOKHeaders); ok {
		http.Redirect(w, r, arInvoicePath(id)+"?done="+done, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, op, res, err); show {
		s.showArInvoice(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.ArInvoiceProblems, i18n.ArInvoiceActionRefused, prob, m))
	}
}
