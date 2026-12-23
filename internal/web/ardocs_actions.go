package web

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The decisions on a receivables document (lane scrcoll): a down
// payment received as a receipt waiting on the house bank's account,
// cleared against a posted invoice, its latest clearing reversed, its
// receipt reversed, or the request cancelled; a refund cancelled. Each is
// offered in the statuses the API takes it in, to a person whose
// permissions hold its operation's, at the document's ETag with the
// form's own key; the API decides.

// The fields of the decisions' forms besides the shared ones.
const (
	fieldArReceipt = "receipt"
	fieldArInvoice = "invoice"
	fieldArAmount  = "amount"
	fieldArReason  = "reason"
)

// arAction is one decision: its document's kind, its route's verb, its
// operation and permission, the statuses it is offered in, its texts and
// its fields.
type arAction struct {
	kind, verb, op, perm string
	statuses             []string
	danger, primary      bool
	title, help, button  i18n.Key
	done                 string
}

// arActions are the decisions, in the order a page offers them.
var arActions = []arAction{
	{kind: ui.ArDownPayments, verb: "receive", op: "receiveCustomerDownPayment", perm: permApplyArReceipts, statuses: []string{"requested"},
		primary: true, title: i18n.ArDocReceiveTitle, help: i18n.ArDocReceiveHint, button: i18n.ArDocReceiveButton, done: "received"},
	{kind: ui.ArDownPayments, verb: "clear", op: "clearCustomerDownPayment", perm: permApplyArReceipts, statuses: []string{"received"},
		primary: true, title: i18n.ArDocClearTitle, help: i18n.ArDocClearHint, button: i18n.ArDocClearButton, done: "cleared"},
	{kind: ui.ArDownPayments, verb: "reverse-clearing", op: "reverseCustomerDownPaymentClearing", perm: permApplyArReceipts,
		statuses: []string{"received", "cleared"}, danger: true, title: i18n.ArDocReverseClearingTitle, help: i18n.ArDocReverseClearingHint,
		button: i18n.ArDocReverseClearingButton, done: "clearing-reversed"},
	{kind: ui.ArDownPayments, verb: "reverse", op: "reverseCustomerDownPayment", perm: permApplyArReceipts, statuses: []string{"received"},
		danger: true, title: i18n.ArDocReverseTitle, help: i18n.ArDocReverseHint, button: i18n.ArDocReverseButton, done: "reversed"},
	{kind: ui.ArDownPayments, verb: "cancel", op: "cancelCustomerDownPayment", perm: permRequestDownPayments, statuses: []string{"requested"},
		danger: true, title: i18n.ArDocCancelTitle, help: i18n.ArDocCancelHint, button: i18n.ArDocCancelButton, done: "cancelled"},
	{kind: ui.ArRefunds, verb: "cancel", op: "cancelCustomerRefund", perm: permRequestRefunds, statuses: []string{"requested"},
		danger: true, title: i18n.ArDocRefundCancelTitle, help: i18n.ArDocRefundCancelHint, button: i18n.ArDocRefundCancelButton, done: "cancelled"},
}

// arDocDone are the notices of what was just done to a document.
var arDocDone = map[string]i18n.Key{"received": i18n.ArDocDoneReceived, "cleared": i18n.ArDocDoneCleared,
	"clearing-reversed": i18n.ArDocDoneClearingReversed, "reversed": i18n.ArDocDoneReversed, "cancelled": i18n.ArDocDoneCancelled,
	"requested": i18n.ArDocDoneRequested, "posted": i18n.ArDocDonePosted}

// arDocTyped is what the person sent in one of the page's forms, and what is
// wrong with it by field: that form is drawn again with it.
type arDocTyped struct {
	verb   string
	values map[string]string
	errs   map[string]i18n.Key
}

// fail says what is wrong with a field.
func (t *arDocTyped) fail(field string, k i18n.Key) {
	if t.errs == nil {
		t.errs = map[string]i18n.Key{}
	}
	t.errs[field] = k
}

// arDocState is what a document's decisions depend on: its status, its
// company, customer and currency, and whether a clearing is in force.
type arDocState struct {
	status, currency  string
	company, customer uuid.UUID
	clearing          bool
}

// arStateOf is the document's state.
func arStateOf(doc any) arDocState {
	switch d := doc.(type) {
	case gen.CustomerDownPayment:
		active := slices.ContainsFunc(d.Clearings, func(c gen.CustomerDownPaymentClearing) bool { return c.Status == "active" })
		return arDocState{status: d.Status, currency: d.Amount.Currency, company: d.LegalEntityID, customer: d.CustomerID, clearing: active}
	case gen.CustomerRefund:
		return arDocState{status: d.Status, currency: d.Amount.Currency, company: d.LegalEntityID, customer: d.CustomerID}
	}
	return arDocState{}
}

