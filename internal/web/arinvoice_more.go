package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A customer document's page's decisions added by lane scrcoll: a posted
// credit memo's refund (refundCustomerCreditMemo), a posted invoice's bad
// debt relief once a dispute case wrote it off (createBadDebtRelief), the
// way to change a draft (arinvoice_edit.go) and to the invoice's reliefs.

// The verbs of the decisions' routes under the document's page.
const (
	arInvoiceRefund = "refund"
	arInvoiceRelief = "bad-debt-relief"
)

// The fields of the decisions' forms.
const (
	fieldArMethod    = "payment_method"
	fieldArReference = "reference"
	fieldArWriteOff  = "write_off"
	fieldArTaxCode   = "tax_code"
	fieldArNotified  = "notified_on"
)

// arInvoiceMore fills the page's decisions, fresh or, for the one sent
// back, with what was typed, and its links.
func (s *Server) arInvoiceMore(r *http.Request, ip *ui.ArInvoicePage, inv gen.CustomerInvoice, p *person, m me, tag string, typed *arDocTyped) {
	id := inv.ID.String()
	t := arDocTyped{}
	if typed != nil {
		t = *typed
	}
	field := func(kind, name string, label, help i18n.Key, optional bool) ui.ArField {
		return ui.ArField{Kind: kind, Name: name, Label: label, Help: help, Value: t.values[name], Optional: optional, Error: t.errs[name]}
	}
	action := func(verb string, title, help, button i18n.Key, fields ...ui.ArField) ui.ArAction {
		return ui.ArAction{ID: "ar-" + verb, Action: ui.ArInvoiceActionPath(id, verb), CSRF: p.CSRF, ETag: tag, Key: uuid.NewString(),
			Title: title, Help: help, Button: button, Fields: fields}
	}
	if inv.Status == "draft" && !inv.SourceDocumentID.Set && m.may(permWriteArInvoices) {
		ip.Edit = ui.ArInvoiceActionPath(id, ui.ArInvoiceEdit)
	}
	if inv.Status != "posted" {
		return
	}
	if inv.Kind == "credit_memo" && m.may(permRequestRefunds) {
		ip.More = append(ip.More, action(arInvoiceRefund, i18n.ArDocMemoRefundTitle, i18n.ArDocMemoRefundHint, i18n.ArDocMemoRefundButton,
			field(ds.TextField, fieldArMethod, i18n.ArDocPaymentMethod, i18n.ArDocPaymentMethodHint, true),
			field(ds.TextField, fieldArReference, i18n.ArDocReference, i18n.ArDocMemoReferenceHint, true)))
	}
	if inv.Kind != "invoice" {
		return
	}
	ip.Reliefs = ui.ArDocListPath(ui.ArReliefs, url.Values{ui.FieldArInvoiceID: {id}})
	if !m.may(permPostArInvoices) || !m.may(permReadDisputes) {
		return
	}
	if offs := s.writeOffChoices(r.Context(), inv); len(offs) > 0 {
		writeOff := field(ds.SelectField, fieldArWriteOff, i18n.ArDocWriteOff, i18n.ArDocWriteOffHint, false)
		writeOff.Options = offs
		ip.More = append(ip.More, action(arInvoiceRelief, i18n.ArDocReliefFormTitle, i18n.ArDocReliefFormHint, i18n.ArDocReliefFormButton, writeOff,
			field(ds.TextField, fieldArTaxCode, i18n.ArDocTaxCode, i18n.ArDocReliefTaxCodeHint, false),
			field(ds.DateField, fieldArNotified, i18n.ArDocNotifiedOn, i18n.ArDocNotifiedHint, true),
			field(ds.DateField, ui.FieldPostingDate, i18n.ArDocPostingDate, i18n.ArDocPostingDateHint, true)))
	}
}

// writeOffChoices are the write-offs of the invoice by its customer's
// accepted dispute cases (a page, the API's largest), each by its case's
// document and its entry's number; none when they cannot be read
// (logged).
func (s *Server) writeOffChoices(ctx context.Context, inv gen.CustomerInvoice) []ui.Option {
	entry, posted := inv.JournalEntryID.Get()
	if !posted {
		return nil
	}
	res, err := s.API.ListDisputeCases(ctx, gen.ListDisputeCasesParams{LegalEntityID: gen.NewOptUUID(inv.LegalEntityID),
		CustomerID: gen.NewOptUUID(inv.CustomerID), Status: gen.NewOptString("accepted"), PageSize: gen.NewOptInt32(maxCollPeople)})
	page, ok := res.(*gen.DisputeCasePage)
	if !ok {
		s.warnUnread(ctx, "web: the invoice's dispute cases could not be read", "listDisputeCases", res, err)
		return nil
	}
	var out []ui.Option
	for _, c := range page.Items {
		off, wrote := c.WriteOffJournalEntryID.Get()
		ofInvoice := slices.ContainsFunc(c.Items, func(it gen.DisputeCaseItem) bool { return it.JournalEntryID == entry })
		if wrote && ofInvoice {
			out = append(out, ui.Option{Value: off.String(), Text: c.DocumentNumber + " · " + c.WriteOffJournalEntryNumber.Or(off.String())})
		}
	}
	return out
}

