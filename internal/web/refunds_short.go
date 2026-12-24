package web

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A dispute case opened from a customer's short payment (V078; ADR-0065
// As built V078), on the incoming payment's page: when the payment left
// residual items, a person who may open cases names the reason, and the
// API takes the residual items still owed of the payment's customer,
// each at what is still owed of it. Which items, and whether any is
// still owed, are the API's to decide (collections.no_short_payment).

// arReceiptTyped is what the person sent in one of an incoming payment's
// forms and what is wrong with it: the page is drawn again with it.
type arReceiptTyped struct {
	reset   ui.ArReceiptResetForm
	dispute ui.ArReceiptDisputeForm
	undo    arDocTyped // an application's undoing (lane scrcoll, arreceipt_undo.go)
}

// shortPaid says whether the payment paid an item short: an item it left
// a residual of.
func shortPaid(ip gen.IncomingPayment) bool {
	for _, it := range ip.Items {
		if it.Residual.Set {
			return true
		}
	}
	return false
}

// arReceiptOffers are the payment's actions besides its reset, each for a
// person who may take it: a refund of its credit on account while all of
// it is open, and a dispute case on what it paid short.
func arReceiptOffers(rp *ui.ArReceiptPage, ip gen.IncomingPayment, p *person, m me, tag string, typed arReceiptTyped) {
	if ip.Status != "applied" {
		return
	}
	id := ip.ID
	if _, open := onAccountItem(ip); open && m.may(permRequestRefunds) {
		rp.Refund = &ui.RefundOffer{Action: arReceiptPath(id) + "/" + ui.ArReceiptRefund, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	if shortPaid(ip) && m.may(permWriteDisputes) {
		d := typed.dispute
		d.Action, d.CSRF, d.Key = arReceiptPath(id)+"/"+ui.ArReceiptDispute, p.CSRF, uuid.NewString()
		rp.Dispute = &d
	}
}

// disputeShortPayment opens a dispute case on what the payment paid short
// (createDisputeCase naming the payment) with the reason typed: done, the
// person goes to the case's page, which says so; refused (nothing still
// owed, too many items, an item in another case), the payment's page
// says why and keeps the reason.
func (s *Server) disputeShortPayment(w http.ResponseWriter, r *http.Request, p *person) {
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
	typed := arReceiptTyped{dispute: ui.ArReceiptDisputeForm{Reason: r.PostForm.Get(ui.FieldComment)}}
	typed.dispute.ReasonError = collectionReason(typed.dispute.Reason, maxCaseReason)
	if typed.dispute.ReasonError != "" {
		s.showArReceipt(w, r, p, m, id, http.StatusUnprocessableEntity, typed, nil)
		return
	}
	res, err := s.API.GetIncomingPayment(r.Context(), gen.GetIncomingPaymentParams{ID: id})
	got, ok := res.(*gen.GetIncomingPaymentOKHeaders)
	if !ok {
		s.docRefused(w, r, p, m, "getIncomingPayment", res, err, ui.ArReceiptsPath, i18n.ArReceiptDocTitle, i18n.ArReceiptDocRefused, i18n.ArReceiptBack)
		return
	}
	made, err := s.API.CreateDisputeCase(r.Context(), &gen.DisputeCaseCreate{LegalEntityID: got.Response.LegalEntityID, Reason: typed.dispute.Reason,
		IncomingPaymentID: gen.NewOptUUID(id)}, gen.CreateDisputeCaseParams{IdempotencyKey: key})
	if c, ok := made.(*gen.DisputeCaseHeaders); ok {
		http.Redirect(w, r, disputePath(c.Response.ID)+"?done=opened", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createDisputeCase", made, err); show {
		s.showArReceipt(w, r, p, m, id, int(prob.Status), typed, explainIn(i18n.CollectionProblems, i18n.ShortDisputeRefused, prob, m))
	}
}