// arDocActions are the person's decisions on the document, each fresh or,
// for the one sent back, with what was typed.
func (s *Server) arDocActions(r *http.Request, p *person, m me, kind string, doc any, tag string, typed *arDocTyped) []ui.ArAction {
	st := arStateOf(doc)
	var out []ui.ArAction
	for _, a := range arActions {
		if a.kind != kind || !slices.Contains(a.statuses, st.status) || !m.may(a.perm) || (a.verb == "reverse-clearing" && !st.clearing) {
			continue
		}
		t := arDocTyped{}
		if typed != nil && typed.verb == a.verb {
			t = *typed
		}
		out = append(out, ui.ArAction{ID: "ar-" + a.verb, Action: ui.ArDocPath(kind, r.PathValue("id")) + "/" + a.verb, CSRF: p.CSRF, ETag: tag,
			Key: uuid.NewString(), Title: a.title, Help: a.help, Button: a.button, Danger: a.danger, Primary: a.primary,
			Currency: st.currency, Fields: s.arFields(r.Context(), a.verb, st, t)})
	}
	return out
}

// arFields are a decision's fields holding what was typed: the receipt
// or the invoice chosen among those the API lists for the company and
// customer, an amount in the document's currency, a posting date, a
// reason.
func (s *Server) arFields(ctx context.Context, verb string, st arDocState, t arDocTyped) []ui.ArField {
	field := func(kind, name string, label, help i18n.Key, optional bool) ui.ArField {
		return ui.ArField{Kind: kind, Name: name, Label: label, Help: help, Value: t.values[name], Optional: optional, Error: t.errs[name]}
	}
	posting := field(ds.DateField, ui.FieldPostingDate, i18n.ArDocPostingDate, i18n.ArDocPostingDateHint, true)
	switch verb {
	case "receive":
		receipt := field(ds.SelectField, fieldArReceipt, i18n.ArDocReceipt, i18n.ArDocReceiptHint, false)
		receipt.Options = s.dpReceiptChoices(ctx, st)
		return []ui.ArField{receipt, posting}
	case "clear":
		invoice := field(ds.SelectField, fieldArInvoice, i18n.ArDocInvoice, i18n.ArDocInvoiceHint, false)
		invoice.Options = s.dpInvoiceChoices(ctx, st)
		amount := field(ds.AmountField, fieldArAmount, i18n.ArDocAmount, i18n.ArDocClearAmountHint, true)
		amount.Unit = st.currency
		return []ui.ArField{invoice, amount, posting}
	case "reverse-clearing":
		return nil
	default:
		return []ui.ArField{field(ds.TextAreaField, fieldArReason, i18n.CollectionReason, i18n.ActionReasonHint, false)}
	}
}

// dpReceiptChoices are the receipts waiting on the company's house banks
// in the down payment's currency (a page, the API's largest), each by its
// entry's number, date and amount; none when they cannot be read (logged:
// the form then offers none and the API is not asked).
func (s *Server) dpReceiptChoices(ctx context.Context, st arDocState) []ui.Option {
	res, err := s.API.ListUnappliedReceipts(ctx, gen.ListUnappliedReceiptsParams{LegalEntityID: st.company,
		Currency: gen.NewOptString(st.currency), PageSize: gen.NewOptInt32(maxCollPeople)})
	page, ok := res.(*gen.UnappliedReceiptPage)
	if !ok {
		s.warnUnread(ctx, "web: the unapplied receipts could not be read", "listUnappliedReceipts", res, err)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, ui.Option{Value: it.JournalEntryID.String(), Text: strings.Join([]string{it.JournalEntryNumber,
			it.PostingDate.Format("2006-01-02"), it.Amount.Amount + " " + it.Amount.Currency}, " · ")})
	}
	return out
}