// arInvoiceAct takes one of the decisions: done, the person goes to the
// refund or the relief it made; what was typed wrong, or refused, the
// document's page shows the form again with it and says why.
func (s *Server) arInvoiceAct(verb string) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			s.notFound(w, r)
			return
		}
		ifMatch, key, ok := s.formFields(w, r, arInvoicePath(id), i18n.ArInvoiceBack)
		if !ok {
			return
		}
		m, ok := s.whoami(w, r, p)
		if !ok {
			return
		}
		t := &arDocTyped{verb: verb, values: map[string]string{}}
		for _, name := range []string{fieldArMethod, fieldArReference, fieldArWriteOff, fieldArTaxCode, fieldArNotified, ui.FieldPostingDate} {
			t.values[name] = strings.TrimSpace(r.PostForm.Get(name))
		}
		op, res, err, sent := s.arInvoiceSend(r, verb, id, ifMatch, key, t)
		if !sent {
			s.showArInvoice(w, r, p, m, id, http.StatusUnprocessableEntity, arTyped{more: t}, nil)
			return
		}
		switch got := res.(type) {
		case *gen.CustomerRefundHeaders:
			http.Redirect(w, r, ui.ArDocPath(ui.ArRefunds, got.Response.ID.String())+"?done=requested", http.StatusSeeOther)
			return
		case *gen.BadDebtReliefHeaders:
			http.Redirect(w, r, ui.ArDocPath(ui.ArReliefs, got.Response.ID.String())+"?done=posted", http.StatusSeeOther)
			return
		}
		if prob, show := s.refusal(w, r, p, op, res, err); show {
			s.showArInvoice(w, r, p, m, id, int(prob.Status), arTyped{more: t}, explainIn(i18n.ArDocProblems, i18n.CollRecActRefused, prob, m))
		}
	}
}

// arInvoiceSend checks what was typed and sends the decision: its
// operation, the answer, and whether it was sent (false: something typed
// is wrong, said at its field).
func (s *Server) arInvoiceSend(r *http.Request, verb string, id uuid.UUID, ifMatch, key string, t *arDocTyped) (string, any, error, bool) {
	ctx, v := r.Context(), t.values
	var reference gen.OptString
	if v[fieldArReference] != "" {
		if why := textError(v[fieldArReference], maxArReference); why != "" {
			t.fail(fieldArReference, why)
		}
		reference = gen.NewOptString(v[fieldArReference])
	}
	if verb == arInvoiceRefund {
		if t.errs != nil {
			return "", nil, nil, false
		}
		body := gen.CustomerCreditMemoRefund{Reference: reference}
		setString(&body.PaymentMethod, v[fieldArMethod])
		res, err := s.API.RefundCustomerCreditMemo(ctx, &body, gen.RefundCustomerCreditMemoParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
		return "refundCustomerCreditMemo", res, err, true
	}
	body := gen.BadDebtReliefCreate{CustomerInvoiceID: id, TaxCode: v[fieldArTaxCode]}
	writeOff, err := uuid.Parse(v[fieldArWriteOff])
	if err != nil {
		t.fail(fieldArWriteOff, i18n.ArDocWriteOffNeeded)
	}
	body.WriteOffJournalEntryID = writeOff
	if body.TaxCode == "" {
		t.fail(fieldArTaxCode, i18n.ArDocTaxCodeNeeded)
	}
	for field, to := range map[string]*gen.OptDate{fieldArNotified: &body.CustomerNotifiedOn, ui.FieldPostingDate: &body.PostingDate} {
		day, why := dateParam(v[field])
		if why != "" {
			t.fail(field, why)
		}
		*to = day
	}
	if t.errs != nil {
		return "", nil, nil, false
	}
	res, err := s.API.CreateBadDebtRelief(ctx, &body, gen.CreateBadDebtReliefParams{IdempotencyKey: key})
	return "createBadDebtRelief", res, err, true
}
