package web

import (
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// Undoing an application of an incoming payment's credit on account (lane
// scrcoll; resetIncomingPaymentApplication, T75i): the payment's page
// lists the applications and offers to undo the latest one in force, the
// only one the API undoes, with a reason, at the payment's version (its
// ETag as If-Match).

// receiptApplications are the payment's applications as its page lists
// them, each clearing entry linked for a person who may read entries.
func receiptApplications(ip gen.IncomingPayment, m me) []ui.ArReceiptApplication {
	var out []ui.ArReceiptApplication
	for _, a := range ip.Applications {
		out = append(out, ui.ArReceiptApplication{No: a.ApplicationNo, Date: a.PostingDate, Amount: moneyOf(a.Amount), OnAccount: moneyOf(a.OnAccountAmount),
			Entry: entryIf(m, a.JournalEntryID), EntryNumber: a.JournalEntryNumber, Reset: a.Reset.Set})
	}
	return out
}

// undoForm is the latest application in force's undoing, holding what was
// typed; nil when every application is undone, or there is none.
func undoForm(ip gen.IncomingPayment, p *person, tag string, t arDocTyped) *ui.ArAction {
	for i := len(ip.Applications) - 1; i >= 0; i-- {
		a := ip.Applications[i]
		if a.Reset.Set {
			continue
		}
		return &ui.ArAction{ID: "arreceipt-undo", Action: ui.ArReceiptApplicationPath(ip.ID.String(), a.ApplicationNo), CSRF: p.CSRF, ETag: tag,
			Key: uuid.NewString(), Title: i18n.ArDocUndoTitle, Help: i18n.ArDocUndoHint, Button: i18n.ArDocUndoButton, Danger: true,
			Fields: []ui.ArField{{Kind: ds.TextAreaField, Name: ui.FieldComment, Label: i18n.ArReceiptResetReason, Help: i18n.ArReceiptResetReasonHint,
				Value: t.values[ui.FieldComment], Error: t.errs[ui.FieldComment]}}}
	}
	return nil
}

// arReceiptUndo undoes the application at the version the page was read
// at: done, the payment's page says so; refused (a later application in
// force, a period closed, a version passed), the page says why and keeps
// the reason typed.
func (s *Server) arReceiptUndo(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	no, noErr := strconv.ParseInt(r.PathValue("no"), 10, 32)
	if err != nil || noErr != nil || no < 1 {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, arReceiptPath(id), i18n.ArReceiptBack)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	reason := r.PostForm.Get(ui.FieldComment)
	t := arDocTyped{values: map[string]string{ui.FieldComment: reason}}
	why := reasonError(reason, true)
	if why == "" {
		why = textError(reason, maxResetReason)
	}
	if why != "" {
		t.fail(ui.FieldComment, why)
		s.showArReceipt(w, r, p, m, id, http.StatusUnprocessableEntity, ui.ArReceiptResetForm{}, nil, t)
		return
	}
	res, err := s.API.ResetIncomingPaymentApplication(r.Context(), &gen.IncomingPaymentReset{Reason: reason},
		gen.ResetIncomingPaymentApplicationParams{ID: id, ApplicationNo: int32(no), IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.ResetIncomingPaymentApplicationOKHeaders); ok {
		http.Redirect(w, r, arReceiptPath(id)+"?done=undone", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "resetIncomingPaymentApplication", res, err); show {
		s.showArReceipt(w, r, p, m, id, int(prob.Status), ui.ArReceiptResetForm{}, explainIn(arReceiptProblems, i18n.ArDocUndoRefused, prob, m), t)
	}
}