// dpInvoiceChoices are the customer's posted invoices in the company (a
// page, the API's largest), each by its number, date and gross amount;
// none when they cannot be read (logged).
func (s *Server) dpInvoiceChoices(ctx context.Context, st arDocState) []ui.Option {
	res, err := s.API.ListCustomerInvoices(ctx, gen.ListCustomerInvoicesParams{LegalEntityID: gen.NewOptUUID(st.company),
		CustomerID: gen.NewOptUUID(st.customer), Status: gen.NewOptString("posted"), Kind: gen.NewOptString("invoice"),
		PageSize: gen.NewOptInt32(maxCollPeople)})
	page, ok := res.(*gen.CustomerInvoicePage)
	if !ok {
		s.warnUnread(ctx, "web: the customer's invoices could not be read", "listCustomerInvoices", res, err)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, it := range page.Items {
		out = append(out, ui.Option{Value: it.ID.String(), Text: strings.Join([]string{it.DocumentNumber, it.InvoiceDate.Format("2006-01-02"),
			it.GrossAmount.Amount + " " + it.GrossAmount.Currency}, " · ")})
	}
	return out
}

// arAct takes the decision at the version the page was read at: done,
// the page says so; what was typed wrong, or refused, the page shows the
// form again with it and says why.
func (s *Server) arAct(a arAction) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		back := ui.ArDocPath(a.kind, id.String())
		ifMatch, key, ok := s.formFields(w, r, back, i18n.CollRecBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := &arDocTyped{verb: a.verb, values: map[string]string{}}
		for _, name := range []string{fieldArReceipt, fieldArInvoice, fieldArAmount, fieldArReason, ui.FieldPostingDate, ui.FieldCurrency} {
			t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
		}
		res, err, sent := s.arSend(r, a, id, ifMatch, key, t)
		if !sent {
			s.showArDoc(w, r, p, m, a.kind, id, http.StatusUnprocessableEntity, nil, t)
			return
		}
		if arDoneAnswer(res) {
			http.Redirect(w, r, back+"?done="+a.done, http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, a.op, res, err); show {
			s.showArDoc(w, r, p, m, a.kind, id, int(prob.Status), explainIn(i18n.ArDocProblems, i18n.CollRecActRefused, prob, m), t)
		}
	}
}

// arDoneAnswer says whether the answer is the decision taken: the down
// payment's decisions all answer with one type, the refund's with its own.
func arDoneAnswer(res any) bool {
	switch res.(type) {
	case *gen.CancelCustomerDownPaymentOKHeaders, *gen.CancelCustomerRefundOKHeaders:
		return true
	}
	return false
}

// arSend checks what was typed and sends the decision; sent is false,
// nothing sent, when something typed is wrong (said at its field).
func (s *Server) arSend(r *http.Request, a arAction, id uuid.UUID, ifMatch, key string, t *arDocTyped) (any, error, bool) {
	ctx, v := r.Context(), t.values
	posting, why := dateParam(v[ui.FieldPostingDate])
	if why != "" {
		t.fail(ui.FieldPostingDate, why)
	}
	switch a.kind + " " + a.verb {
	case ui.ArDownPayments + " receive":
		receipt, err := uuid.Parse(v[fieldArReceipt])
		if err != nil {
			t.fail(fieldArReceipt, i18n.ArDocReceiptNeeded)
		}
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.ReceiveCustomerDownPayment(ctx, &gen.CustomerDownPaymentReceive{ReceiptJournalEntryID: receipt, PostingDate: posting},
			gen.ReceiveCustomerDownPaymentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return res, err, true
	case ui.ArDownPayments + " clear":
		body := arClearBody(r, t, posting)
		if t.errs != nil {
			return nil, nil, false
		}
		res, err := s.API.ClearCustomerDownPayment(ctx, &body, gen.ClearCustomerDownPaymentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return res, err, true
	case ui.ArDownPayments + " reverse-clearing":
		res, err := s.API.ReverseCustomerDownPaymentClearing(ctx, gen.ReverseCustomerDownPaymentClearingParams{ID: id, IfMatch: ifMatch,
			IdempotencyKey: key})
		return res, err, true
	}
	return s.arSendReason(r, a, id, ifMatch, key, t)
}

// arClearBody is the clearing to send: the invoice chosen, the amount
// typed in the down payment's currency (none: what the API defaults to),
// the posting date.
func arClearBody(r *http.Request, t *arDocTyped, posting gen.OptDate) gen.CustomerDownPaymentClear {
	body := gen.CustomerDownPaymentClear{PostingDate: posting}
	invoice, err := uuid.Parse(t.values[fieldArInvoice])
	if err != nil {
		t.fail(fieldArInvoice, i18n.ArDocInvoiceNeeded)
	}
	body.CustomerInvoiceID = invoice
	if typed := t.values[fieldArAmount]; typed != "" {
		loc, _ := i18n.From(r.Context()) // every request has its locale (localized)
		amount, valid := loc.Amount(typed)
		if !valid {
			t.fail(fieldArAmount, i18n.CollectionAmountInvalid)
		}
		body.Amount = gen.NewOptMoney(gen.Money{Amount: amount, Currency: t.values[ui.FieldCurrency]})
	}
	return body
}

// arSendReason sends a decision taken with a reason: a down payment's
// cancellation or reversal, a refund's cancellation.
func (s *Server) arSendReason(r *http.Request, a arAction, id uuid.UUID, ifMatch, key string, t *arDocTyped) (any, error, bool) {
	reason := t.values[fieldArReason]
	why := reasonError(reason, true)
	if why == "" {
		why = textError(reason, maxContactNote)
	}
	if why != "" {
		t.fail(fieldArReason, why)
		return nil, nil, false
	}
	ctx, body := r.Context(), &gen.ReasonInput{Reason: reason}
	switch a.kind + " " + a.verb {
	case ui.ArDownPayments + " reverse":
		res, err := s.API.ReverseCustomerDownPayment(ctx, body, gen.ReverseCustomerDownPaymentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return res, err, true
	case ui.ArDownPayments + " cancel":
		res, err := s.API.CancelCustomerDownPayment(ctx, body, gen.CancelCustomerDownPaymentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return res, err, true
	default:
		res, err := s.API.CancelCustomerRefund(ctx, body, gen.CancelCustomerRefundParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return res, err, true
	}
}
